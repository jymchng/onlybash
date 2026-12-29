package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// sideServer answers the questions of /btw with "**answer N**" and keeps what
// it was asked.
func sideServer(t *testing.T) (*client.Client, func() []string) {
	c, asked, _ := sideServerGone(t)
	return c, asked
}

// sideServerGone also says which conversations were deleted.
func sideServerGone(t *testing.T) (_ *client.Client, askedOf, goneOf func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked, gone []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if text, _ := body["input"].(string); text != "" {
			asked = append(asked, text)
		}
		if r.Method == http.MethodDelete {
			gone = append(gone, r.URL.Path)
		}
		if text, _ := body["task"].(string); text != "" {
			asked = append(asked, "subtask: "+text)
		}
		fmt.Fprintf(w, `{"id":"ses_side","session_id":"ses_side","task_id":"tsk_side","state":"COMPLETED","output":"**answer %d**","entries":[]}`, len(asked))
	}))
	t.Cleanup(srv.Close)
	read := func(list *[]string) func() []string {
		return func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), *list...) }
	}
	return client.New(srv.URL), read(&asked), read(&gone)
}

// The copy that answers /btw or /recap goes when it has answered: it was in
// /list-agents and stayed in the daemon's list of conversations.
func TestSideQuestionLeavesNoConversation(t *testing.T) {
	c, _, gone := sideServerGone(t)
	m := newModel(plainOpts())
	m.opts.Client, m.sessionID = c, "ses_1"
	if text, err := m.answerAside(t.Context(), "why?")(); err != nil || text != "**answer 1**" {
		t.Fatalf("%q %v", text, err)
	}
	if got := gone(); len(got) != 1 || !strings.HasSuffix(got[0], "/sessions/ses_side") {
		t.Errorf("deleted %q", got)
	}
}

// sendLine sends a line and returns what it started.
func sendLine(t *testing.T, m model, line string) (model, tea.Cmd) {
	t.Helper()
	m = typeText(t, m, line)
	next, cmd := m.Update(kEnter)
	return next.(model), cmd
}

func TestSideQuestionHasASheet(t *testing.T) {
	c, asked := sideServer(t)
	was, copied := osc52, ""
	osc52 = func(s string) { copied = s }
	defer func() { osc52 = was }()
	t.Setenv("PATH", t.TempDir()) // no clipboard tools
	m := newModel(styledOpts())
	m.width, m.height, m.opts.Client, m.sessionID = 100, 40, c, "ses_1"
	history := len(m.history)
	see := func(what string, want bool) {
		t.Helper()
		if got := strings.Contains(stripANSI(m.View()), what); got != want {
			t.Fatalf("%q on the screen: %v, want %v:\n%s", what, got, want, stripANSI(m.View()))
		}
	}

	m, cmd := sendLine(t, m, "/btw first one?")
	see("Answering", true)
	m = update(t, m, cmd())
	see("answer 1", true)
	see("**", false)
	if len(m.history) != history {
		t.Error("it joined the conversation")
	}
	m, _ = strike(t, m, "c")
	if copied != "**answer 1**" {
		t.Errorf("copied %q", copied)
	}
	m, _ = strike(t, m, "space")
	see("answer 1", false)

	m, cmd = sendLine(t, m, "/btw and the second?")
	m = update(t, m, cmd())
	if a := asked(); len(a) != 2 || a[0] != "first one?" || !strings.Contains(a[1], "first one?\nAnswer: **answer 1**") || !strings.HasSuffix(a[1], "and the second?") {
		t.Fatalf("asked %q", a)
	}
	see("❯ first one?", true)
	see("answer 2", true)
	for _, k := range [][2]string{{"[", "answer 1"}, {"]", "answer 2"}, {"shift+left", "answer 1"}, {"shift+right", "answer 2"}, {"tab", "answer 1"}, {"shift+tab", "answer 2"}} {
		m, _ = strike(t, m, k[0])
		see(k[1], true)
	}
	m, _ = strike(t, m, "x")
	see("first one?", false)
	m, _ = strike(t, m, "esc")

	// Without a question it is there again.
	m, _ = sendLine(t, m, "/btw")
	see("answer 2", true)

	// f goes on with it in a subagent.
	m, cmd = strike(t, m, "f")
	see("answer 2", false)
	if cmd == nil {
		t.Fatal("f did nothing")
	}
	cmd()
	if a := asked(); !strings.Contains(a[len(a)-1], "subtask: ") || !strings.Contains(a[len(a)-1], "answer 2") {
		t.Errorf("asked %q", a)
	}

	// Esc while it is asked ends it, and its answer comes to nothing.
	m, cmd = sendLine(t, m, "/btw never mind")
	m, _ = strike(t, m, "esc")
	m = update(t, m, cmd())
	m, _ = sendLine(t, m, "/btw")
	see("never mind", false)
	see("answer 2", true)

	// Another conversation has its own.
	m, _ = strike(t, m, "esc")
	m.conv++
	m, _ = sendLine(t, m, "/btw")
	see("Usage: /btw", true)
}

// ctrl+x enter: what is typed waits for the end of the turn, a command that
// Enter would run at once too, and with the menu open.
func TestQueueSubmit(t *testing.T) {
	for _, line := range []string{"and then this", "/status", "/stat"} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m.startTurn()
		m = typeText(t, m, line)
		m, cmd := strike(t, m, "ctrl+x", "enter")
		if len(m.queued) != 1 || m.queued[0] != line || m.input.Value() != "" || m.info != nil || cmd != nil || m.menuOpen {
			t.Errorf("%s: queued %q, draft %q, sheet %v", line, m.queued, m.input.Value(), m.info != nil)
		}
	}
	// With no turn it is sent, not completed.
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = typeText(t, m, "what is /stat")
	if m, _ = strike(t, m, "ctrl+x", "enter"); !m.running || m.input.Value() != "" {
		t.Errorf("running %v, draft %q", m.running, m.input.Value())
	}
}

// strike presses keys by their names, as keybindings.json has them.
func strike(t *testing.T, m model, keys ...string) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		msg, ok := keyMsgFor(k)
		if !ok {
			t.Fatalf("no key %q", k)
		}
		next, c := m.Update(msg)
		m, cmd = next.(model), c
	}
	return m, cmd
}
