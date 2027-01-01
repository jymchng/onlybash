package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// PATCH /v1/sessions/{id} {"permission_mode"} sets the session's mode
// (shift+tab in the TUI); unknown modes are refused.
func TestPatchSessionPermissionMode(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	modes := runtime.NewModes()
	srv.SetModes(modes)
	h := srv.Handler()
	agent := createTestAgent(t, h, "perm")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)

	rec = doReq(t, h, "PATCH", "/v1/sessions/"+sess.ID, map[string]any{"permission_mode": "plan"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	if m, ok := modes.Get(sess.ID); !ok || m != core.PermPlan {
		t.Fatalf("mode = %q, %v", m, ok)
	}
	rec = doReq(t, h, "PATCH", "/v1/sessions/"+sess.ID, map[string]any{"permission_mode": "yolo"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mode: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, "PATCH", "/v1/sessions/"+sess.ID, map[string]any{}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch: %d", rec.Code)
	}
}

func TestSessionBackgroundBetweenTurns(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "background")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var session core.Session
	decodeBody(t, rec, &session)
	path := "/v1/sessions/" + session.ID
	for _, step := range []struct {
		patch      map[string]any
		status     int
		title      string
		background bool
	}{
		{map[string]any{"title": "review", "background": true, "copy_of": "ses_from"}, http.StatusOK, "review", true},
		{map[string]any{"title": "discard", "background": false, "permission_mode": "invalid"}, http.StatusBadRequest, "review", true},
		{map[string]any{"background": false}, http.StatusOK, "review", false},
	} {
		rec := doReq(t, h, "PATCH", path, step.patch, nil)
		if rec.Code != step.status {
			t.Fatalf("PATCH %v: got %d: %s", step.patch, rec.Code, rec.Body.String())
		}
		rec = doReq(t, h, "GET", path, nil, nil)
		var got core.Session
		decodeBody(t, rec, &got)
		if got.Title != step.title || got.Background != step.background || !got.KeepsFlags || got.CopyOf != "ses_from" {
			t.Fatalf("PATCH %v: got title %q and background %t, keeps its flags %t", step.patch, got.Title, got.Background, got.KeepsFlags)
		}
	}
}

// GET /v1/sessions/{id} reports the session's permission mode, so a terminal
// that attaches keeps it: the latest top-level turn's mode, overridden by a
// live PATCH (shift+tab).
func TestGetSessionReportsPermissionMode(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	modes := runtime.NewModes()
	srv.SetModes(modes)
	h := srv.Handler()
	agent := createTestAgent(t, h, "perm-get")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)
	get := func() core.PermissionMode {
		t.Helper()
		var got core.Session
		decodeBody(t, doReq(t, h, "GET", "/v1/sessions/"+sess.ID, nil, nil), &got)
		return got.PermissionMode
	}
	if m := get(); m != "" {
		t.Fatalf("new session mode = %q, want empty", m)
	}
	now := core.Now()
	task := &core.Task{ID: "tsk_perm", SessionID: sess.ID, AgentID: agent.ID, State: core.TaskRunning, Input: "x", CreatedAt: now, Version: 1}
	task.Execution.PermissionMode = core.PermBypass
	if err := mem.CreateTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if m := get(); m != core.PermBypass {
		t.Fatalf("mode from the turn = %q, want bypassPermissions", m)
	}
	doReq(t, h, "PATCH", "/v1/sessions/"+sess.ID, map[string]any{"permission_mode": "plan"}, nil)
	if m := get(); m != core.PermPlan {
		t.Fatalf("live mode = %q, want plan", m)
	}
}
