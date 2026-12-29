package tui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// /stop as a reply in the hub stops the session and is no message to it.
func TestHubReplyStops(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var did []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			mu.Lock()
			did = append(did, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		switch r.URL.Path {
		case "/v1/tasks":
			fmt.Fprint(w, `{"tasks":[{"task_id":"tsk_2","session_id":"ses_2","state":"running"}]}`)
		case "/v1/sessions/ses_2":
			fmt.Fprint(w, `{"session_id":"ses_2","status":"active","background":true}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	m := agentModel()
	m.opts.Client = client.New(srv.URL)
	m.width, m.height = 100, 40
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{Current: true},
		{SessionID: "ses_2", AgentID: "agt_2", TaskID: "tsk_2", Name: "helper", State: core.TaskRunning}}})
	cmd := m.replyToSession(m.overlay.sessions[1], "/stop")
	if cmd == nil {
		t.Fatal("nothing happens")
	}
	if _, ok := cmd().(hubRefreshMsg); !ok {
		t.Error("the list is not read again")
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.Contains(did, "POST /v1/agents/agt_2/tasks") || !slices.ContainsFunc(did, func(s string) bool { return strings.Contains(s, "/v1/tasks/tsk_2") }) {
		t.Errorf("%q", did)
	}
}
