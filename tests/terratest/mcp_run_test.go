package acceptance

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func (s *session) verifyMcpRun(t *testing.T) {
	t.Helper()
	require.NotEqual(t, "1", os.Getenv("GAIA_MCP_EXPECT_UNAVAILABLE"), "use TestMcpGatewayOutageRecovery and GAIA_MCP_OUTAGE_CYCLE=1 for the full outage and restoration test")
	if os.Getenv("GAIA_MCP_LIVE") == "1" {
		s.mcpReceipt(t, false)
	}
}

func (s *session) mcpReceipt(t *testing.T, outage bool) string {
	t.Helper()
	var nonce [16]byte
	_, err := rand.Read(nonce[:])
	require.NoError(t, err)
	challenge := hex.EncodeToString(nonce[:])
	const name = "mcp_fixture__receipt"
	var conversation struct{ ID string }
	s.request(t, api+"/conversations", map[string]string{"title": "Private MCP qualification", "model": model}, &conversation, 200, 201)
	var run struct{ RunID string }
	s.request(t, api+"/runs", map[string]any{"conversationId": conversation.ID, "model": model, "content": []map[string]string{{"type": "text", "text": "mcp receipt " + challenge}}, "tools": []map[string]string{{"name": name}}, "providerStreamingEnabled": false}, &run, 200, 201, 202)
	require.NotEmpty(t, run.RunID)
	receipt := fmt.Sprintf("mcp-%x", sha256.Sum256([]byte(challenge)))
	state := s.wait(t, run.RunID, func(r recovery) bool {
		return r.Status == "completed" || outage && (r.Status == "failed" || r.StatusDetail == "waiting_for_recovery")
	})
	if outage {
		s.verifyMcpOutage(t, state, run.RunID, name, receipt)
		return receipt
	}
	for _, raw := range s.mcpResult(t, run.RunID) {
		var entry struct{ Type, FunctionName, Status string }
		require.NoError(t, json.Unmarshal(raw, &entry))
		if entry.Type == "tool_invocation" && entry.FunctionName == name && entry.Status == "completed" {
			require.Contains(t, string(raw), receipt)
			if os.Getenv("GAIA_MCP_TRACE_CONTEXT") != "" {
				require.True(t, providerLogged(mcpKubectl(t, "logs", "deployment/mcp-fixture"), receipt), "receipt missing from the provider log")
			}
			t.Logf("authenticated GAIA run %s returned %s", run.RunID, receipt)
			return receipt
		}
	}
	t.Fatal("completed run has no successful MCP tool invocation")
	return ""
}

func (s *session) verifyMcpOutage(t *testing.T, state recovery, runID, name, receipt string) {
	t.Helper()
	if state.StatusDetail == "waiting_for_recovery" {
		require.Equal(t, "run_recovery_required", state.ErrorCode)
	}
	// A failed Run alone says nothing about whether this tool reached the executor.
	pattern := "(?m)^fixture-gateway-failure " + regexp.QuoteMeta(runID+" "+receipt) + " (ECONNREFUSED|ECONNRESET|ETIMEDOUT)\\r?$"
	failure := regexp.MustCompile(pattern)
	require.Eventually(t, func() bool {
		return failure.MatchString(mcpKubectl(t, "logs", "deployment/gaia-example", "-c", "api"))
	}, 10*time.Second, 500*time.Millisecond, "run %s lacks its fixture call's gateway transport error", runID)
	if state.Status == "completed" {
		var failedTool bool
		for _, raw := range s.mcpResult(t, runID) {
			var entry struct{ Type, FunctionName, Status string }
			require.NoError(t, json.Unmarshal(raw, &entry))
			if entry.Type == "tool_invocation" && entry.FunctionName == name {
				require.NotContains(t, string(raw), receipt)
				failedTool = failedTool || entry.Status == "failed" || strings.Contains(string(raw), "The MCP server could not complete this request.")
			}
		}
		require.True(t, failedTool, "completed run %s must record the failed MCP tool", runID)
	}
	t.Logf("confirmed transport failure for run %s and challenge receipt %s", runID, receipt)
}

func (s *session) mcpResult(t *testing.T, runID string) []json.RawMessage {
	t.Helper()
	var result struct {
		Message struct{ Content []json.RawMessage }
	}
	s.request(t, api+"/runs/"+runID+"/result", nil, &result, 200)
	return result.Message.Content
}

func providerLogged(logs, receipt string) bool {
	return strings.Contains("\n"+strings.ReplaceAll(logs, "\r\n", "\n")+"\n", "\n"+receipt+"\n")
}

func mcpKubectl(t *testing.T, args ...string) string {
	t.Helper()
	// Cleanup also needs to restore the replica if the test context was cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", variable(t, "KUBECONFIG"), "--context", variable(t, "GAIA_MCP_TRACE_CONTEXT"), "-n", variable(t, "GAIA_MCP_TRACE_NAMESPACE")}, args...)...)
	out, err := cmd.Output()
	require.NoError(t, err, "kubectl %s failed", args[0])
	return string(out)
}
