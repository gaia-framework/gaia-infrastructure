package acceptance

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/yaml"
)

func TestWorkspaceControllerStoragePermissions(t *testing.T) {
	content, err := os.ReadFile("../../gitops/examples/computers/pods/base/rbac.yaml")
	require.NoError(t, err)
	var role rbacv1.Role
	require.NoError(t, yaml.NewYAMLOrJSONDecoder(bytes.NewReader(content), 4096).Decode(&role))
	require.Equal(t, "gaia-workspace-controller", role.Name)
	require.Equal(t, "gaia-workspaces", role.Namespace)
	verbs := map[string][]string{}
	for _, rule := range role.Rules {
		require.Equal(t, []string{""}, rule.APIGroups)
		for _, resource := range rule.Resources {
			require.NotEqual(t, "*", resource)
			verbs[resource] = append(verbs[resource], rule.Verbs...)
		}
	}
	require.ElementsMatch(t, []string{"get", "create", "patch", "delete"}, verbs["persistentvolumeclaims"])
	require.ElementsMatch(t, []string{"get", "create", "delete"}, verbs["secrets"])
}

// Render the same files operators apply, with alternate inputs, in a private copy.
func TestOperatorOverlays(t *testing.T) {
	if os.Getenv("GAIA_RENDER") != "1" {
		t.Skip("set GAIA_RENDER=1 to exercise the real kubectl renderer")
	}
	dir := filepath.Join(t.TempDir(), "gitops")
	require.NoError(t, os.CopyFS(dir, os.DirFS("../../gitops")))
	read := func(name string) string {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, e)
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	write := func(name, data string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0600))
	}
	render := func(path string) string {
		t.Helper()
		b, e := exec.CommandContext(t.Context(), "kubectl", "kustomize", filepath.Join(dir, path)).CombinedOutput()
		require.NoError(t, e, "%s", b)
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	has := func(doc string, parts ...string) {
		t.Helper()
		for _, s := range parts {
			require.Contains(t, doc, s)
		}
	}
	var project struct {
		Spec struct {
			NamespaceResourceWhitelist []schema.GroupKind
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(read("argocd/project.yaml")), &project))
	require.Contains(t, project.Spec.NamespaceResourceWhitelist, schema.GroupKind{Group: "batch", Kind: "Job"})
	require.Contains(t, project.Spec.NamespaceResourceWhitelist, schema.GroupKind{Group: "networking.k8s.io", Kind: "NetworkPolicy"})
	mcp := render("examples/mcp-gateway/operator")
	has(mcp, "type: ClusterIP", "targetPort: mtls", "kind: NetworkPolicy", "port: 8443", "tcpSocket:",
		"readOnlyRootFilesystem: true", "runAsUser: 1000", "type: RuntimeDefault", "automountServiceAccountToken: false",
		"secretName: mcp-gateway-tls", "secretName: mcp-backend-tls", "defaultMode: 288", "gaia-mcp-client:",
		"mountPath: /app/data", "value: https://mcp-gateway:8443", "name: MCP_GATEWAY_KEY_FILE")
	for _, forbidden := range []string{"kind: Ingress", "kind: HTTPRoute", "type: LoadBalancer", "nodePort:", "cidr: 0.0.0.0/0"} {
		require.NotContains(t, mcp, forbidden)
	}
	operator := "examples/mcp-gateway/operator/kustomization.yaml"
	digest := strings.Repeat("a", 64)
	write(operator, strings.ReplaceAll(read(operator), strings.Repeat("1", 64), digest))
	has(render("examples/mcp-gateway/operator"), "mcp-gateway@sha256:"+digest)
	gatewayOnly := "examples/mcp-gateway/gateway-only"
	gatewayConfig := gatewayOnly + "/kustomization.yaml"
	write(gatewayConfig, strings.NewReplacer("namespace: gaia", "namespace: existing-release", strings.Repeat("1", 64), digest).Replace(read(gatewayConfig)))
	gateway := render(gatewayOnly)
	has(gateway, "namespace: existing-release", "registry.example.com/operator/mcp-gateway@sha256:"+digest, "kind: NetworkPolicy", "kind: Service")
	require.Equal(t, 1, strings.Count(gateway, "kind: Deployment\n"))
	require.NotContains(t, gateway, "replace-me")
	require.NotContains(t, gateway, "gaia-example")
	require.NotContains(t, render("example-app"), "mcp-gateway")
	verifyGatewayOverlays(t, read, write, render, has)
	write("examples/consumer-tls/settings.env", "namespace=lab\nserverName=api.private.test\nissuer=operator-issuer\n")
	has(render("examples/consumer-tls"), "kind: BackendTLSPolicy", "targetPort: backend-tls", "subjectAltName: api.private.test", "sni: api.private.test", "- api.private.test", "name: operator-issuer", "namespace: lab")
	write("secrets/settings.env", "tenantId=operator-tenant\nclientId=operator-client\ncsiClientId=csi-client\nvaultName=operator-vault\nvaultUrl=https://operator-vault.vault.azure.net\n")
	has(render("secrets"), "tenantId: operator-tenant", "azure.workload.identity/client-id: operator-client", "azure.workload.identity/client-id: csi-client", "clientID: csi-client", "name: gaia-csi-reader", "name: gaia-eso-reader", "keyvaultName: operator-vault", "vaultUrl: https://operator-vault.vault.azure.net")
	cfg := "secrets/kustomization.yaml"
	both := read(cfg)
	for _, v := range []struct{ omit, present, absent string }{{"eso", "SecretProviderClass", "SecretStore"}, {"csi/provider", "ExternalSecret", "SecretProviderClass"}} {
		write(cfg, strings.ReplaceAll(both, "  - "+v.omit+"\n", ""))
		doc := render("secrets")
		has(doc, "kind: "+v.present, "kind: ServiceAccount")
		require.NotContains(t, doc, "kind: "+v.absent)
	}
	has(render("local/services"), "kind: StatefulSet", "name: postgres", "name: redis")
	has(render("local/web"), "kind: Deployment", "name: gaia-web")
	enrolled := render("examples/computers/enrolled")
	has(enrolled, "kind: Application", "existingConfigMap: gaia-runtime-config", "api: gaia-signing", "worker: gaia-verifier")
	require.NotContains(t, enrolled, "name: gaia-computer-maintenance")
	azureHosted := render("examples/computers/aks-hosted")
	has(azureHosted, "kind: ServiceAccount", "serviceAccountName: gaia-computer-maintenance", "azure.workload.identity/use:", "automountServiceAccountToken: false")
	require.NotContains(t, azureHosted, "secretName: gaia-computer-allocator")
	k3sHosted := render("examples/computers/k3s-hosted")
	has(k3sHosted, "secretName: gaia-computer-allocator", "mountPath: /run/gaia-allocator", "fsGroup: 10001")
	require.NotContains(t, k3sHosted, "azure.workload.identity/use")
	has(render("examples/computers/pool-controller"), "workspacePoolController:", "name: gaia-workspace-controller", "automount: false", "targetRevision: 0.10.0")
	for _, mode := range []struct{ path, storage string }{{"k3s", "rancher.io/local-path"}, {"k3s-fixed", "kubernetes.io/no-provisioner"}, {"aks", "disk.csi.azure.com"}} {
		pool := render("examples/computers/pods/" + mode.path)
		has(pool, "kind: ResourceQuota", "kind: RoleBinding", "name: gaia-workspace-controller", "resourceNames:", "pod-security.kubernetes.io/enforce: restricted", "automountServiceAccountToken: false", "kind: NetworkPolicy", "192.0.2.10/32", "provisioner: "+mode.storage, "reclaimPolicy: Retain", "volumeBindingMode: WaitForFirstConsumer")
		has(pool, "kind: LimitRange", "kind: ValidatingAdmissionPolicyBinding", "failurePolicy: Fail", "policyName: gaia-workspace-images", "kubernetes.io/metadata.name: gaia-workspaces")
		for _, forbidden := range []string{"kind: ClusterRole", "pods/exec", "pods/attach", "0.0.0.0/0", "hostPath:"} {
			require.NotContains(t, pool, forbidden)
		}
	}
	sandbox := render("examples/computers/pods/aks-kata")
	has(sandbox, "name: gaia-sandbox-workspaces", "namespace: gaia-sandbox-workspaces", "policyName: gaia-sandbox-images", "kubernetes.io/metadata.name: gaia-sandbox-workspaces",
		"name: gaia-sandbox-disk", "disk.csi.azure.com", "namespace: gaia", "runtimeClassName == 'kata-vm-isolation'", "/usr/local/libexec/gaia-sandbox", "policiesByImage")
	require.NotContains(t, sandbox, "policyName: gaia-workspace-images")
	verifyMediaOverlays(t, render, has)
	has(render("examples/private-helm"), "kind: Application", "kind: AppProject", "project: gaia-helm", "repoURL: registry.example.com/charts", "chart: gaia-backend", "kind: Job", "kind: HorizontalPodAutoscaler", "RespectIgnoreDifferences=true")
	workload := render("examples/workflows/workload")
	has(workload, "project: gaia-workflows", "namespace: gaia", "kind: CronJob", "kind: HorizontalPodAutoscaler",
		"path: charts/gaia-backend", "$values/gitops/examples/workflows/helm-values.yaml", "$values/environments/gaia/values.yaml", "ref: values")
	require.NotContains(t, workload, "chart: temporal")
	privateTemporal := render("examples/workflows/temporal")
	has(privateTemporal, "project: gaia-workflow-temporal", "namespace: temporal", "chart: temporal", "targetRevision: 1.8.0",
		"https://go.temporal.io/helm-charts", "$values/gitops/examples/workflows/temporal-postgresql-values.yaml", "ref: values", "kind: Job")
	require.NotContains(t, privateTemporal, "clusterResourceWhitelist")
}

