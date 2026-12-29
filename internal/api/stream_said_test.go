package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func streamOf(t *testing.T, srv *Server, path string) string {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	hc := &http.Client{Timeout: 20 * time.Second}
	resp, err := hc.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A task that is over without its last event in the log: the stream says how it
// ended (card #500). A client that has the event already gets nothing again.
func TestStreamSaysHowATaskEnded(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx, ago := context.Background(), core.Now().Add(-time.Minute)
	for state, want := range map[core.TaskState]string{
		core.TaskCompleted: `"output":"four"`, core.TaskFailed: `"error":"no luck"`, core.TaskCancelled: `"type":"task.cancelled"`,
	} {
		id := "tsk_" + string(state)
		if err := mem.CreateTask(ctx, &core.Task{ID: id, State: state, Result: "four", Error: "no luck", FinishedAt: &ago, CreatedAt: ago, Version: 1}); err != nil {
			t.Fatal(err)
		}
		if err := mem.AppendEvent(ctx, &core.Event{TaskID: id, Type: "usage"}); err != nil {
			t.Fatal(err)
		}
		got := streamOf(t, srv, "/v1/tasks/"+id+"/events/stream")
		if !strings.Contains(got, want) || !strings.Contains(got, `"from_state":true`) || !strings.Contains(got, "id: 2\n") {
			t.Errorf("%s: %s", state, got)
		}
	}
	if err := mem.AppendEvent(ctx, &core.Event{TaskID: "tsk_" + string(core.TaskCompleted), Type: "task.completed"}); err != nil {
		t.Fatal(err)
	}
	if got := streamOf(t, srv, "/v1/tasks/tsk_"+string(core.TaskCompleted)+"/events/stream?after_seq=2"); strings.Contains(got, "data:") {
		t.Errorf("the end again: %s", got)
	}
}

// While the server still has events of the task to store, the stream waits for
// them, however long the task is over.
func TestStreamWaitsForEventsThatAreLate(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx, ago := context.Background(), core.Now().Add(-time.Minute)
	if err := mem.CreateTask(ctx, &core.Task{ID: "tsk_late", State: core.TaskCompleted, FinishedAt: &ago, CreatedAt: ago, Version: 1}); err != nil {
		t.Fatal(err)
	}
	var pending atomic.Bool
	pending.Store(true)
	srv.EventsPending = func(string) bool { return pending.Load() }
	go func() {
		time.Sleep(700 * time.Millisecond)
		_ = mem.AppendEvent(ctx, &core.Event{TaskID: "tsk_late", Type: "task.completed", Data: map[string]any{"output": "logged"}})
		pending.Store(false)
	}()
	if got := streamOf(t, srv, "/v1/tasks/tsk_late/events/stream"); !strings.Contains(got, `"logged"`) || strings.Contains(got, "from_state") {
		t.Fatalf("%s", got)
	}
}
