package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var envKeys = []string{
	"AUTH_CSRF_HMAC_KEY",
	"AUTH_ACCESS_TOKEN_PRIVATE_KEY_PEM_BASE64",
	"AUTH_ACCESS_TOKEN_PUBLIC_KEYS_JSON",
	"AUTH_ACCESS_TOKEN_ACTIVE_KID",
	"AUTH_REFRESH_TOKEN_HMAC_KEY",
	"IDENTITY_LINK_TOKEN_HMAC_KEY",
	"EMAIL_CONFIRMATION_TOKEN_HMAC_KEY",
	"PASSWORD_RESET_TOKEN_HMAC_KEY",
	"INTEGRATION_OAUTH_TOKEN_ENCRYPTION_KEY",
	"BLOB_STORAGE_DELIVERY_SIGNING_KEY",
	"TOOL_APPROVALS_PROVIDER_CONTINUATION_ENCRYPTION_KEY",
	"INITIAL_OWNER_EMAIL",
	"INITIAL_OWNER_PASSWORD",
}

func readOwner(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		key, val, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok || !slices.Contains(envKeys, key) {
			continue
		}
		if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
			val = val[1 : len(val)-1]
		}
		values[key] = val
	}
	for _, key := range envKeys {
		if values[key] == "" {
			return nil, fmt.Errorf("missing test setting %s", key)
		}
	}
	return values, nil
}

func (l *lab) importImage(ctx context.Context, image, repository string) (string, error) {
	source, ref, _ := strings.Cut(image, "/")
	name, _, _ := strings.Cut(source, ".")
	var id string
	if err := l.accountCommand(ctx, &id, "acr", "show", "-n", name, "--query", "id"); err != nil {
		return "", err
	}
	registry := l.output["registry"]
	name, _, _ = strings.Cut(registry, ".")
	if err := l.accountCommand(ctx, nil, "acr", "import", "-n", name, "--registry", id, "--source", ref, "--image", repository+":acceptance"); err != nil {
		return "", err
	}
	_, digest, _ := strings.Cut(ref, "@")
	return registry + "/" + repository + "@" + digest, nil
}

func imageOverride(dir, image string) error {
	repo, digest, ok := strings.Cut(image, "@")
	if !ok {
		return errors.New("image must be pinned by digest")
	}
	return appendText(filepath.Join(dir, "kustomization.yaml"), "\nimages:\n  - name: registry.example.com/gaia/example-app\n    newName: "+repo+"\n    digest: "+digest+"\n")
}

func (l *lab) consumerEnvironment(origin string) (map[string]string, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{
		// The approval fixture runs in production mode without any paid provider credentials.
		"OPENAI_LLM_PROVIDER_ENABLED":     "false",
		"DEFAULT_MODEL":                   "example-provider/approval-demo",
		"GAIA_FRAMEWORK_CONFIG_DIR":       "/app",
		"GAIA_AUTH_EMAIL_ENABLED":         "true",
		"NOTIFICATIONS_PUSH_APNS_ENABLED": "false",
		"NOTIFICATIONS_PUSH_FCM_ENABLED":  "false",
		"BLOB_STORAGE_ENABLED":            "true",
		"BLOB_STORAGE_PROVIDER":           "filesystem",
		"BLOB_STORAGE_FILESYSTEM_ROOT":    "/app/data/blobs",
		"BLOB_STORAGE_BUCKET_NAME":        "private",
		"WEBAUTHN_RP_ID":                  u.Hostname(),
		"DATABASE_TYPE":                   "sqlite",
		"SQLITE_FILENAME":                 "/app/data/test.sqlite",
		"REDIS_ENABLED":                   "false",
		"GAIA_DEPLOYMENT_MODE":            "standalone",
		"GAIA_PROCESS_ROLE":               "combined",
	}
	for k, v := range l.owner {
		vals[k] = v
	}
	for _, key := range strings.Fields("API_BASE_URL JWT_ISSUER FRONTEND_BASE_URL FRONTEND_ALLOWED_URLS ALLOWED_ORIGINS WEBAUTHN_ORIGIN_PRIMARY AUTH_CLIENT_WEB_ALLOWED_ORIGIN_PRIMARY") {
		vals[key] = origin
	}
	return vals, nil
}

