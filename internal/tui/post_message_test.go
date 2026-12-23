package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// TestQueuedPromptGoesToRunningTurn: a prompt typed during a turn is
// posted to the turn, shown as queued until the turn reads it, then drawn
// in the conversation; a refused post stays queued for the next turn.
func TestQueuedPromptGoesToRunningTurn(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/messages") {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, r.URL.RawQuery+string(b))
			no := refuse
			mu.Unlock()
			if no {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"no turn"}}`))
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"queued"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.sessionID, m.taskID, m.running = "ses_1", "tsk_1", true

	m.enqueue("use subagents to help you")
	cmd := m.postToTurn("use subagents to help you")
	if cmd == nil || len(m.posted) != 1 || len(m.queued) != 0 {
		t.Fatalf("posted %v queued %v", m.posted, m.queued)
	}
	m = update(t, m, cmd())
	if len(m.posted) != 1 || !strings.Contains(m.View(), "Queued") {
		t.Fatal("an accepted prompt shows as queued until the turn reads it")
	}
	mu.Lock()
	if len(bodies) != 1 || !strings.HasPrefix(bodies[0], "task_id=tsk_1{") || !strings.Contains(bodies[0], "use subagents to help you") {
		t.Fatalf("bodies %v", bodies)
	}
	mu.Unlock()
	id := m.posted[0].id
	next, _ := m.handleEvent(&core.Event{Type: "user.message", Data: map[string]any{"ids": []any{id}, "texts": []any{"use subagents to help you"}}})
	m = next.(model)
	if len(m.posted) != 0 || !strings.Contains(stripANSI(strings.Join(m.history, "")), "use subagents to help you") {
		t.Fatalf("read prompt not in the conversation: posted %v", m.posted)
	}

	// No turn running on the daemon: the prompt stays in the local queue.
	mu.Lock()
	refuse = true
	mu.Unlock()
	m.enqueue("second")
	m = update(t, m, m.postToTurn("second")())
	if len(m.posted) != 0 || len(m.queued) != 1 || m.queued[0] != "second" {
		t.Fatalf("refused prompt: posted %v queued %v", m.posted, m.queued)
	}

	// Commands are never posted.
	m.enqueue("/clear")
	if m.postToTurn("/clear") != nil {
		t.Fatal("a slash command was posted to the turn")
	}
}

// TestUnreadPromptsReturnWhenTurnEnds: prompts a turn never read (it
// failed or was stopped) go back to the front of the queue.
func TestUnreadPromptsReturnWhenTurnEnds(t *testing.T) {
	m := newModel(plainOpts())
	m.posted = []postedMsg{{id: "a", text: "one"}}
	m.queued = []string{"/help"}
	m.running = false
	m.reclaimPosted()
	if len(m.posted) != 0 || len(m.queued) != 2 || m.queued[0] != "one" {
		t.Fatalf("queued %v", m.queued)
	}
}
