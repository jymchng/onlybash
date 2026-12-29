package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// Card #469: a conversation that is opened again asks at once what it left
// running. The footer named a command only after the next call of a tool.
func TestAResumedConversationShowsWhatRuns(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/ses_1/shells" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"shells":[{"id":"sh_1","session_id":"ses_1","command":"python3 tick.py","background":true,"state":"running"}]}`))
	}))
	t.Cleanup(srv.Close)
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_1"
	for _, msg := range drain(t, m.begin()) {
		if _, ok := msg.(shellsMsg); ok {
			m = update(t, m, msg)
		}
	}
	if v := m.View(); !strings.Contains(v, "1 shell") {
		t.Errorf("the footer does not name the command:\n%s", v)
	}
}

// The rows of a conversation that is opened again say what they said live.
func TestReplayedRowsOfAgentsAndSkills(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, result, want string }{
		{"task", `{"agent_id":"essay","ok":true,"status":"dispatched","message":"It works in the background."}`, "Backgrounded agent (↓ to manage · ctrl+x a to view)"},
		{"kill_shell", `{"message":"Stopped the subagent tsk_1 (Write).","ok":true}`, "Stopped the subagent tsk_1 (Write)."},
		{"kill_shell", `{"error":"no shell sh_9","ok":false}`, "Error: no shell sh_9"},
		{"skill", `{"name":"style","instructions":"# Rules","ok":true}`, "Successfully loaded skill"},
		{"skill", `{"name":"style","file":"more.md","content":"x","ok":true}`, "Read more.md"},
	} {
		if got, _, _, _, _ := transcriptToolResult(c.name, c.result); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
