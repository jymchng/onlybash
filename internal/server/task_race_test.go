package server

import (
	"context"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A subagent can end while its parent's run changes the parent's task. Run
// with -race: nothing orders the two, so a shared field is found every time.
func TestSubagentEventWhileParentChanges(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	agent, task := seedAgentAndTask(t, srv, "go")
	d := exec.delegatorFor(task, 0)
	var wg sync.WaitGroup
	wg.Go(func() { // as the end of a run does
		task.State, task.Error = core.TaskCancelled, "cancelled"
		task.Version++
	})
	d.announce(context.Background(), "subagent.finished", &core.Task{ID: "tsk_child"}, agent, runtime.DelegationOptions{}, nil)
	wg.Wait()
}

// One call of a turn waits for a person, which changes the task's state,
// while another call reports an event.
func TestEventWhileTheStateChanges(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "go")
	sink := exec.eventSink(context.Background(), task, nil, nil)
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := exec.transition(context.Background(), task, core.TaskRunning); err != nil {
			t.Error(err)
		}
	})
	sink(core.Event{Type: "tool.output"})
	wg.Wait()
}

// A client is told that a run was cancelled only once that is saved, and a
// subagent that ends later does not bring the run back.
func TestCancelledIsToldOnceSaved(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	srv.Provider = model.NewScript(model.ScriptStep{Block: true})
	agent, task := seedAgentAndTask(t, srv, "go")
	ctx := context.Background()
	var mu sync.Mutex
	last := ""
	running := make(chan struct{})
	var once sync.Once
	exec.onChange = func(n api.Notification) {
		if n.TaskID != task.ID {
			return
		}
		mu.Lock()
		last = n.State
		mu.Unlock()
		if n.State == string(core.TaskRunning) {
			once.Do(func() { close(running) })
		}
		if core.TaskState(n.State).Terminal() {
			if stored, err := srv.Store.GetTask(ctx, task.ID); err != nil || !stored.State.Terminal() {
				t.Errorf("told %s while the task is %s (%v)", n.State, stored.State, err)
			}
		}
	}
	d := exec.delegatorFor(task, 0) // knows the task as it was before
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	<-running
	exec.Cancel(task.ID)
	ended := waitTask(t, srv, task.ID)
	if ended.State != core.TaskCancelled || ended.FinishedAt == nil || ended.Error != "cancelled" {
		t.Fatalf("%+v", ended)
	}
	d.announce(ctx, "subagent.finished", &core.Task{ID: "tsk_child"}, agent, runtime.DelegationOptions{}, nil)
	exec.flushEvents(task.ID)
	mu.Lock()
	defer mu.Unlock()
	if last != string(core.TaskCancelled) {
		t.Fatalf("the last notice says %s", last)
	}
}
