package acceptance

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestVaultDelivery(t *testing.T) {
	if os.Getenv("GAIA_VAULT_LIVE") != "1" {
		t.Skip("requires a disposable vault and its ESO and CSI consumers")
	}
	opts, client := workloadCluster(t)
	ctx := t.Context()
	payload, err := os.ReadFile(variable(t, "GAIA_VAULT_MARKER_FILE"))
	require.NoError(t, err)
	var expected struct {
		Marker string `json:"TEST_MARKER"`
	}
	require.NoError(t, json.Unmarshal(payload, &expected))
	require.NotEmpty(t, expected.Marker)
	k8s.RunKubectlContext(t, ctx, opts, "wait", "--for=condition=Ready", "externalsecret/gaia-runtime", "--timeout=7m")
	err = wait.PollUntilContextTimeout(ctx, 2*time.Second, 7*time.Minute, true, func(ctx context.Context) (bool, error) {
		secret, e := client.CoreV1().Secrets(opts.Namespace).Get(ctx, "gaia-runtime", metav1.GetOptions{})
		if apierrors.IsNotFound(e) {
			return false, nil
		}
		if e != nil {
			return false, e
		}
		return string(secret.Data["TEST_MARKER"]) == expected.Marker, nil
	})
	require.NoError(t, err, "ESO did not deliver the current synthetic marker")
	k8s.RunKubectlContext(t, ctx, opts, "rollout", "status", "deployment/gaia-example", "--timeout=8m")
	// Capture stdout privately. A mounted JSON document can contain other keys.
	cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", opts.ConfigPath, "--context", opts.ContextName, "-n", opts.Namespace, "exec", "deployment/gaia-example", "-c", "api", "--", "cat", "/mnt/gaia-secrets/runtime.json")
	data, err := cmd.Output()
	require.NoError(t, err)
	var mounted struct {
		Marker string `json:"TEST_MARKER"`
	}
	require.NoError(t, json.Unmarshal(data, &mounted))
	require.True(t, mounted.Marker == expected.Marker, "CSI delivered a different marker")
	if os.Getenv("GAIA_MCP_LIVE") == "1" {
		probe, err := os.Open("../live/fixtures/mcp/vault-boundary.cjs")
		require.NoError(t, err)
		defer probe.Close()
		cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", opts.ConfigPath, "--context", opts.ContextName, "-n", opts.Namespace,
			"exec", "-i", "deployment/gaia-example", "-c", "api", "--", "node", "-", variable(t, "GAIA_TEST_VAULT"), variable(t, "GAIA_CSI_CLIENT_ID"))
		cmd.Stdin = probe
		// The probe emits status markers only and drops successful vault response bodies.
		report, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", report)
		require.Equal(t, "gaia-runtime 200; gateway secret 403 ForbiddenByRbac", strings.TrimSpace(string(report)))
		t.Log(strings.TrimSpace(string(report)))
	}
}

func TestPrivateChartFederation(t *testing.T) {
	if os.Getenv("GAIA_FEDERATION_LIVE") != "1" {
		t.Skip("requires Argo CD and a private OCI chart")
	}
	opts, client := workloadCluster(t)
	ns := opts.Namespace
	ctx := t.Context()
	registry := variable(t, "GAIA_HELM_REPO")
	secret, err := client.CoreV1().Secrets(ns).Get(ctx, "gaia-acr-charts", metav1.GetOptions{})
	require.NoError(t, err)
	keys := []string{"enableOCI", "name", "project", "type", "url", "useAzureWorkloadIdentity"}
	require.Len(t, secret.Data, len(keys))
	for _, key := range keys {
		_, ok := secret.Data[key]
		require.True(t, ok, "missing registration field %s", key)
	}
	require.Equal(t, registry, string(secret.Data["url"]))
	require.Equal(t, "true", string(secret.Data["useAzureWorkloadIdentity"]))
	pods, err := client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=argocd-repo-server"})
	require.NoError(t, err)
	require.True(t, hasFederatedTokenFile(pods.Items), "repo server needs the federated token")
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(&clientcmd.ClientConfigLoadingRules{ExplicitPath: opts.ConfigPath}, &clientcmd.ConfigOverrides{CurrentContext: opts.ContextName}).ClientConfig()
	require.NoError(t, err)
	dyn, err := dynamic.NewForConfig(config)
	require.NoError(t, err)
	apps := dyn.Resource(schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}).Namespace(ns)
	require.NoError(t, wait.PollUntilContextTimeout(ctx, 3*time.Second, 15*time.Minute, true, func(ctx context.Context) (bool, error) {
		app, e := apps.Get(ctx, "consumer", metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		repo, _, e := unstructured.NestedString(app.Object, "spec", "source", "repoURL")
		if e != nil {
			return false, e
		}
		sync, _, e := unstructured.NestedString(app.Object, "status", "sync", "status")
		if e != nil {
			return false, e
		}
		health, _, e := unstructured.NestedString(app.Object, "status", "health", "status")
		return repo == registry && sync == "Synced" && health == "Healthy", e
	}), "the consumer chart must reconcile from the private repository")
}

func hasFederatedTokenFile(pods []core.Pod) bool {
	for _, p := range pods {
		for _, c := range p.Spec.Containers {
			for _, v := range c.Env {
				if v.Name == "AZURE_FEDERATED_TOKEN_FILE" && v.Value != "" {
					return true
				}
			}
		}
	}
	return false
}
