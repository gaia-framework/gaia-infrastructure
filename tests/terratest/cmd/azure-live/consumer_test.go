package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConsumerUsesApprovalDemoWithoutExternalCredentials(t *testing.T) {
	var env strings.Builder
	for _, key := range envKeys {
		env.WriteString(key + "=fixture\n")
	}
	env.WriteString("OPENAI_API_KEY=unrelated\nOPENAI_LLM_PROVIDER_ENABLED=true\nDEFAULT_MODEL=unrelated\n")
	path := filepath.Join(t.TempDir(), "backend.env")
	require.NoError(t, os.WriteFile(path, []byte(env.String()), 0600))
	owner, err := readOwner(path)
	require.NoError(t, err)
	l := lab{owner: owner}
	values, err := l.consumerEnvironment("https://api.gaia.test")
	require.NoError(t, err)
	require.NotContains(t, values, "OPENAI_API_KEY")
	require.Equal(t, "false", values["OPENAI_LLM_PROVIDER_ENABLED"])
	require.Equal(t, "example-provider/approval-demo", values["DEFAULT_MODEL"])
	require.Equal(t, "api.gaia.test", values["WEBAUTHN_RP_ID"])
	require.Equal(t, "https://api.gaia.test", values["API_BASE_URL"])
	for _, key := range envKeys {
		require.Equal(t, "fixture", values[key], key)
	}
}
