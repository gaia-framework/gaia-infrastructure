package acceptance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/gruntwork-io/terratest/modules/terraform"
	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	gateway "sigs.k8s.io/gateway-api/apis/v1"
	gw "sigs.k8s.io/gateway-api/pkg/client/clientset/versioned"
)

type lab struct {
	gateways  gw.Interface
	client    kubernetes.Interface
	kube      *k8s.KubectlOptions
	config    *rest.Config
	namespace string
}

func variable(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	require.NotEmpty(t, value, "set %s for the disposable gateway test", key)
	return value
}

func newLab(t *testing.T) lab {
	t.Helper()
	config := variable(t, "KUBECONFIG")
	opts := &terraform.Options{TerraformDir: variable(t, "GAIA_AKS_STACK")}
	cluster := terraform.OutputContext(t, t.Context(), opts, "cluster")
	kube := k8s.NewKubectlOptions(cluster, config, "gaia")
	rest, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(&clientcmd.ClientConfigLoadingRules{ExplicitPath: config}, &clientcmd.ConfigOverrides{CurrentContext: cluster}).ClientConfig()
	require.NoError(t, err)
	gateways, err := gw.NewForConfig(rest)
	require.NoError(t, err)
	client, err := kubernetes.NewForConfig(rest)
	require.NoError(t, err)
	return lab{gateways: gateways, client: client, kube: kube, config: rest, namespace: "gaia"}
}

func current(conditions []metav1.Condition, kind string, generation int64) bool {
	condition := meta.FindStatusCondition(conditions, kind)
	return condition != nil && condition.Status == metav1.ConditionTrue && condition.ObservedGeneration == generation
}

func routeAddress(g *gateway.Gateway, route *gateway.HTTPRoute, name string) string {
	for _, parent := range route.Status.Parents {
		if string(parent.ParentRef.Name) != name || !current(parent.Conditions, "Accepted", route.Generation) || !current(parent.Conditions, "ResolvedRefs", route.Generation) {
			continue
		}
		for _, a := range g.Status.Addresses {
			if a.Type != nil && *a.Type == gateway.HostnameAddressType && a.Value != "" {
				return a.Value
			}
		}
	}
	return ""
}

func (l lab) frontend(t *testing.T, mode string) (string, string) {
	t.Helper()
	name := "gaia-" + mode
	var host, address string
	err := wait.PollUntilContextTimeout(t.Context(), 3*time.Second, 15*time.Minute, true, func(ctx context.Context) (bool, error) {
		g, err := l.gateways.GatewayV1().Gateways(l.namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if !current(g.Status.Conditions, "Programmed", g.Generation) || len(g.Spec.Listeners) != 1 || g.Spec.Listeners[0].Hostname == nil {
			return false, nil
		}
		route, err := l.gateways.GatewayV1().HTTPRoutes(l.namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if value := routeAddress(g, route, name); value != "" {
			host = string(*g.Spec.Listeners[0].Hostname)
			address = value
			return true, nil
		}
		return false, nil
	})
	require.NoError(t, err, "%s Gateway needs a programmed hostname and an accepted HTTPRoute", mode)
	return host, address
}

func (s *session) status(ctx context.Context, path string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, err
}

func (s *session) waitStatus(t *testing.T, path string, want int) {
	t.Helper()
	var code int
	var last error
	err := wait.PollUntilContextTimeout(t.Context(), 3*time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		code, last = s.status(ctx, path)
		return last == nil && code == want, nil
	})
	require.NoError(t, err, "%s last HTTP status %d, transport error %v", path, code, last)
}

func marker(t *testing.T) string {
	t.Helper()
	var data [16]byte
	_, err := rand.Read(data[:])
	require.NoError(t, err)
	return hex.EncodeToString(data[:])
}

func checkBackendTLSLogs(pods []core.Pod, path, canary string, readLogs func(string) ([]byte, error)) (bool, error) {
	found := false
	for _, pod := range pods {
		if pod.DeletionTimestamp != nil {
			continue
		}
		data, err := readLogs(pod.Name)
		if err != nil {
			return false, err
		}
		logs := string(data)
		if strings.Contains(logs, canary) {
			return false, fmt.Errorf("backend proxy logged a synthetic query token")
		}
		// Keep checking the other pods for leaked query parameters after a match.
		found = found || strings.Contains(logs, "GET "+path+" ")
	}
	return found, nil
}

func (l lab) verifyBackendTLS(t *testing.T, s *session) {
	t.Helper()
	path := "/tls-" + marker(t)
	canary := marker(t)
	err := wait.PollUntilContextTimeout(t.Context(), 2*time.Second, 3*time.Minute, true, func(ctx context.Context) (bool, error) {
		if _, err := s.status(ctx, path+"?token="+canary); err != nil {
			return false, nil
		}
		pods, err := l.client.CoreV1().Pods(l.namespace).List(ctx, metav1.ListOptions{LabelSelector: "app=gaia-example"})
		if err != nil {
			return false, err
		}
		return checkBackendTLSLogs(pods.Items, path, canary, func(name string) ([]byte, error) {
			since := int64(60)
			return l.client.CoreV1().Pods(l.namespace).GetLogs(name, &core.PodLogOptions{Container: "backend-tls", SinceSeconds: &since}).DoRaw(ctx)
		})
	})
	require.NoError(t, err, "request must reach the TLS sidecar without logging query parameters")
}

func TestAzureGateways(t *testing.T) {
	if os.Getenv("GAIA_AKS_LIVE") != "1" {
		t.Skip("requires a disposable AKS gateway installation")
	}
	variable(t, "INITIAL_OWNER_EMAIL")
	variable(t, "INITIAL_OWNER_PASSWORD")
	l := newLab(t)
	ca := variable(t, "GAIA_GATEWAY_CA")
	for _, mode := range []string{"byo", "managed"} {
		t.Run(mode, func(t *testing.T) {
			host, addr := l.frontend(t, mode)
			origin := "https://" + host
			s := appSession(t, origin, origin, ca, addr)
			s.waitStatus(t, "/health/ready", 200)
			s.waitStatus(t, "/gaia-qualification-marker", 403)
			s.login(t)
			s.approveRun(t)
			s.verifyMcpRun(t)
			if os.Getenv("GAIA_BACKEND_TLS") == "1" {
				l.verifyBackendTLS(t, s)
			}
		})
	}
}