func (l *lab) consumer(ctx context.Context, origin, image string) (string, error) {
	if l.gatewayImage != "" {
		if err := l.deliverMcpIdentities(ctx); err != nil {
			return "", err
		}
	}
	vals, err := l.consumerEnvironment(origin)
	if err != nil {
		return "", err
	}
	err = l.object(ctx, "create", map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]string{"name": "gaia-env", "namespace": "gaia"}, "type": "Opaque", "stringData": vals})
	if err != nil {
		return "", err
	}
	dir := l.file("consumer")
	if err = copyTree(filepath.Join(l.root, "gitops", "example-app"), dir); err != nil {
		return "", err
	}
	if err = appendText(filepath.Join(dir, "kustomization.yaml"), "\nnamespace: gaia\n"); err != nil {
		return "", err
	}
	if err = imageOverride(dir, image); err != nil {
		return "", err
	}
	if l.gatewayImage != "" {
		return l.mcpOverlay(dir, l.gatewayImage)
	}
	return dir, nil
}

func (l *lab) settings(mode, host string) error {
	content := "hostname=" + host + "\nnamespace=gaia\n"
	if mode == "byo" {
		content += "gatewayId=" + l.output["byo_id"] + "\nfrontend=" + l.output["byo_frontend"] + "\n"
	} else {
		content += "subnet=" + l.output["managed_subnet"] + "\n"
	}
	return os.WriteFile(l.file("gitops", "overlays", mode, "settings.env"), []byte(content), 0600)
}

func (l *lab) qualify(ctx context.Context) error {
	if err := copyTree(filepath.Join(l.root, "gitops"), l.file("gitops")); err != nil {
		return err
	}
	if err := l.k(ctx, "create", "namespace", "gaia"); err != nil {
		return err
	}
	image, err := l.importImage(ctx, l.opts.image, "gaia/consumer")
	if err != nil {
		return err
	}
	if l.opts.gatewayImage != "" {
		l.gatewayImage, err = l.importImage(ctx, l.opts.gatewayImage, "gaia/mcp-gateway")
		if err != nil {
			return err
		}
		if err = l.test(ctx, "TestPrepareMcpIdentities", "2m", map[string]string{"GAIA_MCP_PREPARE": "1", "GAIA_MCP_VAULT_INPUT": l.work, "GAIA_KUBE_CONTEXT": l.output["cluster"], "GAIA_TEST_NAMESPACE": "gaia"}); err != nil {
			return err
		}
	}
	if l.opts.gitops != "" {
		return l.gitOps(ctx, image)
	}
	if err = l.steps(ctx,
		[]string{"kubectl", "apply", "--server-side", "-f", "https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.4.1/standard-install.yaml"},
		[]string{"helm", "upgrade", "--install", "gaia-alb", "oci://mcr.microsoft.com/application-lb/charts/alb-controller", "--version", "1.8.12", "--namespace", "azure-alb-system", "--create-namespace", "--set", "albController.namespace=azure-alb-system", "--set", "albController.podIdentity.clientID=" + l.output["controller_client_id"], "--wait", "--timeout", "8m"},
	); err != nil {
		return err
	}
	const host = "api.gaia.test"
	if err = l.credentials(ctx, host); err != nil {
		return err
	}
	for _, mode := range []string{"byo", "managed"} {
		if err = l.settings(mode, host); err != nil {
			return err
		}
		dir := l.file("gitops", "examples", mode+"-waf")
		if err = os.WriteFile(filepath.Join(dir, "waf.env"), []byte("policyId="+l.output["gateway_waf_id"]+"\n"), 0600); err != nil {
			return err
		}
		if err = l.k(ctx, "apply", "-k", dir); err != nil {
			return err
		}
	}
	dir, err := l.consumer(ctx, "https://"+host, image)
	if err != nil {
		return err
	}
	if err = l.k(ctx, "apply", "-k", dir); err != nil {
		return err
	}
	if err = l.k(ctx, "-n", "gaia", "rollout", "status", "deployment/gaia-example", "--timeout=10m"); err != nil {
		return err
	}
	check := func(tls string) error {
		return l.test(ctx, "TestAzureGateways|TestAzureGatewayOwnership", "35m", map[string]string{
			"GAIA_AKS_LIVE":       "1",
			"GAIA_AKS_STACK":      l.stack(),
			"GAIA_AKS_NODE_GROUP": l.Nodes,
			"GAIA_GATEWAY_CA":     l.file("ca.pem"),
			"GAIA_BACKEND_TLS":    tls,
		})
	}
	if err = l.verifyMcpTransport(ctx); err != nil {
		return err
	}
	if err = check("0"); err != nil {
		return err
	}
	if err = l.backendTLS(ctx, image); err != nil {
		return err
	}
	if err = check("1"); err != nil {
		return err
	}
	if err := l.secrets(ctx); err != nil {
		return err
	}
	if l.gatewayImage == "" {
		return nil
	}
	return l.test(ctx, "TestMcpGatewayOutageRecovery", "12m", map[string]string{
		"GAIA_MCP_OUTAGE_CYCLE": "1", "GAIA_AKS_STACK": l.stack(), "GAIA_GATEWAY_CA": l.file("ca.pem"),
	})
}
