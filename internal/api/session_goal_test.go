package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestSessionGoalPutGetDelete(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "goal")
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)
	path := "/v1/sessions/" + sess.ID + "/goal"

	rec = doReq(t, h, "PUT", path, map[string]any{"condition": "  two.txt exists ", "driver": "tui_a", "turns": 2}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, "PUT", "/v1/sessions/"+sess.ID+"/goal", map[string]any{"condition": strings.Repeat("é", 8000)}, nil); rec.Code != http.StatusOK {
		t.Fatalf("8,000 characters: %d", rec.Code)
	}
	doReq(t, h, "PUT", path, map[string]any{"condition": "two.txt exists", "driver": "tui_a", "turns": 2}, nil)
	rec = doReq(t, h, "GET", "/v1/sessions/"+sess.ID, nil, nil)
	var got core.Session
	decodeBody(t, rec, &got)
	g := got.Goal
	if g == nil || g.Condition != "two.txt exists" || g.Status != core.GoalActive || g.Driver != "tui_a" || g.Turns != 2 || g.SetAt.IsZero() || g.UpdatedAt.IsZero() {
		t.Fatalf("goal = %+v", g)
	}

	for _, bad := range []map[string]any{
		{"condition": ""},
		{"condition": strings.Repeat("x", maxGoalCondition+1)},
		{"condition": "x", "status": "running"},
		{"condition": "x", "turns": -1},
	} {
		if rec := doReq(t, h, "PUT", path, bad, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("%v: %d", bad, rec.Code)
		}
	}
	if rec := doReq(t, h, "PUT", "/v1/sessions/ses_missing/goal", map[string]any{"condition": "x"}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing session: %d", rec.Code)
	}

	// Progress updates the stored goal, never another driver's or condition's.
	if rec := doReq(t, h, "PATCH", path, map[string]any{"condition": "two.txt exists", "driver": "tui_a", "status": "checking", "turns": 3}, nil); rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	for _, other := range []map[string]any{
		{"condition": "two.txt exists", "driver": "tui_b"},
		{"condition": "other", "driver": "tui_a"},
	} {
		if rec := doReq(t, h, "PATCH", path, other, nil); rec.Code != http.StatusConflict {
			t.Fatalf("%v: %d", other, rec.Code)
		}
	}

	for i := 0; i < 2; i++ { // clearing twice is fine
		if rec := doReq(t, h, "DELETE", path, nil, nil); rec.Code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
		}
	}
	rec = doReq(t, h, "GET", "/v1/sessions/"+sess.ID, nil, nil)
	got = core.Session{}
	decodeBody(t, rec, &got)
	if got.Goal != nil {
		t.Fatalf("goal after delete = %+v", got.Goal)
	}
	// A cleared goal is not recreated by progress.
	if rec := doReq(t, h, "PATCH", path, map[string]any{"condition": "two.txt exists", "driver": "tui_a"}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("patch after clear: %d", rec.Code)
	}
}

// A goal is handed to the server by its driver only, and nobody can name the
// server as the driver without that.
func TestGoalHandOver(t *testing.T) {
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "goal")
	var sess core.Session
	decodeBody(t, doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil), &sess)
	path := "/v1/sessions/" + sess.ID + "/goal"
	over := map[string]any{"condition": "x", "driver": "tui_a", "hand_over": true}
	if rec := doReq(t, h, "PUT", path, over, nil); rec.Code < 400 {
		t.Errorf("a server that drives no goals took it: %d", rec.Code)
	}
	var told []string
	srv.GoalKept = func(id string) { told = append(told, id) }
	if rec := doReq(t, h, "PUT", path, map[string]any{"condition": "x", "driver": core.GoalKept}, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("driver server: %d %s", rec.Code, rec.Body)
	}
	doReq(t, h, "PUT", path, map[string]any{"condition": "x", "driver": "tui_b"}, nil)
	if rec := doReq(t, h, "PATCH", path, over, nil); rec.Code != http.StatusConflict || len(told) != 0 {
		t.Errorf("another driver's goal: %d, told %v", rec.Code, told)
	}
	over["driver"] = "tui_b"
	if rec := doReq(t, h, "PATCH", path, over, nil); rec.Code != http.StatusOK || len(told) != 1 {
		t.Errorf("handed over: %d %s, told %v", rec.Code, rec.Body, told)
	}
	if rec := doReq(t, h, "PATCH", path, map[string]any{"condition": "x", "driver": "tui_b"}, nil); rec.Code != http.StatusConflict {
		t.Errorf("its old driver: %d", rec.Code)
	}
}
