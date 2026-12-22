package server

import (
	"context"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// completionWatch notes the stored task state each time a task.completed
// event is appended.
type completionWatch struct {
	store.Store
	mu     sync.Mutex
	states []core.TaskState
}

func (w *completionWatch) AppendEvent(ctx context.Context, ev *core.Event) error {
	if ev.Type == "task.completed" {
		if t, err := w.Store.GetTask(ctx, ev.TaskID); err == nil {
			w.mu.Lock()
			w.states = append(w.states, t.State)
			w.mu.Unlock()
		}
	}
	return w.Store.AppendEvent(ctx, ev)
}

// A client that sees task.completed asks for the result at once: the task
// must already be COMPLETED by then, or GET /result answers 409 "task is not
// finished (state RUNNING)". There is one completion event, not two.
func TestTaskCompletedRecordedAfterStateSaved(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "done", Usage: model.Usage{InputTokens: 5, OutputTokens: 1}}})
	watch := &completionWatch{Store: srv.Store}
	srv.Store = watch
	_, task := seedAgentAndTask(t, srv, "go")
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitTask(t, srv, task.ID)
	// The state is saved first, then the event.
	eventually(t, "the completion event", func() bool { return len(taskEvents(t, srv, task.ID, "task.completed")) > 0 })

	events, err := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var completed []*core.Event
	for _, ev := range events {
		if ev.Type == "task.completed" {
			completed = append(completed, ev)
		}
	}
	if len(completed) != 1 {
		t.Fatalf("task.completed events = %d, want 1", len(completed))
	}
	if _, ok := completed[0].Data["turn"]; !ok {
		t.Fatalf("runtime fields dropped from completion: %v", completed[0].Data)
	}
	watch.mu.Lock()
	defer watch.mu.Unlock()
	for _, s := range watch.states {
		if s != core.TaskCompleted {
			t.Fatalf("task.completed recorded while the task was %s", s)
		}
	}
}
