package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// inboxServer is a daemon whose turn holds messages; read are those the model
// has seen.
type inboxServer struct {
	held    []string
	deletes int
	broken  bool
}

func (s *inboxServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case !strings.HasSuffix(r.URL.Path, "/ses_1/messages"):
		http.NotFound(w, r)
	case r.Method == "POST":
		var in struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		s.held = append(s.held, in.ID)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("{}"))
	case s.broken:
		http.NotFound(w, r) // a daemon of an older version
	default:
		s.deletes++
		got := []string{}
		for _, id := range r.URL.Query()["id"] {
			if i := slices.Index(s.held, id); i >= 0 {
				s.held = slices.Delete(s.held, i, i+1)
				got = append(got, id)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"withdrawn": got})
	}
}

func queueModel(t *testing.T) (model, *inboxServer) {
	t.Helper()
	s := &inboxServer{}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	o := plainOpts()
	o.Client = client.New(ts.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.startTurn()
	m.sessionID, m.taskID = "ses_1", "tsk_1"
	return m, s
}

// send types a prompt during the turn; its post arrives.
func send(t *testing.T, m model, text string) model {
	t.Helper()
	m.enqueue(text)
	if cmd := m.postToTurn(text); cmd != nil {
		m = update(t, m, cmd())
	}
	return m
}

func event(m model, ev *core.Event) model {
	next, _ := m.handleEvent(ev)
	return *next
}

// up presses ↑ and hands back the question to the daemon, if there is one.
func up(m model) (model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyUp})
	return next.(model), cmd
}

// takeBackAnswer runs the commands of cmd until the daemon's answer, and applies it.
func takeBackAnswer(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = takeBackAnswer(t, m, c)
		}
	case withdrawnMsg:
		m = update(t, m, msg)
	}
	return m
}

func TestUpTakesBackAllThatWaits(t *testing.T) {
	m, s := queueModel(t)
	m = send(t, m, "first")
	m = send(t, m, "a second")
	m = send(t, m, "!make")
	m = send(t, m, "second")
	m.input.SetValue("a draft")
	if len(s.held) != 3 {
		t.Fatalf("the daemon holds %v", s.held)
	}
	m, cmd := up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "first\na second\nsecond\na draft" {
		t.Fatalf("prompt %q", m.composedInput())
	}
	if len(s.held) != 0 || len(m.posted) != 0 || !slices.Equal(m.queued, []string{"!make"}) || m.shellMode {
		t.Errorf("daemon %v, posted %v, queued %v", s.held, m.posted, m.queued)
	}
	if n := len(m.inputHistory); n < 3 || !slices.Equal(m.inputHistory[n-3:], []string{"first", "a second", "second"}) {
		t.Errorf("history %q", m.inputHistory)
	}
	// With text in the prompt the shell line stays; ↑ is the history.
	if m, _ = up(m); len(m.queued) != 1 {
		t.Error("the shell line was taken back beside a draft")
	}
}

// "/clear" and a message in one prompt are a command with arguments: the
// message would be lost. The command comes back alone, and what waits before
// it stays with the turn.
func TestUpTakesBackACommandAlone(t *testing.T) {
	m, s := queueModel(t)
	m = send(t, m, "before")
	m = send(t, m, "/clear")
	m = send(t, m, "fix it")
	m, cmd := up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "fix it" || !slices.Equal(m.queued, []string{"/clear"}) || len(m.posted) != 1 || len(s.held) != 1 {
		t.Fatalf("prompt %q, queued %q, posted %v, held %v", m.composedInput(), m.queued, m.posted, s.held)
	}
	m, cmd = up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "fix it" || len(m.queued) != 1 || !strings.Contains(m.View(), "into an empty prompt") {
		t.Fatalf("prompt %q, queued %q\n%s", m.composedInput(), m.queued, m.View())
	}
	m.input.Reset()
	m, cmd = up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "/clear" || len(m.queued) != 0 || len(m.posted) != 1 {
		t.Fatalf("prompt %q, queued %q", m.composedInput(), m.queued)
	}
	m, cmd = up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "/clear" || len(m.posted) != 1 {
		t.Errorf("prompt %q", m.composedInput())
	}
}

