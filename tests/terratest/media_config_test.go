package acceptance

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func mediaCommand(t *testing.T, dir string, options ...string) *exec.Cmd {
	t.Helper()
	if os.Getenv("GAIA_RENDER") != "1" {
		t.Skip("set GAIA_RENDER=1 to generate and render private test configuration")
	}
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "python"
	}
	args := []string{
		"../../gitops/examples/realtime-media/prepare.py", "--directory", dir,
		"--namespace", "media", "--rtc-ip", "192.0.2.10",
		"--viewer-url", "wss://media.example.com", "--whip-url", "https://media.example.com/whip",
		"--webhook-url", "https://api.example.com/api/v1/realtime-media/livekit/webhook",
	}
	return exec.CommandContext(t.Context(), python, append(args, options...)...)
}

func TestMediaConfiguration(t *testing.T) {
	azure := []string{"--storage", "azure-blob", "--azure-account", "operatorstore", "--container", "operator-recordings"}
	key := base64.StdEncoding.EncodeToString(make([]byte, 64))
	t.Setenv("REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY", key)
	t.Setenv("REALTIME_MEDIA_STAGING_ACCOUNT_KEY", "")

	for _, tc := range []struct {
		name     string
		flags    []string
		expected []string
	}{
		{"explicit cluster service", []string{"--livekit-api-url", "http://media-livekit.media.svc:7880"}, []string{
			"API_URL=http://media-livekit.media.svc:7880", "ALLOW_INSECURE_CLUSTER_ENDPOINTS=true",
		}},
		{"private API by default", nil, []string{
			"API_URL=https://media-livekit.media.svc:8443", "ALLOW_INSECURE_CLUSTER_ENDPOINTS=false",
			"NODE_EXTRA_CA_CERTS=/etc/gaia/media-api/ca.crt",
		}},
		{"operator TLS", []string{"--livekit-api-url", "https://private.example.com"}, []string{
			"API_URL=https://private.example.com", "ALLOW_INSECURE_CLUSTER_ENDPOINTS=false",
		}},
		{"operator TLS with port and root slash", []string{"--livekit-api-url", "https://private.example.com:9443/"}, []string{
			"API_URL=https://private.example.com:9443/", "ALLOW_INSECURE_CLUSTER_ENDPOINTS=false",
		}},
		{"cluster webhook", []string{"--webhook-url", "http://app.media.svc:3001/webhook"}, []string{
			"API_URL=https://media-livekit.media.svc:8443", "ALLOW_INSECURE_CLUSTER_ENDPOINTS=true",
		}},
	} {
		for _, store := range []string{"s3", "azure"} {
			t.Run(store+"/"+tc.name, func(t *testing.T) {
				verifyMediaConfiguration(t, store, azure, tc.flags, tc.expected)
			})
		}
	}

	dir := filepath.Join(t.TempDir(), "invalid")
	for _, invalid := range [][]string{
		{"--livekit-api-url", ""},
		{"--livekit-api-url", "http://public.example.com"},
		{"--livekit-api-url", "https://user:password@example.com"},
		{"--livekit-api-url", "https://private.example.com?token=no"},
		{"--livekit-api-url", "https://private.example.com:9443/livekit/"},
		{"--livekit-api-url", "https://private.example.com/twirp"},
		{"--livekit-api-url", "http://media-livekit.other.svc:7880"},
		{"--livekit-api-url", "http://media-livekit.media.svc:8080"},
		{"--livekit-api-url", "http://media-livekit.media.svc:7880/rtc"},
		{"--webhook-url", "http://app.svc.example.com/webhook"},
		{"--webhook-url", "http://127.0.0.1/webhook"},
		{"--webhook-url", "http://2130706433/webhook"},
		{"--webhook-url", "http://0x7f000001/webhook"},
		{"--webhook-url", "http://１２７/webhook"},
		{"--webhook-url", "http://outside.example.com\\@app.svc/"},
		{"--webhook-url", "http://app.svc:99999/webhook"},
		{"--container", "invalid--name"},
	} {
		require.Error(t, mediaCommand(t, dir, append(azure, invalid...)...).Run())
		require.NoDirExists(t, dir)
	}
	t.Setenv("REALTIME_MEDIA_STAGING_ACCOUNT_KEY", key)
	t.Setenv("REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY", "conflict")
	require.Error(t, mediaCommand(t, dir, azure...).Run())
	require.NoDirExists(t, dir)
	t.Setenv("REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY", "")
	require.NoError(t, mediaCommand(t, dir, azure...).Run())
	require.Error(t, mediaCommand(t, dir, azure...).Run(), "refuse to replace existing credentials")
}

func verifyMediaConfiguration(t *testing.T, store string, azure, flags, expected []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "media")
	args := flags
	if store == "azure" {
		args = append(args, azure...)
	}
	require.NoError(t, mediaCommand(t, dir, args...).Run())
	env, err := os.ReadFile(filepath.Join(dir, "backend.env"))
	require.NoError(t, err)
	require.NotContains(t, string(env), "REALTIME_MEDIA_STAGING_")
	require.Contains(t, string(env), "REALTIME_MEDIA_TEMP_STORAGE_PROVIDER="+store)
	for _, fragment := range expected {
		require.Contains(t, string(env), fragment)
	}
	rendered, err := exec.CommandContext(t.Context(), "kubectl", "kustomize", dir).Output()
	require.NoError(t, err)
	require.Contains(t, string(rendered), "name: media-backend")
	if store == "azure" {
		require.Contains(t, string(env), "REALTIME_MEDIA_TEMP_STORAGE_BUCKET=operator-recordings")
		require.NotContains(t, string(env), "TEMP_STORAGE_ENDPOINT=")
		require.NotContains(t, string(rendered), "seaweed")
	} else {
		require.Contains(t, string(env), "TEMP_STORAGE_ENDPOINT=https://media-seaweedfs.media.svc:8333")
		require.Contains(t, string(rendered), "name: media-staging-trust")
	}
	if !slices.Contains(flags, "--livekit-api-url") {
		require.Contains(t, string(rendered), "name: media-api-tls")
		require.Contains(t, string(rendered), "name: media-api-trust")
		require.NoError(t, exec.CommandContext(t.Context(), "openssl", "verify",
			"-CAfile", filepath.Join(dir, "ca.crt"), "-verify_hostname", "media-livekit.media.svc",
			filepath.Join(dir, "api-public.crt")).Run())
	} else {
		require.NotContains(t, string(rendered), "name: media-api-tls")
	}
}
