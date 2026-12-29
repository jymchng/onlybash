package tui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// silentHost takes prompts and gives no answer until it is told to.
type silentHost struct {
	mu          sync.Mutex
	keys        []string
	answer      bool
	interrupted []string
}

func (h *silentHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/agents/agt_1/tasks"):
		h.keys = append(h.keys, r.Header.Get("Idempotency-Key"))
		if h.answer {
			_ = json.NewEncoder(w).Encode(map[string]any{"task_id": "tsk_1", "status": "PENDING", "from_program": true})
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"code":"remote_host","message":"host \"box\": timed out"}}`))
	case strings.Contains(r.URL.Path, "tsk_1"):
		h.interrupted = append(h.interrupted, r.URL.Path)
		_, _ = w.Write([]byte(`{}`))
	default:
		_, _ = w.Write([]byte(`{}`))
	}
}

func silent(t *testing.T) (*silentHost, *model) {
	t.Helper()
	h := &silentHost{}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	m := onHost(t)
	m.opts.Client = client.New(srv.URL).Rebase("/v1/remote/hosts/box")
	m.opts.AgentID, m.sessionID = "agt_1", "ses_1"
	return h, &m
}

// A prompt that got no answer was an error after 30 s although the host had it
// and worked on it: its answer was never shown, and "try again" did it twice.
func TestPromptWithoutAnAnswer(t *testing.T) {
	t.Setenv(sandbox.InCommand, "") // also when an agent runs this test
	h, m := silent(t)
	m.startTurn()
	msg := m.submit("deploy it")()
	lost, ok := msg.(hostSilentMsg)
	if !ok {
		t.Fatalf("%T %+v", msg, msg)
	}
	again := m.hostSilent(lost)
	if !m.running || !strings.Contains(squash(saidInHistory(m)), "box does not answer (host \"box\": timed out). Your prompt is sent again until it answers; it runs once.") {
		t.Fatalf("running %t: %s", m.running, saidInHistory(m))
	}
	h.mu.Lock()
	h.answer = true
	h.mu.Unlock()
	started, ok := again().(turnStartedMsg)
	if !ok || started.taskID != "tsk_1" {
		t.Fatalf("%+v", started)
	}
	if len(h.keys) != 2 || h.keys[0] == "" || h.keys[0] != h.keys[1] {
		t.Fatalf("keys %q", h.keys)
	}
	next, _ := m.Update(started)
	*m = next.(model)
	if m.taskID != "tsk_1" || m.aside.wait != nil || strings.Contains(saidInHistory(m), "not answer") {
		t.Fatalf("%q %v %s", m.taskID, m.aside.wait, saidInHistory(m))
	}
	if n := strings.Count(squash(saidInHistory(m)), "takes this program for one that the agent started"); n != 1 {
		t.Errorf("taken for a program: said %d times in %s", n, saidInHistory(m))
	}
}

// Given up with esc, the prompt may have arrived: it says so, sends nothing
// more, and a turn that turns out to have started is stopped.
func TestPromptGivenUp(t *testing.T) {
	h, m := silent(t)
	m.startTurn()
	lost := m.submit("deploy it")().(hostSilentMsg)
	m.hostSilent(lost)
	turn := m.turn
	m.interrupt()
	if m.running || !strings.Contains(m.errTexts[m.errNext], "may have reached box all the same") {
		t.Fatalf("running %t: %v", m.running, m.errTexts)
	}
	if m.hostSilent(lost) != nil {
		t.Fatal("sent again")
	}
	stop, late := m.startedLate(turnStartedMsg{taskID: "tsk_1", sent: turn + 1})
	if !late || stop == nil {
		t.Fatal("the late turn goes on")
	}
	stop()
	if len(h.interrupted) == 0 {
		t.Fatal("not stopped on the host")
	}
}

// The turn goes on there however long the network is away.
func TestStreamOfAHostComesBack(t *testing.T) {
	_, m := silent(t)
	m.running, m.taskID, m.reconnectRow = true, "tsk_1", -1
	gone := &client.APIError{Status: 502, Code: "remote_host", Message: "timed out"}
	next, _ := m.reconnectOrFinish(io.ErrUnexpectedEOF) // the stream itself broke off
	if *m = *next; strings.Contains(saidInHistory(m), "attempt 1/3") {
		t.Error("gives up after three")
	}
	for range 40 {
		next, cmd := m.Update(streamReconnectFailedMsg{err: gone, taskID: "tsk_1"})
		if *m = next.(model); !m.running || cmd == nil {
			t.Fatal("given up")
		}
	}
	if got := saidInHistory(m); strings.Count(got, "not answer") != 1 || !strings.Contains(squash(got), "The turn goes on there") {
		t.Fatal(got)
	}
	last, _ := m.Update(streamReconnectFailedMsg{err: &client.APIError{Status: 404, Code: "not_found", Message: "no such task"}, taskID: "tsk_1"})
	if *m = last.(model); m.running {
		t.Error("waits for a turn that the host does not have")
	}
	if hostRetryPause(1) > hostRetryPause(3) || hostRetryPause(1000) != hostRetryPause(20) {
		t.Error("the pauses")
	}
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// An answer that got no confirmation was called lost and not sent again; when
// it really was lost, the turn waited on the host for good.
func TestAnswerToAHostIsSentAgain(t *testing.T) {
	_, m := silent(t)
	m.startTurn()
	gone := &client.APIError{Status: 502, Code: "remote_host", Message: "timed out"}
	replies := []error{gone, gone, &client.APIError{Status: 409, Code: "conflict", Message: "approval already approved"}}
	n := 0
	msg := m.sendAnswer(false, func(context.Context) error { n++; return replies[n-1] })()
	for range 2 {
		lost, ok := msg.(answerSilentMsg)
		if !ok {
			t.Fatalf("%T %+v", msg, msg)
		}
		msg = m.answerSilent(lost)()
		if !strings.Contains(squash(saidInHistory(m)), "Your answer is sent again until it arrives") {
			t.Fatal(saidInHistory(m))
		}
	}
	done, ok := msg.(questionAnsweredMsg)
	if !ok || done.err != nil || n != 3 {
		t.Fatalf("%T %+v after %d", msg, msg, n)
	}
	m.Update(done)
	if m.aside.wait != nil {
		t.Error("still waits")
	}
	// After esc a yes must not arrive any more.
	m.interrupt()
	if m.answerSilent(answerSilentMsg{turn: m.turn, err: gone}) != nil {
		t.Error("sent after the turn was stopped")
	}
}