func TestUpTakesBackShellLinesAlone(t *testing.T) {
	m, _ := queueModel(t)
	m = send(t, m, "!make")
	m = send(t, m, "!ls")
	m, _ = up(m)
	if !m.shellMode || m.composedInput() != "make\nls" || len(m.queued) != 0 {
		t.Errorf("shell %v, prompt %q, queued %v", m.shellMode, m.composedInput(), m.queued)
	}
}

// What the turn has read is not taken back: it would be sent twice.
func TestUpLeavesWhatTheTurnHasRead(t *testing.T) {
	m, s := queueModel(t)
	m = send(t, m, "first")
	m = send(t, m, "second")
	read := s.held[0]
	s.held = s.held[1:]
	m, cmd := up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "second" || len(m.posted) != 1 || m.posted[0].id != read {
		t.Fatalf("prompt %q, posted %v", m.composedInput(), m.posted)
	}
	m = event(m, &core.Event{Type: "user.message", Data: map[string]any{"ids": []any{read}, "texts": []any{"first"}}})
	if out := stripANSI(strings.Join(m.history, "")); len(m.posted) != 0 || strings.Count(out, "first") != 1 {
		t.Errorf("posted %v:\n%s", m.posted, out)
	}

	// An older daemon cannot give anything back: it stays, and is said.
	s.broken = true
	m.input.Reset()
	m = send(t, m, "third")
	m, cmd = up(m)
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "" || len(m.posted) != 1 || !strings.Contains(m.View(), "Not taken back") {
		t.Errorf("prompt %q, posted %v:\n%s", m.composedInput(), m.posted, m.View())
	}
}

// The daemon is asked only when it has every message, and nothing goes out
// before it has answered.
func TestUpWaitsForThePostAndTheAnswer(t *testing.T) {
	m, s := queueModel(t)
	m.enqueue("late")
	post := m.postToTurn("late")
	m, cmd := up(m)
	if m = takeBackAnswer(t, m, cmd); s.deletes != 0 || len(m.posted) != 1 {
		t.Fatalf("asked before the message was there: %d, posted %v", s.deletes, m.posted)
	}
	next, cmd := m.Update(post())
	m = next.(model)
	// The turn ends before the answer: the message is not sent as the next one.
	m.running = false
	m = update(t, m, nil)
	if m.running || len(m.queued) != 0 {
		t.Fatalf("sent it: queued %v", m.queued)
	}
	if m = takeBackAnswer(t, m, cmd); m.composedInput() != "late" || len(m.posted)+len(m.queued) != 0 || m.running {
		t.Errorf("prompt %q, posted %v, queued %v", m.composedInput(), m.posted, m.queued)
	}

	// Refused by a turn that is over: it comes back all the same.
	m, _ = queueModel(t)
	m.enqueue("refused")
	m.postToTurn("refused")
	m, _ = up(m)
	m.running = false
	if m = update(t, m, postResultMsg{id: m.posted[0].id}); m.composedInput() != "refused" || m.running {
		t.Errorf("prompt %q, running %v", m.composedInput(), m.running)
	}
}

func TestSentPromptsAreGrayUntilTheModelStarts(t *testing.T) {
	withColours(t)
	m, _ := queueModel(t)
	m.opts.Plain = false
	gray, read := renderUserTurn(&m.opts, "hello", true), RenderUserTurn(&m.opts, "hello")
	if gray == read || stripANSI(gray) != stripANSI(read) {
		t.Fatalf("%q, %q", gray, read)
	}
	m.queued = []string{"hello"}
	m.running = false
	m = update(t, m, nil) // it goes out
	if last := m.history[len(m.history)-1]; !m.running || m.queueState == nil || len(m.queueState.gray) != 1 || last != m.queueState.gray[0].gray {
		t.Fatalf("running %v, last %q", m.running, last)
	}
	want := m.queueState.gray[0].read
	m = event(m, &core.Event{Type: "model.delta", Data: map[string]any{"text": "hi"}})
	if !slices.Contains(m.history, want) || len(m.queueState.gray) != 0 {
		t.Error("still gray after the model has started")
	}
	// A turn that ended without an answer leaves none gray.
	m.addSent("again")
	m.running = false
	if m = update(t, m, nil); len(m.queueState.gray) != 0 {
		t.Error("gray after the turn")
	}
}
