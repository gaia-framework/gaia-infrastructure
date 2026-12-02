package acceptance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const api = "/api/v1"
const tool = "approval_required_send_demo_message"
const model = "example-provider/approval-demo"

type session struct {
	origin string
	base   string
	client *http.Client
	csrf   string
}

func (s *session) login(t *testing.T) {
	t.Helper()
	s.request(t, "/health/ready", nil, nil, 200)
	s.request(t, api+"/conversations", nil, nil, 401, 403)
	var auth struct{ CSRFToken string }
	s.request(t, api+"/auth/login", map[string]string{"email": os.Getenv("INITIAL_OWNER_EMAIL"), "password": os.Getenv("INITIAL_OWNER_PASSWORD")}, &auth, 200)
	if auth.CSRFToken == "" {
		t.Fatal("login did not return a CSRF token")
	}
	s.csrf = auth.CSRFToken
}

func (s *session) request(t *testing.T, path string, body, result any, status ...int) {
	t.Helper()
	s.requestContext(t, t.Context(), path, body, result, status...)
}

func (s *session) requestContext(t *testing.T, ctx context.Context, path string, body, result any, status ...int) {
	t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	s.requestMethod(t, ctx, method, path, body, result, status...)
}

func (s *session) requestMethod(t *testing.T, ctx context.Context, method, path string, body, result any, status ...int) {
	t.Helper()
	var input io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		input = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, input)
	require.NoError(t, err)
	req.Header.Set("Origin", s.origin)
	req.Header.Set("x-gaia-client", "gaia-web")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.csrf != "" {
		req.Header.Set("x-gaia-csrf", s.csrf)
	}

	res, err := s.client.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	if !slices.Contains(status, res.StatusCode) {
		t.Fatalf("%s %s: HTTP %d (content type %q)", method, path, res.StatusCode, res.Header.Get("Content-Type"))
	}

	if result != nil {
		require.NoError(t, json.NewDecoder(res.Body).Decode(result))
	} else {
		_, err = io.Copy(io.Discard, res.Body)
		require.NoError(t, err)
	}
}

type approval struct {
	ApprovalRequestID string
	GatedToolCalls    []struct{ ToolName string }
}

type recovery struct {
	Status          string
	StatusDetail    string
	ErrorCode       string
	PartialMessage  json.RawMessage
	PendingApproval *approval
}

func (s *session) wait(t *testing.T, runID string, match func(recovery) bool) recovery {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		var state recovery
		s.request(t, api+"/runs/"+url.PathEscape(runID)+"/recovery", nil, &state, 200)
		if match(state) {
			return state
		}
		if slices.Contains([]string{"failed", "cancelled", "completed"}, state.Status) {
			t.Fatalf("unexpected terminal run status %q", state.Status)
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("timed out waiting for run state")
	return recovery{}
}

func (s *session) verifyCompleted(t *testing.T, id string) {
	t.Helper()
	s.wait(t, id, func(r recovery) bool { return r.Status == "completed" })
	var result struct {
		Message struct{ Content []json.RawMessage }
	}
	s.request(t, api+"/runs/"+url.PathEscape(id)+"/result", nil, &result, 200)
	sum := sha256.Sum256([]byte("demo@example.test\x00Hello from the approval-aware example provider."))
	receipt := fmt.Sprintf("demo-%x", sum[:8])
	count := 0
	hasReceipt := false
	for _, item := range result.Message.Content {
		var entry struct{ Type, FunctionName, Status string }
		require.NoError(t, json.Unmarshal(item, &entry))
		if entry.Type == "tool_invocation" && entry.FunctionName == tool {
			require.Equal(t, "completed", entry.Status)
			count++
		}
		if bytes.Contains(item, []byte(receipt)) {
			hasReceipt = true
		}
	}
	require.Equal(t, 1, count, "expected one example tool invocation")
	require.True(t, hasReceipt, "missing expected tool receipt")
}

func (s *session) approveRun(t *testing.T) string {
	t.Helper()
	title := fmt.Sprintf("Go infrastructure acceptance %d", time.Now().UnixNano())
	var created struct{ ID string }
	s.request(t, api+"/conversations", map[string]string{"title": title, "model": model}, &created, 200, 201)
	require.NotEmpty(t, created.ID)
	var chat struct{ Title string }
	s.request(t, api+"/conversations/"+url.PathEscape(created.ID), nil, &chat, 200)
	require.Equal(t, title, chat.Title)
	var run struct{ RunID string }
	s.request(t, api+"/runs", map[string]any{
		"conversationId":           created.ID,
		"model":                    model,
		"content":                  []map[string]string{{"type": "text", "text": "approval demo"}},
		"tools":                    []map[string]string{{"name": tool}},
		"providerStreamingEnabled": false,
	}, &run, 200, 201, 202)
	require.NotEmpty(t, run.RunID)
	gated := s.wait(t, run.RunID, func(r recovery) bool { return r.PendingApproval != nil }).PendingApproval
	require.Len(t, gated.GatedToolCalls, 1)
	require.Equal(t, tool, gated.GatedToolCalls[0].ToolName)
	require.NotEmpty(t, gated.ApprovalRequestID)
	s.request(t, api+"/runs/"+url.PathEscape(run.RunID)+"/approvals/"+url.PathEscape(gated.ApprovalRequestID)+"/approve", struct{}{}, nil, 200, 201, 202, 204)
	s.verifyCompleted(t, run.RunID)
	return run.RunID
}
