package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (l *lab) verifyMcpTransport(ctx context.Context) error {
	if l.gatewayImage == "" {
		return nil
	}
	return l.test(ctx, "TestMcpGatewayTransport", "6m", map[string]string{"GAIA_MCP_TRANSPORT": "1", "GAIA_KUBE_CONTEXT": l.output["cluster"], "GAIA_TEST_NAMESPACE": "gaia"})
}

// Stage the acceptance fixtures in the same directory layout as the operator repo.
// The outer kustomization composes either the HTTP or backend-TLS consumer unchanged.
func (l *lab) mcpOverlay(consumer, gatewayImage string) (string, error) {
	fixtures := l.file("tests", "live", "fixtures", "mcp")
	if err := copyTree(filepath.Join(l.root, "tests", "live", "fixtures", "mcp"), fixtures); err != nil {
		return "", err
	}
	dir := l.file("mcp-" + filepath.Base(consumer))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(dir, consumer)
	if err != nil {
		return "", err
	}
	patch, err := os.ReadFile(l.file("gitops", "examples", "mcp-gateway", "operator", "client.yaml"))
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "client.yaml"), patch, 0600); err != nil {
		return "", err
	}
	for _, file := range []string{"consumer.yaml", "consumer-mcp.json"} {
		data, e := os.ReadFile(filepath.Join(fixtures, file))
		if e != nil {
			return "", e
		}
		if e = os.WriteFile(filepath.Join(dir, file), data, 0600); e != nil {
			return "", e
		}
	}
	repo, digest, _ := strings.Cut(gatewayImage, "@")
	content := fmt.Sprintf(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: gaia
resources:
  - %s
  - ../tests/live/fixtures/mcp
configMapGenerator:
  - name: mcp-test-catalog
    files: [consumer-mcp.json]
patches:
  - path: client.yaml
    target: {group: apps, version: v1, kind: Deployment, name: gaia-example}
  - path: consumer.yaml
    target: {group: apps, version: v1, kind: Deployment, name: gaia-example}
images:
  - name: registry.example.com/gaia/mcp-gateway
    newName: %s
    digest: %s
`, filepath.ToSlash(rel), repo, digest)
	return dir, os.WriteFile(filepath.Join(dir, "kustomization.yaml"), []byte(content), 0600)
}

func (l *lab) deliverMcpIdentities(ctx context.Context) error {
	if err := l.configureSecretDelivery(ctx); err != nil {
		return err
	}
	for _, name := range []string{"mcp-gateway-tls", "mcp-backend-tls"} {
		file := l.file(name + ".json")
		defer os.Remove(file)
		if err := l.until(ctx, "deliver "+name+" to the test vault", 15*time.Minute, func() (bool, error) {
			err := l.accountCommand(ctx, nil, "keyvault", "secret", "set", "--vault-name", l.Vault, "--name", name, "--file", file)
			return err == nil, ctx.Err()
		}); err != nil {
			return err
		}
	}
	if err := l.k(ctx, "-n", "gaia", "apply", "-k", l.file("gitops", "examples", "mcp-gateway", "external-secrets")); err != nil {
		return err
	}
	return l.k(ctx, "-n", "gaia", "wait", "--for=condition=Ready", "externalsecret/mcp-backend-tls", "externalsecret/mcp-gateway-tls", "--timeout=5m")
}
