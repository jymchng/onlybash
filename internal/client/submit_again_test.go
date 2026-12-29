package client

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// flaky answers POST …/tasks once by closing the connection: with before, it
// did not read the request, else the turn was started.
type flaky struct {
	mu      sync.Mutex
	drops   int
	keys    []string
	started map[string]bool
}

func (f *flaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := r.Header.Get("Idempotency-Key")
	f.keys = append(f.keys, key)
	f.started[key] = true
	if f.drops > 0 {
		f.drops--
		conn, _, _ := http.NewResponseController(w).Hijack()
		_ = conn.(*net.TCPConn).SetLinger(0) // connection reset by peer
		_ = conn.Close()
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte(`{"task_id":"tsk_1"}`))
}

// A request to start a turn whose answer is lost is sent again with the same
// key, so the turn starts once (card #500).
func TestSubmitIsSentAgainWithItsKey(t *testing.T) {
	f := &flaky{drops: 2, started: map[string]bool{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := New(srv.URL)
	ref, err := c.SubmitTask(context.Background(), "agt", TaskSubmit{Input: "go"}, "")
	if err != nil || ref.TaskID != "tsk_1" || len(f.started) != 1 || f.started[""] {
		t.Fatalf("%+v, %v, keys %q", ref, err, f.keys)
	}
	if _, err := c.SubmitTask(context.Background(), "agt", TaskSubmit{Input: "go"}, ""); err != nil || len(f.started) != 2 {
		t.Fatalf("the same prompt later is another turn: %v, %q", err, f.keys)
	}
}

// When the person sends the prompt again after an error that leaves open
// whether it started, it has the key of the first.
func TestSubmitAfterALostAnswerKeepsTheKey(t *testing.T) {
	f := &flaky{drops: 1 << 30, started: map[string]bool{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := New(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := c.SubmitTask(ctx, "agt", TaskSubmit{Input: "go"}, ""); err == nil {
		t.Fatal("no error")
	}
	f.mu.Lock()
	f.drops = 0
	f.mu.Unlock()
	if _, err := c.SubmitTask(context.Background(), "agt", TaskSubmit{Input: "go"}, ""); err != nil || len(f.started) != 1 || f.started[""] {
		t.Fatalf("%v, keys %q", err, f.keys)
	}
}

// So it does after the server said 5xx: the store may have taken the task.
func TestSubmitAfterAServerErrorKeepsTheKey(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"the store does not answer"}}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_1"}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	if _, err := c.SubmitTask(context.Background(), "agt", TaskSubmit{Input: "go"}, ""); err == nil {
		t.Fatal("no error")
	}
	if _, err := c.SubmitTask(context.Background(), "agt", TaskSubmit{Input: "go"}, ""); err != nil || len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("%v, keys %q", err, keys)
	}
}
