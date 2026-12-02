package acceptance

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
)

func TestPublicCertificate(t *testing.T) {
	if os.Getenv("GAIA_PUBLIC_CERT_LIVE") != "1" {
		t.Skip("requires a disposable public ACME gateway")
	}
	cmctl, err := exec.LookPath("cmctl")
	require.NoError(t, err, "install cmctl before running the certificate test")
	opts, client := workloadCluster(t)
	ctx := t.Context()
	host := variable(t, "GAIA_CERT_HOST")
	overlay := variable(t, "GAIA_PRODUCTION_OVERLAY")
	const name = "gaia-public-edge"
	type certificate struct {
		Metadata metav1.ObjectMeta
		Spec     struct {
			SecretName string
			DNSNames   []string
			IssuerRef  struct{ Name string }
		}
		Status struct {
			Revision   int
			Conditions []metav1.Condition
		}
	}
	await := func(issuer string, after int) certificate {
		t.Helper()
		var cert certificate
		err := wait.PollUntilContextTimeout(ctx, 3*time.Second, 20*time.Minute, true, func(ctx context.Context) (bool, error) {
			data, e := exec.CommandContext(ctx, "kubectl", "--kubeconfig", opts.ConfigPath, "--context", opts.ContextName, "-n", opts.Namespace, "get", "certificate", name, "-o", "json").Output()
			if e != nil {
				return false, e
			}
			var item certificate
			if e = json.Unmarshal(data, &item); e != nil {
				return false, e
			}
			condition := meta.FindStatusCondition(item.Status.Conditions, "Ready")
			if condition == nil || item.Spec.IssuerRef.Name != issuer || item.Status.Revision <= after || condition.Status != metav1.ConditionTrue || condition.ObservedGeneration != item.Metadata.Generation {
				return false, nil
			}
			require.Contains(t, item.Spec.DNSNames, host)
			cert = item
			return true, nil
		})
		require.NoError(t, err, "waiting for %s revision after %d", issuer, after)
		return cert
	}
	leaf := func(cert certificate) []byte {
		t.Helper()
		s, err := client.CoreV1().Secrets(opts.Namespace).Get(ctx, cert.Spec.SecretName, metav1.GetOptions{})
		require.NoError(t, err)
		block, _ := pem.Decode(s.Data["tls.crt"])
		require.NotNil(t, block)
		require.Equal(t, "CERTIFICATE", block.Type)
		return block.Bytes
	}
	served := func(expected []byte) {
		t.Helper()
		dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		require.NoError(t, wait.PollUntilContextTimeout(ctx, 3*time.Second, 15*time.Minute, true, func(ctx context.Context) (bool, error) {
			conn, e := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
			if e != nil {
				return false, nil
			}
			defer conn.Close()
			chain := conn.(*tls.Conn).ConnectionState().PeerCertificates
			return len(chain) > 0 && bytes.Equal(chain[0].Raw, expected), nil
		}), "gateway must serve the expected publicly trusted leaf")
	}
	staged := await("gaia-acme", 0)
	k8s.RunKubectlContext(t, ctx, opts, "apply", "-k", overlay)
	active := await("gaia-acme-production", staged.Status.Revision)
	first := leaf(active)
	served(first)
	cmd := exec.CommandContext(ctx, cmctl, "renew", "--kubeconfig", opts.ConfigPath, "--context", opts.ContextName, "-n", opts.Namespace, name)
	data, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", data)
	next := await("gaia-acme-production", active.Status.Revision)
	renewed := leaf(next)
	require.False(t, bytes.Equal(first, renewed), "manual renewal must replace the leaf")
	served(renewed)
}
