package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// TestSlimAndCountListings covers the additive list options: slim omits the
// result and session bloat, count returns `{count}` instead of the rows, and
// project_dir filters sessions by workspace.
func TestSlimAndCountListings(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	agent := createTestAgent(t, srv.Handler(), "slim")
	now := core.Now()
	sess := &core.Session{ID: "ses_slim", AgentID: agent.ID, Workspace: "/projects/alpha", Status: core.SessionRunning, Capabilities: []string{"bash"}, CreatedAt: now, UpdatedAt: now}
	if err := mem.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_slim", AgentID: agent.ID, SessionID: "ses_slim", State: core.TaskCompleted, Input: "do", Result: "a large result", CreatedAt: now}
	if err := mem.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	srv2 := srv
	rec := doReq(t, srv2.Handler(), "GET", "/v1/tasks?slim=true", nil, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "a large result") {
		t.Fatalf("slim task list: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, srv2.Handler(), "GET", "/v1/sessions?count=true&project_dir=/projects/alpha", nil, nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"count":1}` {
		t.Fatalf("session count: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, srv2.Handler(), "GET", "/v1/sessions?slim=true", nil, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"capabilities"`) {
		t.Fatalf("slim session list: %d %s", rec.Code, rec.Body.String())
	}
}
