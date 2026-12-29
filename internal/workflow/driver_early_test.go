package workflow_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
)

// slowStore takes its time to store a new run.
type slowStore struct{ store.Store }

func (s slowStore) CreateWorkflowRun(ctx context.Context, r *core.WorkflowRun) error {
	time.Sleep(200 * time.Millisecond)
	return s.Store.CreateWorkflowRun(ctx, r)
}

// A run can be paused as soon as it is seen: the pause waits until the run is
// stored. It failed with "not found".
func TestPauseWhileARunStarts(t *testing.T) {
	t.Parallel()
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := workflow.NewDriver(h, workflow.Options{Store: slowStore{store.NewMemory()}, Owner: "a", RenewEvery: -1, PollEvery: time.Hour})
	h.d = d
	defer d.Close()
	started := make(chan error, 1)
	go func() {
		_, err := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
		started <- err
	}()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		run, err := d.Active("ses_1")
		if err == nil {
			if run, err = d.Pause(context.Background(), run.ID, ""); err != nil || run.State != core.WorkflowPaused {
				t.Errorf("paused: %+v %v", run, err)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("no run")
		}
	}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
}

// A run that is taken over can be resumed at once. For the race detector: the
// driver read the run's state while the other wrote it.
func TestResumeWhileARunIsAdopted(t *testing.T) {
	t.Parallel()
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := workflow.NewDriver(h, workflow.Options{Owner: "a", RenewEvery: -1, PollEvery: time.Hour})
	h.d = d
	defer d.Close()
	for i := range 300 {
		id := fmt.Sprintf("wfr_%d", i)
		resumed := make(chan struct{})
		go func() {
			defer close(resumed)
			for {
				if _, err := d.Resume(context.Background(), id); err == nil {
					return
				}
			}
		}()
		if err := d.Adopt(&core.WorkflowRun{ID: id, Workflow: "toy", SessionID: "ses_" + id, State: core.WorkflowPaused,
			Context: []byte(`{"phase":"one","iter":1,"attempt":1}`), Version: 1}); err != nil {
			t.Fatal(err)
		}
		<-resumed
	}
}
