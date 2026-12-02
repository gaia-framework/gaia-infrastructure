package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/gruntwork-io/terratest/modules/terraform"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Explicitly enabled in a run-owned namespace after the TLS backend has been deployed.
// The test preserves the TLS backend, CA and its cert-manager issuers throughout.
func TestRebuildGatewayRoutes(t *testing.T) {
	if os.Getenv("GAIA_AKS_LIVE") != "1" || os.Getenv("GAIA_AKS_REBUILD") != "1" {
		t.Skip("requires an explicitly marked disposable comparison cluster")
	}
	run := variable(t, "GAIA_AKS_RUN_ID")
	require.Regexp(t, "^q[0-9a-f]{10}$", run)
	l := newLab(t)
	ns, err := l.client.CoreV1().Namespaces().Get(t.Context(), l.namespace, metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, run, ns.Labels["gaia-test"])
	o := azureOwnership(t)
	require.Equal(t, "rg-gaia-"+run, o.byo.ResourceGroupName)
	require.Equal(t, "rg-gaia-nodes-"+run, o.nodes)
	opts := &terraform.Options{TerraformDir: variable(t, "GAIA_AKS_STACK")}
	current, err := l.gateways.GatewayV1().Gateways(l.namespace).Get(t.Context(), "gaia-byo", metav1.GetOptions{})
	require.NoError(t, err)
	require.True(t, strings.EqualFold(o.byo.String(), current.Annotations["alb.networking.azure.io/alb-id"]))
	host, _ := l.frontend(t, "byo")
	other, _ := l.frontend(t, "managed")
	require.Equal(t, host, other, "this fixture shares an SNI name")
	dir := filepath.Join(t.TempDir(), "gitops")
	require.NoError(t, os.CopyFS(dir, os.DirFS(variable(t, "GAIA_GITOPS_DIR"))))
	write := func(path, data string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(path)), []byte(data), 0600))
	}
	settings := fmt.Sprintf("hostname=%s\nnamespace=%s\n", host, l.namespace)
	write("overlays/byo/settings.env", settings+"gatewayId="+o.byo.String()+"\nfrontend="+terraform.OutputContext(t, t.Context(), opts, "byo_frontend")+"\n")
	write("overlays/managed/settings.env", settings+"subnet="+terraform.OutputContext(t, t.Context(), opts, "managed_subnet")+"\n")
	for _, mode := range []string{"byo", "managed"} {
		write("examples/"+mode+"-waf/waf.env", "policyId="+o.wafID+"\n")
		// Render both operator overlays before removing anything from the live cluster.
		k8s.RunKubectlContext(t, t.Context(), l.kube, "kustomize", filepath.Join(dir, "examples", mode+"-https"))
	}
	removeGatewayObjects(t, l)
	o.verifyRetired(t)
	for _, mode := range []string{"byo", "managed"} {
		k8s.RunKubectlContext(t, t.Context(), l.kube, "apply", "-k", filepath.Join(dir, "examples", mode+"-https"))
		l.frontend(t, mode)
	}
}

func removeGatewayObjects(t *testing.T, l lab) {
	t.Helper()
	for _, resource := range []string{"webapplicationfirewallpolicy.alb.networking.azure.io", "httproutes.gateway.networking.k8s.io", "gateways.gateway.networking.k8s.io"} {
		k8s.RunKubectlContext(t, t.Context(), l.kube, "delete", resource, "gaia-byo", "gaia-managed", "--ignore-not-found", "--timeout=15m")
	}
	k8s.RunKubectlContext(t, t.Context(), l.kube, "delete", "applicationloadbalancer.alb.networking.azure.io", "gaia-managed", "--ignore-not-found", "--timeout=15m")
}
