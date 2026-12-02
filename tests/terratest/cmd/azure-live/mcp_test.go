package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMcpOverlaysPreserveConsumerTLS(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("requires kubectl kustomize")
	}
	root, err := repository()
	require.NoError(t, err)
	l := lab{Context: t.Context(), root: root, work: t.TempDir()}
	require.NoError(t, copyTree(filepath.Join(root, "gitops"), l.file("gitops")))
	digest := "@sha256:" + strings.Repeat("a", 64)
	for _, scenario := range []struct {
		path       string
		backendTLS bool
	}{{"example-app", false}, {filepath.Join("examples", "consumer-tls"), true}} {
		t.Run(filepath.Base(scenario.path), func(t *testing.T) {
			consumer := l.file("gitops", scenario.path)
			require.NoError(t, imageOverride(consumer, "test.azurecr.io/gaia/consumer"+digest))
			dir, err := l.mcpOverlay(consumer, "test.azurecr.io/gaia/gateway"+digest)
			require.NoError(t, err)
			output, err := exec.Command("kubectl", "kustomize", dir).CombinedOutput()
			require.NoError(t, err, string(output))
			manifest := string(output)
			require.Contains(t, manifest, "test.azurecr.io/gaia/gateway"+digest)
			require.Contains(t, manifest, "test.azurecr.io/gaia/consumer"+digest)
			require.Contains(t, manifest, "secretName: mcp-backend-tls")
			require.Contains(t, manifest, "name: GAIA_MCP_CONFIG_PATH")
			require.Equal(t, scenario.backendTLS, strings.Contains(manifest, "kind: BackendTLSPolicy"))
		})
	}
}
