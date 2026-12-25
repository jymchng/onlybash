package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestCompactSession(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "compactor")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)
	path := "/v1/sessions/" + sess.ID + "/compact"

	if rec := doReq(t, h, "POST", path, nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no compactor: want 503 got %d", rec.Code)
	}

	var gotID, gotInstr string
	srv.SetSessionCompactor(func(_ context.Context, id string, in *CompactRequest) (*runtime.CompactResult, error) {
		gotID, gotInstr = id, in.Instructions
		return &runtime.CompactResult{Trigger: runtime.CompactManual, TokensBefore: 900, TokensAfter: 100}, nil
	})
	rec = doReq(t, h, "POST", path, map[string]any{"instructions": "focus on the API"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compact: %d %s", rec.Code, rec.Body.String())
	}
	var res runtime.CompactResult
	decodeBody(t, rec, &res)
	if gotID != sess.ID || gotInstr != "focus on the API" || res.TokensAfter != 100 {
		t.Fatalf("id=%q instr=%q res=%+v", gotID, gotInstr, res)
	}

	// A running task owns the transcript.
	if err := mem.CreateTask(context.Background(), &core.Task{
		ID: "tsk_live", AgentID: agent.ID, SessionID: sess.ID, State: core.TaskRunning,
		Input: "x", CreatedAt: core.Now(), Version: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(t, h, "POST", path, nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("running task: want 409 got %d", rec.Code)
	}

	if rec := doReq(t, h, "POST", "/v1/sessions/ses_missing/compact", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing session: want 404 got %d", rec.Code)
	}
}
