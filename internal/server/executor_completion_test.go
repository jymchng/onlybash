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

// A task left RUNNING by a daemon that died is resumed (docs/OPERATIONS.md):
// it runs to its end, and its session goes on with what it had.
func TestResumeTaskLeftRunning(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "first"}, {Text: "second"}})
	ctx := context.Background()
	_, task := seedAgentAndTask(t, srv, "go")
	task.State = core.TaskRunning
	if err := srv.Store.UpdateTask(ctx, task, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitTask(t, srv, task.ID); got.State != core.TaskCompleted || got.Result != "first" {
		t.Fatalf("%s %q %q", got.State, got.Result, got.Error)
	}
}

// Resuming a task that runs here neither starts it twice nor fails it.
func TestResumeRunningTaskIsRefused(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 1"}`}}}, {Text: "done"}, {Text: "a second run"}})
	ctx := context.Background()
	_, task := seedAgentAndTask(t, srv, "go")
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(ctx, task.ID); err == nil {
		t.Error("a running task was started again")
	}
	if got := waitTask(t, srv, task.ID); got.State != core.TaskCompleted || got.Result != "done" {
		t.Fatalf("%s %q %q", got.State, got.Result, got.Error)
	}
}

// cancelStore cancels a run at one step of its start, as a person might.
type cancelStore struct {
	store.Store
	cancel func()
	at     string
}

func (c *cancelStore) UpdateTask(ctx context.Context, task *core.Task, version int64) error {
	if c.at == "attach" {
		c.cancel()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return c.Store.UpdateTask(ctx, task, version)
}

func (c *cancelStore) CompareAndSwapTask(ctx context.Context, task *core.Task, state core.TaskState, version int64) error {
	if c.at == "running" && task.State == core.TaskRunning {
		c.cancel()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return c.Store.CompareAndSwapTask(ctx, task, state, version)
}

// A task cancelled while it starts ends as cancelled: it neither stays
// ACCEPTED nor counts as failed.
func TestCancelWhileStarting(t *testing.T) {
	for _, at := range []string{"attach", "running"} {
		srv, exec := executorHarness(t, []model.FakeTurn{{Text: "too late"}})
		_, task := seedAgentAndTask(t, srv, "go")
		srv.Store = &cancelStore{Store: srv.Store, at: at, cancel: func() { exec.Cancel(task.ID) }}
		if err := exec.Run(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		if got := waitTask(t, srv, task.ID); got.State != core.TaskCancelled {
			t.Errorf("cancelled at %s: %s %q", at, got.State, got.Error)
		}
	}
}
