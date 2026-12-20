package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow"
)

// toy is a two-phase workflow: each phase ends when its "next" tool runs.
type toy struct{}

func (toy) Name() string { return "toy" }
func (toy) Start(intent string, _ workflow.StartOptions) (workflow.Instance, error) {
	if intent == "" {
		return nil, errors.New("intent is required")
	}
	return &toyInst{phase: "one", iter: 1, attempt: 1}, nil
}
func (toy) Restore(raw json.RawMessage) (workflow.Instance, error) {
	var t toyInst
	return &t, json.Unmarshal(raw, &t)
}

type toyInst struct {
	mu       sync.Mutex
	phase    string
	iter     int
	attempt  int
	recorded bool
}

func (t *toyInst) Phase() string  { t.mu.Lock(); defer t.mu.Unlock(); return t.phase }
func (t *toyInst) Iteration() int { t.mu.Lock(); defer t.mu.Unlock(); return t.iter }
func (t *toyInst) Attempt() int   { t.mu.Lock(); defer t.mu.Unlock(); return t.attempt }
func (t *toyInst) Resumed()       {}
func (t *toyInst) Snapshot() (json.RawMessage, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return json.Marshal(map[string]any{"phase": t.phase})
}
func (t *toyInst) Spec() (workflow.PhaseSpec, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return workflow.PhaseSpec{Phase: t.phase, Input: "do " + t.phase, ModeCeiling: core.PermPlan, MaxTurns: 3, Tools: []runtime.TurnTool{{
		Schema:   model.ToolSchema{Name: "next"},
		EndsTurn: true,
		Call: func(context.Context, json.RawMessage) (map[string]any, bool) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.recorded = true
			return map[string]any{"message": "moved"}, false
		},
	}}}, nil
}
func (t *toyInst) After(o workflow.PhaseOutcome) (workflow.Verdict, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.recorded {
		if o.Cancelled() {
			return workflow.Verdict{Pause: "cancelled"}, nil
		}
		t.attempt++
		return workflow.Verdict{}, nil
	}
	t.recorded = false
	if t.phase == "two" {
		return workflow.Verdict{Done: true}, nil
	}
	t.phase, t.iter, t.attempt = "two", t.iter+1, 1
	return workflow.Verdict{}, nil
}

func init() { workflow.Register(toy{}) }

// host runs each submitted task with behave, which returns the final state.
type host struct {
	mu       sync.Mutex
	d        *workflow.Driver
	specs    []workflow.PhaseSpec
	metas    []map[string]string
	behave   func(n int, spec workflow.PhaseSpec, taskID string) core.TaskState
	silent   bool // do not call TaskEnded: the poll must find it
	outcomes map[string]core.TaskState
	cancels  map[string]chan struct{}
}

func newHost(behave func(int, workflow.PhaseSpec, string) core.TaskState) *host {
	return &host{behave: behave, outcomes: map[string]core.TaskState{}, cancels: map[string]chan struct{}{}}
}

func (h *host) SubmitTask(_ context.Context, _, taskID string, spec workflow.PhaseSpec, meta map[string]string) error {
	h.mu.Lock()
	h.specs = append(h.specs, spec)
	h.metas = append(h.metas, meta)
	n := len(h.specs)
	h.cancels[taskID] = make(chan struct{})
	h.mu.Unlock()
	go func() {
		st := h.behave(n, spec, taskID)
		if st == "" { // wait for a cancel
			h.mu.Lock()
			c := h.cancels[taskID]
			h.mu.Unlock()
			<-c
			st = core.TaskCancelled
		}
		h.mu.Lock()
		h.outcomes[taskID] = st
		silent := h.silent
		h.mu.Unlock()
		if !silent {
			h.d.TaskEnded(taskID, st, "")
		}
	}()
	return nil
}

func (h *host) CancelTask(_ context.Context, taskID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.cancels[taskID]; c != nil {
		select {
		case <-c:
		default:
			close(c)
		}
	}
}

