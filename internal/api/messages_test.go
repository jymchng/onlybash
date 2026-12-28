package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// TestPostMessage: 409 when no turn runs, 202 into a running turn's inbox.
func TestPostMessage(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	shells := runtime.NewShells()
	defer shells.Close()
	srv.SetShells(shells)
	h := srv.Handler()
	if rec := doReq(t, h, "POST", "/v1/sessions/ses_a/messages", map[string]any{"text": "hi"}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("idle session: %d", rec.Code)
	}
	if rec := doReq(t, h, "POST", "/v1/sessions/ses_a/messages", map[string]any{"text": " "}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty text: %d", rec.Code)
	}
	shells.OpenInbox("ses_a", "tsk_a")
	rec := doReq(t, h, "POST", "/v1/sessions/ses_a/messages", map[string]any{"id": "m1", "text": "hi"}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("running turn: %d %s", rec.Code, rec.Body.String())
	}
	// Another one is taken back before the turn reads it.
	doReq(t, h, "POST", "/v1/sessions/ses_a/messages", map[string]any{"id": "m2", "text": "no"}, nil)
	if rec := doReq(t, h, "DELETE", "/v1/sessions/ses_a/messages?id=m2&id=m3", nil, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"withdrawn":["m2"]`) {
		t.Fatalf("take back: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, "DELETE", "/v1/sessions/ses_a/messages", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("take back nothing: %d", rec.Code)
	}
	if got := shells.TakeUserMessages("ses_a", "tsk_a"); len(got) != 1 || got[0].ID != "m1" || got[0].Text != "hi" {
		t.Fatalf("inbox %v", got)
	}
}

// PRD-048 S48-4: GET /v1/shells/{id}?offset= validates its parameters; an
// unknown shell is 404 with or without one.
func TestShellOffsetParams(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	shells := runtime.NewShells()
	defer shells.Close()
	srv.SetShells(shells)
	h := srv.Handler()
	for path, want := range map[string]int{
		"/v1/shells/sh_x":                       http.StatusNotFound,
		"/v1/shells/sh_x?offset=0":              http.StatusNotFound,
		"/v1/shells/sh_x?offset=-1":             http.StatusBadRequest,
		"/v1/shells/sh_x?offset=abc":            http.StatusBadRequest,
		"/v1/shells/sh_x?offset=0&max_bytes=-2": http.StatusBadRequest,
	} {
		if rec := doReq(t, h, "GET", path, nil, nil); rec.Code != want {
			t.Fatalf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}