func verifyGatewayOverlays(t *testing.T, read func(string) string, write func(string, string), render func(string) string, has func(string, ...string)) {
	t.Helper()
	var gatewayApp struct {
		Spec struct {
			Source struct{ Path string }
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(read("argocd/gateway.yaml")), &gatewayApp))
	require.Equal(t, "gitops/overlays/managed", gatewayApp.Spec.Source.Path)
	for _, mode := range []string{"managed", "byo"} {
		host := mode + ".operator.test"
		cfg := "overlays/" + mode + "/settings.env"
		write(cfg, strings.NewReplacer("api.example.com", host, "namespace=gaia", "namespace=lab", "/resourceGroups/example/", "/resourceGroups/operator/", "example-frontend", "operator-frontend").Replace(read(cfg)))
		if mode == "managed" {
			edge := render(strings.TrimPrefix(gatewayApp.Spec.Source.Path, "gitops/"))
			has(edge, "hostname: "+host, "namespace: lab", "/resourceGroups/operator/")
		}
		for _, edge := range []struct{ name, issuer, ca string }{{"public", "gaia-acme", "acme-staging"}, {"production", "gaia-acme-production", "acme"}} {
			doc := render("examples/" + mode + "-" + edge.name)
			has(doc, "namespace: lab", "hostname: "+host, "- "+host, "sectionName: acme-http", "name: gaia-"+mode, "name: "+edge.issuer+"\n", "https://"+edge.ca+"-v02.api.letsencrypt.org/directory")
			require.NotContains(t, doc, "api.example.com")
			require.NotContains(t, doc, "namespace: gaia\n")
		}
		write("examples/"+mode+"-waf/waf.env", "policyId=/operator/waf-policy\n")
		doc := render("examples/" + mode + "-https")
		has(doc, "hostname: "+host, "- "+host, "namespace: lab", "kind: Certificate", "secretName: gaia-"+mode+"-edge-tls", "id: /operator/waf-policy", "port: 443", "/resourceGroups/operator/")
		for _, v := range []string{"api.example.com", "namespace: gaia\n", "port: 3001"} {
			require.NotContains(t, doc, v)
		}
		if mode == "byo" {
			has(doc, "value: operator-frontend")
		} else {
			has(doc, "alb.networking.azure.io/alb-namespace: lab")
		}
	}
}