func (h *host) TaskOutcome(_ context.Context, taskID string) (core.TaskState, string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.outcomes[taskID]
	return st, "", ok
}

func callNext(t *testing.T, spec workflow.PhaseSpec) {
	if _, isErr := spec.Tools[0].Call(context.Background(), nil); isErr {
		t.Error("next failed")
	}
}

func newDriver(h *host, poll time.Duration) *workflow.Driver {
	d := workflow.NewDriver(h, workflow.Options{PollEvery: poll})
	h.d = d
	return d
}

func waitState(t *testing.T, d *workflow.Driver, id string, want core.WorkflowRunState) *core.WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r, err := d.Get(id)
		if err == nil && r.State == want {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	r, _ := d.Get(id)
	t.Fatalf("run state %v, want %s", r, want)
	return nil
}

func TestDriverRunsPhasesToCompletion(t *testing.T) {
	var h *host
	h = newHost(func(n int, spec workflow.PhaseSpec, _ string) core.TaskState {
		callNext(t, spec)
		return core.TaskCompleted
	})
	d := newDriver(h, time.Hour)
	defer d.Close()
	run, err := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	done := waitState(t, d, run.ID, core.WorkflowCompleted)
	if len(done.PhaseTasks) != 2 || done.FinishedAt == nil || done.PhaseTaskID != "" {
		t.Fatalf("run %+v", done)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.metas[0][core.MetaWorkflowPhase] != "one" || h.metas[1][core.MetaWorkflowPhase] != "two" ||
		h.metas[0][core.MetaWorkflowRunID] != run.ID || h.metas[0][core.MetaWorkflowAttempt] != "1" {
		t.Fatalf("metadata %v", h.metas)
	}
	if h.specs[0].ModeCeiling != core.PermPlan || h.specs[0].MaxTurns != 3 {
		t.Fatalf("spec %+v", h.specs[0])
	}
	if _, err := d.Active("ses_1"); !errors.Is(err, workflow.ErrNotFound) {
		t.Fatal("a completed run still holds the session")
	}
}

func TestDriverPollFallback(t *testing.T) {
	h := newHost(func(_ int, spec workflow.PhaseSpec, _ string) core.TaskState {
		callNext(t, spec)
		return core.TaskCompleted
	})
	h.silent = true
	d := newDriver(h, 10*time.Millisecond)
	defer d.Close()
	run, _ := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	waitState(t, d, run.ID, core.WorkflowCompleted)
}

func TestDriverCancelledPhasePausesThenResumes(t *testing.T) {
	var calls atomic.Int32
	h := newHost(func(n int, spec workflow.PhaseSpec, _ string) core.TaskState {
		calls.Add(1)
		if n == 1 {
			return "" // runs until cancelled
		}
		callNext(t, spec)
		return core.TaskCompleted
	})
	d := newDriver(h, time.Hour)
	defer d.Close()
	run, _ := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	var task string
	for task == "" {
		r, _ := d.Get(run.ID)
		task = r.PhaseTaskID
		time.Sleep(time.Millisecond)
	}
	h.CancelTask(context.Background(), task) // Esc in the TUI
	p := waitState(t, d, run.ID, core.WorkflowPaused)
	if p.PauseReason != "cancelled" || p.Phase != "one" || p.Attempt != 1 {
		t.Fatalf("paused %+v", p)
	}
	if _, err := d.Resume(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, d, run.ID, core.WorkflowCompleted)
	if calls.Load() != 3 {
		t.Fatalf("tasks %d", calls.Load())
	}
}

func TestDriverPauseAndCancel(t *testing.T) {
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := newDriver(h, time.Hour)
	defer d.Close()
	run, _ := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	for r, _ := d.Get(run.ID); r.PhaseTaskID == ""; r, _ = d.Get(run.ID) {
		time.Sleep(time.Millisecond)
	}
	if p, err := d.Pause(context.Background(), run.ID, ""); err != nil || p.PauseReason != "person" {
		t.Fatalf("pause %v %v", p, err)
	}
	if _, err := d.Pause(context.Background(), run.ID, ""); !errors.Is(err, workflow.ErrBadState) {
		t.Fatalf("second pause %v", err)
	}
	// The cancelled phase task leaves the reason as the person's.
	time.Sleep(20 * time.Millisecond)
	if r, _ := d.Get(run.ID); r.State != core.WorkflowPaused || r.PauseReason != "person" {
		t.Fatalf("%+v", r)
	}
	if c, err := d.Cancel(context.Background(), run.ID); err != nil || c.State != core.WorkflowCancelled {
		t.Fatalf("cancel %v %v", c, err)
	}
	if _, err := d.Resume(context.Background(), run.ID); !errors.Is(err, workflow.ErrBadState) {
		t.Fatal("resumed a cancelled run")
	}
	if _, err := d.Start(context.Background(), "ses_1", "toy", "again", workflow.StartOptions{}); err != nil {
		t.Fatalf("a cancelled run still holds the session: %v", err)
	}
}

func TestDriverOneActiveRunPerSession(t *testing.T) {
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := newDriver(h, time.Hour)
	defer d.Close()
	var wins, conflicts atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := d.Start(context.Background(), "ses_x", "toy", "intent", workflow.StartOptions{})
			switch {
			case err == nil:
				wins.Add(1)
			case errors.Is(err, workflow.ErrRunActive):
				conflicts.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || conflicts.Load() != 15 {
		t.Fatalf("wins %d conflicts %d", wins.Load(), conflicts.Load())
	}
	if _, err := d.Start(context.Background(), "ses_x", "nope", "i", workflow.StartOptions{}); !errors.Is(err, workflow.ErrUnknownWorkflow) {
		t.Fatal(err)
	}
	if _, err := d.Start(context.Background(), "ses_y", "toy", "", workflow.StartOptions{}); err == nil {
		t.Fatal("empty intent accepted")
	}
}

// A person's prompt while the run is paused carries the phase's tools; a
// transition it records counts, and the run stays paused.
func TestDriverPersonPromptCarriesPhaseTools(t *testing.T) {
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := newDriver(h, time.Hour)
	defer d.Close()
	run, _ := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	for r, _ := d.Get(run.ID); r.PhaseTaskID == ""; r, _ = d.Get(run.ID) {
		time.Sleep(time.Millisecond)
	}
	// While a phase task runs, a person's prompt gets no tools.
	if tools := d.TurnTools(&core.Task{ID: "tsk_p0", SessionID: "ses_1"}); tools != nil {
		t.Fatal("tools offered beside a running phase")
	}
	_, _ = d.Pause(context.Background(), run.ID, "")
	for r, _ := d.Get(run.ID); r.PhaseTaskID != ""; r, _ = d.Get(run.ID) {
		time.Sleep(time.Millisecond)
	}
	person := &core.Task{ID: "tsk_person", SessionID: "ses_1"}
	tools := d.TurnTools(person)
	if len(tools) != 1 || tools[0].Schema.Name != "next" {
		t.Fatalf("person tools %v", tools)
	}
	if again := d.TurnTools(person); len(again) != 1 {
		t.Fatal("the same task asked twice gets its tools again")
	}
	if other := d.TurnTools(&core.Task{ID: "tsk_other", SessionID: "ses_1"}); other != nil {
		t.Fatal("a second concurrent person task got tools")
	}
	if none := d.TurnTools(&core.Task{ID: "tsk_elsewhere", SessionID: "ses_2"}); none != nil {
		t.Fatal("another session got tools")
	}
	_, _ = tools[0].Call(context.Background(), nil)
	d.TaskEnded(person.ID, core.TaskCompleted, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _ := d.Get(run.ID)
		if r.Phase == "two" {
			if r.State != core.WorkflowPaused {
				t.Fatalf("state %s", r.State)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("person transition not applied: %+v", r)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRegistry(t *testing.T) {
	if _, ok := workflow.Lookup("toy"); !ok {
		t.Fatal("toy not registered")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate registration did not panic")
		}
	}()
	workflow.Register(toy{})
}
