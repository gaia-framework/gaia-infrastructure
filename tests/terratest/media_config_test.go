package acceptance

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAzureMediaConfiguration(t *testing.T) {
	if os.Getenv("GAIA_RENDER") != "1" {
		t.Skip("set GAIA_RENDER=1 to generate the private configuration and render it")
	}
	dir := filepath.Join(t.TempDir(), "media")
	// Synthetic storage credential. No cloud account or cluster is involved.
	t.Setenv("REALTIME_MEDIA_STAGING_ACCOUNT_KEY", base64.StdEncoding.EncodeToString(make([]byte, 64)))
	args := []string{
		"../../gitops/examples/realtime-media/prepare.py", "--directory", dir,
		"--namespace", "media", "--rtc-ip", "192.0.2.10",
		"--viewer-url", "wss://media.example.com", "--whip-url", "https://media.example.com/whip",
		"--webhook-url", "https://api.example.com/api/v1/realtime-media/livekit/webhook",
		"--storage", "azure-blob", "--azure-account", "operatorstore", "--container",
	}
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "python"
	}
	generate := func(container string) error {
		return exec.CommandContext(t.Context(), python, append(args, container)...).Run()
	}
	require.Error(t, generate("invalid--name"))
	require.NoDirExists(t, dir)
	require.NoError(t, generate("operator-recordings"))
	env, err := os.ReadFile(filepath.Join(dir, "backend.env"))
	require.NoError(t, err)
	require.Contains(t, string(env), "REALTIME_MEDIA_STAGING_BUCKET=operator-recordings")
	require.Contains(t, string(env), "REALTIME_MEDIA_STAGING_PROVIDER=azure")
	require.NotContains(t, string(env), "STAGING_ENDPOINT=")
	rendered, err := exec.CommandContext(t.Context(), "kubectl", "kustomize", dir).Output()
	require.NoError(t, err)
	require.Contains(t, string(rendered), "name: media-backend")
	require.NotContains(t, string(rendered), "seaweed")
	require.Error(t, generate("another-container"))
}
