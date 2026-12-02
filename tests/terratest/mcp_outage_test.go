package acceptance

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Exercise a dedicated one-replica fixture. Argo self-healing must be paused.
func TestMcpGatewayOutageRecovery(t *testing.T) {
	if os.Getenv("GAIA_MCP_OUTAGE_CYCLE") != "1" {
		t.Skip("requires a disposable receipt deployment")
	}
	variable(t, "GAIA_MCP_TRACE_CONTEXT")
	variable(t, "GAIA_MCP_TRACE_NAMESPACE")
	var s *session
	if os.Getenv("GAIA_AKS_STACK") != "" {
		host, addr := newLab(t).frontend(t, "byo")
		s = appSession(t, "https://"+host, "https://"+host, variable(t, "GAIA_GATEWAY_CA"), addr)
	} else {
		s = appSession(t, variable(t, "GAIA_APP_API"), variable(t, "GAIA_WEB_ORIGIN"), os.Getenv("GAIA_APP_CA"), os.Getenv("GAIA_APP_GATEWAY"))
	}
	s.login(t)
	before := s.mcpReceipt(t, false)
	const deployment = "deployment/mcp-gateway"
	replicas := func() string {
		return strings.TrimSpace(mcpKubectl(t, "get", deployment, "-o", "jsonpath={.spec.replicas}"))
	}
	require.Equal(t, "1", replicas(), "expected the single-replica rehearsal gateway")
	restored := false
	restore := func() {
		if replicas() == "0" {
			mcpKubectl(t, "scale", deployment, "--current-replicas=0", "--replicas=1")
		}
		require.Equal(t, "1", replicas(), "gateway replica count changed during rehearsal")
		mcpKubectl(t, "rollout", "status", deployment, "--timeout=2m")
		restored = true
	}
	t.Cleanup(func() {
		if !restored {
			restore()
		}
	})
	mcpKubectl(t, "scale", deployment, "--current-replicas=1", "--replicas=0")
	require.Eventually(t, func() bool {
		return strings.TrimSpace(mcpKubectl(t, "get", "pods", "-l", "app=mcp-gateway", "-o", "name")) == ""
	}, 2*time.Minute, time.Second)
	failed := s.mcpReceipt(t, true)
	checkFailure := func() {
		logs := mcpKubectl(t, "logs", "deployment/mcp-fixture")
		require.True(t, providerLogged(logs, before), "provider baseline disappeared")
		require.False(t, providerLogged(logs, failed), "provider executed the outage challenge")
	}
	checkFailure()
	s.approveRun(t)
	restore()
	after := s.mcpReceipt(t, false)
	require.NotEqual(t, failed, after)
	require.NotEqual(t, before, after)
	checkFailure()
}
