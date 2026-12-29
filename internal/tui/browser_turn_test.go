package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// A turn that a browser started is shown in the terminal that has the
// conversation open; one of another client's is not taken over.
func TestTerminalFollowsABrowsersTurn(t *testing.T) {
	for meta, want := range map[string]bool{core.MetaBrowser: true, "other": false} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []core.Task{{ID: "tsk_b", SessionID: "ses_1", State: core.TaskRunning, Metadata: map[string]string{meta: "true"}, CreatedAt: core.Now()}}})
		}))
		m := newModel(Options{SessionID: "ses_1", Plain: true, Client: client.New(ts.URL)})
		in, _ := m.checkInbox()().(inboxMsg)
		if got := in.task != nil && in.task.ID == "tsk_b"; got != want {
			t.Errorf("%s: followed %v", meta, got)
		}
		ts.Close()
	}
}
