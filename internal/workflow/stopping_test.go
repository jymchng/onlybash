package workflow_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
)

// refusing is a store that does not take changes of runs.
type refusing struct {
	*store.Memory
	on atomic.Bool
}

func (s *refusing) UpdateWorkflowRun(ctx context.Context, r *core.WorkflowRun, v int64) error {
	if s.on.Load() {
		return errors.New("the database is read-only")
	}
	return s.Memory.UpdateWorkflowRun(ctx, r, v)
}

// notes stands in for the server's files.
type notes struct {
	mu sync.Mutex
	m  map[string]core.WorkflowRunState
}

func (n *notes) Keep(id string, s core.WorkflowRunState) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.m[id] = s
	return nil
}
func (n *notes) Drop(id string) { n.mu.Lock(); defer n.mu.Unlock(); delete(n.m, id) }
func (n *notes) Noted(id string) (core.WorkflowRunState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.m[id], nil
}

// A run that a person stops while the store refuses is stopped at once, and the
// daemon after a kill does not go on with it (card #500).
func TestStopOutlivesARefusingStore(t *testing.T) {
	for _, want := range []core.WorkflowRunState{core.WorkflowCancelled, core.WorkflowPaused} {
		t.Run(string(want), func(t *testing.T) {
			ctx, db, kept := context.Background(), store.NewMemory(), &notes{m: map[string]core.WorkflowRunState{}}
			st := &refusing{Memory: db}
			h1 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
			d1 := workflow.NewDriver(h1, workflow.Options{Store: st, Stops: kept, Owner: "a", LeaseTTL: 50 * time.Millisecond, RenewEvery: -1, PollEvery: time.Hour})
			h1.d = d1
			defer d1.Close()
			run, err := d1.Start(ctx, "ses_1", "toy", "intent", workflow.StartOptions{})
			if err != nil {
				t.Fatal(err)
			}
			for r, _ := db.GetWorkflowRun(ctx, run.ID); r.PhaseTaskID == ""; r, _ = db.GetWorkflowRun(ctx, run.ID) {
				time.Sleep(time.Millisecond)
			}
			st.on.Store(true)
			stop := d1.Cancel
			if want == core.WorkflowPaused {
				stop = func(ctx context.Context, id string) (*core.WorkflowRun, error) { return d1.Pause(ctx, id, "") }
			}
			got, err := stop(ctx, run.ID)
			if err != nil || got.State != want || got.Unsaved == "" || d1.UnstoredStops() != 1 {
				t.Fatalf("%+v, %v, %d wait", got, err, d1.UnstoredStops())
			}
			if want == core.WorkflowCancelled {
				waitFor(t, "the phase's task still runs", func() bool {
					task, _ := db.GetWorkflowRun(ctx, run.ID)
					state, _, over := h1.TaskOutcome(ctx, task.PhaseTaskID)
					return over && state == core.TaskCancelled
				})
			}
			time.Sleep(60 * time.Millisecond) // the lease lapses
			h2 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
			d2 := workflow.NewDriver(h2, workflow.Options{Store: db, Stops: kept, Owner: "b", RenewEvery: -1, PollEvery: time.Hour})
			h2.d = d2
			defer d2.Close()
			if _, err := d2.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			if r, _ := db.GetWorkflowRun(ctx, run.ID); r.State != want {
				t.Fatalf("after the restart it is %s", r.State)
			}
			if left, _ := kept.Noted(run.ID); left != "" {
				t.Errorf("the note %q is left", left)
			}
			h2.mu.Lock()
			defer h2.mu.Unlock()
			if len(h2.specs) != 0 {
				t.Error("the next daemon goes on with it")
			}
		})
	}
}

// The driver stores the stop as soon as the store takes it.
func TestStopIsStoredLater(t *testing.T) {
	ctx, db, kept := context.Background(), store.NewMemory(), &notes{m: map[string]core.WorkflowRunState{}}
	st := &refusing{Memory: db}
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := workflow.NewDriver(h, workflow.Options{Store: st, Stops: kept, Owner: "a", RenewEvery: 20 * time.Millisecond, PollEvery: time.Hour})
	h.d = d
	defer d.Close()
	run, err := d.Start(ctx, "ses_1", "toy", "intent", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	st.on.Store(true)
	if _, err := d.Cancel(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	st.on.Store(false)
	waitFor(t, "it is not stored", func() bool {
		r, _ := db.GetWorkflowRun(ctx, run.ID)
		left, _ := kept.Noted(run.ID)
		return r.State == core.WorkflowCancelled && left == "" && d.UnstoredStops() == 0
	})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}
