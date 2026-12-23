package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// movingStore changes the task each time someone is about to change it, as a
// run that begins or ends at that moment does.
type movingStore struct {
	*store.Memory
	to []core.TaskState
}

func (m *movingStore) CompareAndSwapTask(ctx context.Context, t *core.Task, state core.TaskState, version int64) error {
	if len(m.to) > 0 {
		cur, err := m.Memory.GetTask(ctx, t.ID)
		if err != nil {
			return err
		}
		was := cur.State
		cur.State, m.to = m.to[0], m.to[1:]
		if err := m.Memory.CompareAndSwapTask(ctx, cur, was, cur.Version); err != nil {
			return err
		}
	}
	return m.Memory.CompareAndSwapTask(ctx, t, state, version)
}

// A turn that begins just as it is cancelled is stopped, not left running
// with an error for the person; one that ends just then stays ended.
func TestCancelWhileTheTaskMovesOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		to      []core.TaskState
		status  int
		state   core.TaskState
		stopped int
	}{
		{"begins", []core.TaskState{core.TaskRunning}, http.StatusOK, core.TaskCancelled, 1},
		{"begins and ends", []core.TaskState{core.TaskRunning, core.TaskCompleted}, http.StatusConflict, core.TaskCompleted, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv, mem := newTestAPI(t)
			srv.deps.Store = &movingStore{Memory: mem, to: c.to}
			stopped := 0
			srv.CancelTask = func(string) { stopped++ }
			h := srv.Handler()
			agent := createTestAgent(t, h, "cancel")
			ctx := context.Background()
			if err := mem.CreateTask(ctx, &core.Task{ID: "tsk_c", AgentID: agent.ID, State: core.TaskAccepted, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
				t.Fatal(err)
			}
			rec := doReq(t, h, "POST", "/v1/tasks/tsk_c/cancel", nil, nil)
			if rec.Code != c.status {
				t.Errorf("status %d, want %d: %s", rec.Code, c.status, rec.Body)
			}
			if task, err := mem.GetTask(ctx, "tsk_c"); err != nil || task.State != c.state {
				t.Errorf("the task is %v, %v; want %s", task, err, c.state)
			}
			if stopped != c.stopped {
				t.Errorf("the run was stopped %d times, want %d", stopped, c.stopped)
			}
		})
	}
}
