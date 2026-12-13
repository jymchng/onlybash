package api

import (
	"net/http"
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
	shells.OpenInbox("ses_a")
	rec := doReq(t, h, "POST", "/v1/sessions/ses_a/messages", map[string]any{"id": "m1", "text": "hi"}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("running turn: %d %s", rec.Code, rec.Body.String())
	}
	if got := shells.TakeUserMessages("ses_a"); len(got) != 1 || got[0].ID != "m1" || got[0].Text != "hi" {
		t.Fatalf("inbox %v", got)
	}
}
