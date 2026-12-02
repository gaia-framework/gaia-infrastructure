package acceptance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// This test sends a fixed public documentation query after explicit approval.
func TestPersonalMcpApproval(t *testing.T) {
	if os.Getenv("GAIA_MCP_LEARN_APPROVAL") != "1" {
		t.Skip("requires a disposable user, the receipt model and approved Microsoft Learn egress")
	}
	s := appSession(t, variable(t, "GAIA_APP_API"), variable(t, "GAIA_WEB_ORIGIN"), os.Getenv("GAIA_APP_CA"), os.Getenv("GAIA_APP_GATEWAY"))
	s.login(t)
	const endpoints = api + "/integrations/mcp/endpoints"
	var saved struct{ ID string }
	s.request(t, endpoints, map[string]any{"label": "Learn approval test", "url": "https://learn.microsoft.com/api/mcp", "tools": []string{"microsoft_docs_search"}}, &saved, 200, 201)
	require.NotEmpty(t, saved.ID)
	defer s.requestMethod(t, t.Context(), http.MethodDelete, endpoints+"/"+url.PathEscape(saved.ID), nil, nil, 200, 204)
	var conversation struct{ ID string }
	s.request(t, api+"/conversations", map[string]string{"title": "Personal MCP approval", "model": model}, &conversation, 200, 201)
	const name = "user_mcp_call_tool"
	var run struct{ RunID string }
	s.request(t, api+"/runs", map[string]any{"conversationId": conversation.ID, "model": model, "content": []map[string]string{{"type": "text", "text": "personal docs " + saved.ID}}, "tools": []map[string]string{{"name": name}}, "providerStreamingEnabled": false}, &run, 200, 201, 202)
	require.NotEmpty(t, run.RunID)
	gated := s.wait(t, run.RunID, func(r recovery) bool { return r.PendingApproval != nil }).PendingApproval
	require.Len(t, gated.GatedToolCalls, 1)
	require.Equal(t, name, gated.GatedToolCalls[0].ToolName)
	s.request(t, api+"/runs/"+run.RunID+"/approvals/"+url.PathEscape(gated.ApprovalRequestID)+"/approve", struct{}{}, nil, 200, 201, 202, 204)
	s.wait(t, run.RunID, func(r recovery) bool { return r.Status == "completed" })
	var result struct {
		Message struct{ Content []json.RawMessage }
	}
	s.request(t, api+"/runs/"+run.RunID+"/result", nil, &result, 200)
	for _, item := range result.Message.Content {
		var entry struct{ Type, FunctionName, Status string }
		require.NoError(t, json.Unmarshal(item, &entry))
		if entry.Type == "tool_invocation" && entry.FunctionName == name && entry.Status == "completed" && strings.Contains(string(item), "learn.microsoft.com/") {
			t.Logf("approved personal MCP call returned Microsoft Learn references in run %s", run.RunID)
			return
		}
	}
	t.Fatal("no completed personal tool invocation with documentation results")
}
