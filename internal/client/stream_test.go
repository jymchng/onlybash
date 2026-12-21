package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// drainEvents reads events until the stream closes or ctx expires, returning
// what arrived and whether the stream terminated.
func drainEvents(t *testing.T, s *EventStream) []*core.Event {
	t.Helper()
	var got []*core.Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-s.Events:
			if !ok {
				return got
			}
			got = append(got, ev)
		case <-deadline:
			t.Fatalf("timed out after %d events", len(got))
		}
	}
}

func TestStreamEventsTwoFramesInOrder(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("accept %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ": ping\n\n")
		_, _ = io.WriteString(w, "data: {\"event_id\":\"e1\",\"type\":\"task.started\"}\n\n")
		_, _ = io.WriteString(w, "data: {\"event_id\":\"e2\",\"type\":\"tool.start\",\"data\":{\"tool\":\"bash\"}}\n\n")
		_, _ = io.WriteString(w, "data: {\"event_id\":\"e3\",\"type\":\"task.completed\"}\n\n")
	}))
	defer srv.Close()

	s, err := New(srv.URL).StreamEvents(context.Background(), "tsk_1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	got := drainEvents(t, s)
	if len(got) != 3 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	if got[0].Type != "task.started" || got[1].Type != "tool.start" || got[2].Type != "task.completed" {
		t.Fatalf("unexpected order: %v %v %v", got[0].Type, got[1].Type, got[2].Type)
	}
	if got[1].Data["tool"] != "bash" {
		t.Fatalf("payload lost: %+v", got[1])
	}
}

func TestStreamEventsCancelClosesEvents(t *testing.T) {
	t.Parallel()
	var closed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, "data: {\"type\":\"task.started\"}\n\n")
		w.(http.Flusher).Flush()
		// Block until the client disconnects.
		<-r.Context().Done()
		closed.Store(true)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	s, err := New(srv.URL).StreamEvents(ctx, "tsk_1")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-s.Events:
		if ev.Type != "task.started" {
			t.Fatalf("event %q", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no first event")
	}
	cancel()
	s.Close()
	select {
	case _, ok := <-s.Events:
		if ok {
			t.Fatal("events still open after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("events channel did not close")
	}
}

func TestStreamEventsMapsErrorEnvelope(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"task not found"}}`)
	}))
	defer srv.Close()

	_, err := New(srv.URL).StreamEvents(context.Background(), "tsk_missing")
	if err == nil || !IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestStreamEventsFromCursorAndLastSeq(t *testing.T) {
	t.Parallel()
	after := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after <- r.URL.Query().Get("after_seq")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "id: 6\ndata: {\"seq\":6,\"type\":\"note\"}\n\nid: 7\ndata: {\"seq\":7,\"type\":\"task.completed\"}\n\n")
	}))
	defer srv.Close()

	s, err := New(srv.URL).StreamEventsFrom(context.Background(), "tsk_1", 5)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := drainEvents(t, s)
	if len(got) != 2 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	if seq := s.LastSeq(); seq != 7 {
		t.Fatalf("LastSeq = %d, want 7", seq)
	}
	if q := <-after; q != "5" {
		t.Fatalf("after_seq = %q, want 5", q)
	}
}

// S28-6: FollowEvents reconnects after the server closes the connection
// mid-task, resumes from LastSeq, and sees no duplicate.
func TestFollowEventsResumesAfterDrop(t *testing.T) {
	// Not parallel: it shortens the retry pacing.
	base, max := followRetryBase, followRetryMax
	followRetryBase, followRetryMax = time.Millisecond, 5*time.Millisecond
	defer func() { followRetryBase, followRetryMax = base, max }()

	var mu sync.Mutex
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cursors = append(cursors, r.URL.Query().Get("after_seq"))
		n := len(cursors)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		send := func(seq int64, typ string) {
			fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,\"type\":%q}\n\n", seq, seq, typ)
		}
		if n == 1 {
			send(1, "task.started")
			send(2, "tool.start")
			fl.Flush()
			return // the connection ends mid-task
		}
		send(3, "tool.end")
		send(4, "model.delta")
		send(5, "task.completed")
		fl.Flush()
	}))
	defer srv.Close()

	var got []int64
	err := New(srv.URL).FollowEvents(context.Background(), "tsk_1", 0, func(ev *core.Event) { got = append(got, ev.Seq) })
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[1 2 3 4 5]" {
		t.Fatalf("events %v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(cursors) < 2 || cursors[1] != "2" {
		t.Fatalf("reconnect cursors %v, want the second to resume after 2", cursors)
	}
}

// A failed task ends FollowEvents with the task's error.
func TestFollowEventsReturnsTaskError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "id: 1\ndata: {\"seq\":1,\"type\":\"task.failed\",\"data\":{\"error\":\"provider down\"}}\n\n")
	}))
	defer srv.Close()

	err := New(srv.URL).FollowEvents(context.Background(), "tsk_1", 0, nil)
	if err == nil || err.Error() != "provider down" {
		t.Fatalf("err = %v, want the task error", err)
	}
}
