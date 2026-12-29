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

// Who stops a subagent stops what it started, too: nobody hears of that, and
// it went on at the person's cost. A conversation's agents and a teammate's go on.
func TestCancelSubagentStopsItsOwn(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "cancel")
	ctx := context.Background()
	add := func(id, parent string, meta map[string]string) {
		if err := mem.CreateTask(ctx, &core.Task{ID: id, ParentTaskID: parent, AgentID: agent.ID, State: core.TaskRunning, Input: "x", Metadata: meta, CreatedAt: core.Now(), Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	add("tsk_main", "", nil)
	add("tsk_a", "tsk_main", nil)
	add("tsk_a1", "tsk_a", nil)
	add("tsk_a11", "tsk_a1", nil)
	add("tsk_b", "tsk_main", nil)
	add("tsk_mate", "tsk_main", map[string]string{"teammate": "ann"})
	add("tsk_m1", "tsk_mate", nil)
	states := func() (out string) {
		for _, id := range []string{"tsk_main", "tsk_a", "tsk_a1", "tsk_a11", "tsk_b", "tsk_mate", "tsk_m1"} {
			task, err := mem.GetTask(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			out += string(task.State[0])
		}
		return out
	}
	for _, c := range []struct{ id, want string }{{"tsk_a", "RCCCRRR"}, {"tsk_mate", "RCCCRCR"}, {"tsk_main", "CCCCRCR"}} {
		if rec := doReq(t, h, "POST", "/v1/tasks/"+c.id+"/cancel", nil, nil); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.id, rec.Code, rec.Body)
		}
		if got := states(); got != c.want {
			t.Errorf("%s stopped: %s, want %s", c.id, got, c.want)
		}
	}
}