func verifyMediaOverlays(t *testing.T, render func(string) string, has func(string, ...string)) {
	t.Helper()
	base := "examples/realtime-media/"
	core := render(base + "base")
	has(core, "name: media-ingress", "name: media-egress", "name: media-redis-access", "hostPort: 7882")
	require.NotContains(t, core, "name: media-seaweedfs")
	for _, profile := range []string{"seaweedfs-tls", "azure-blob-tls"} {
		secured := render(base + profile)
		has(secured, "name: media-livekit-access", "name: api-tls", "secretName: media-api-tls",
			"gaiaframework.com/media-api-client:", "gaiaframework.com/media-signaling-proxy:",
			"port: 8443", "port: 7881", "port: 7882", "proxy_pass http://127.0.0.1:7880")
		require.NotContains(t, secured, "type: LoadBalancer")
		require.NotContains(t, secured, "type: NodePort")
	}
	require.NotContains(t, core, "name: media-api-tls")
	staged := render(base + "seaweedfs")
	docs := strings.Split(staged, "---")
	found := false
	for i, doc := range docs {
		if strings.Contains(doc, "kind: Deployment\n") && strings.Contains(doc, "  name: media-egress\n") {
			has(doc, "  replicas: 1\n")
			docs[i] = strings.Replace(doc, "  replicas: 1\n", "  replicas: 2\n", 1)
			found = true
		}
	}
	require.True(t, found)
	require.Equal(t, strings.Join(docs, "---"), render(base+"seaweedfs-concurrent"))
	has(staged, "name: media-seaweedfs", "name: media-staging-access", "name: media-staging-trust")
	for _, v := range []string{"type: LoadBalancer", "type: NodePort", "kind: Secret\n"} {
		require.NotContains(t, staged, v)
	}
}
