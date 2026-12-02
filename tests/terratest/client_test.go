package acceptance

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes"
)

func appSession(t *testing.T, endpoint, origin, ca, gateway string) *session {
	t.Helper()
	u, err := url.Parse(endpoint)
	require.NoError(t, err)
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	require.Nil(t, u.User, "credentials do not belong in an API origin")
	require.NotEmpty(t, u.Hostname())
	require.True(t, u.Path == "" || u.Path == "/", "use the API origin without a path")
	require.Empty(t, u.RawQuery)
	require.Empty(t, u.Fragment)
	require.True(t, u.Scheme == "https" || (local && u.Scheme == "http"), "HTTP is only supported on loopback")
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if ca != "" {
		data, err := os.ReadFile(ca)
		require.NoError(t, err)
		roots := x509.NewCertPool()
		require.True(t, roots.AppendCertsFromPEM(data))
		tr.TLSClientConfig.RootCAs = roots
	}
	if local || gateway != "" {
		tr.Proxy = nil
	}
	if gateway != "" {
		require.Equal(t, "https", u.Scheme)
		port := u.Port()
		if port == "" {
			port = "443"
		}
		// Dial the physical frontend while retaining the configured Host and TLS server name.
		tr.TLSClientConfig.ServerName = u.Hostname()
		tr.DialContext = func(ctx context.Context, network, target string) (net.Conn, error) {
			if target != net.JoinHostPort(u.Hostname(), port) {
				return nil, fmt.Errorf("unexpected TLS target %q", target)
			}
			return (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, network, net.JoinHostPort(gateway, port))
		}
	}
	t.Cleanup(tr.CloseIdleConnections)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &session{
		base:   strings.TrimSuffix(endpoint, "/"),
		origin: origin,
		client: &http.Client{
			Timeout:       30 * time.Second,
			Transport:     tr,
			Jar:           jar,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func TestApplicationApproval(t *testing.T) {
	if os.Getenv("GAIA_APPROVAL_LIVE") != "1" {
		t.Skip("requires a disposable approval-aware GAIA app")
	}
	s := appSession(t, variable(t, "GAIA_APP_API"), variable(t, "GAIA_WEB_ORIGIN"), os.Getenv("GAIA_APP_CA"), os.Getenv("GAIA_APP_GATEWAY"))
	variable(t, "INITIAL_OWNER_EMAIL")
	variable(t, "INITIAL_OWNER_PASSWORD")
	s.waitStatus(t, "/health/ready", http.StatusOK)
	s.login(t)
	s.approveRun(t)
	s.verifyMcpRun(t)
}

func workloadCluster(t *testing.T) (*k8s.KubectlOptions, kubernetes.Interface) {
	t.Helper()
	opts := k8s.NewKubectlOptions(variable(t, "GAIA_KUBE_CONTEXT"), variable(t, "KUBECONFIG"), variable(t, "GAIA_TEST_NAMESPACE"))
	return opts, k8s.GetKubernetesClientFromOptionsContext(t, t.Context(), opts)
}
