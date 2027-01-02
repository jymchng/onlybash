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
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
)

// toy is a two-phase workflow: each phase ends when its "next" tool runs.
type toy struct{}

func (toy) Name() string { return "toy" }
func (toy) Start(intent string, _ workflow.StartOptions) (workflow.Instance, error) {
	if intent == "" {
		return nil, errors.New("intent is required")
	}
	return &toyInst{Ph: "one", Iter: 1, Att: 1}, nil
}
func (toy) Restore(raw json.RawMessage) (workflow.Instance, error) {
	var t toyInst
	return &t, json.Unmarshal(raw, &t)
}

type toyInst struct {
	Ph       string `json:"phase"`
	Iter     int    `json:"iter"`
	Att      int    `json:"attempt"`
	recorded bool
	lk       sync.Locker
	save     func() error
	asks     int
}

func (t *toyInst) Bind(l sync.Locker, save func() error) { t.lk, t.save = l, save }
func (t *toyInst) Phase() string                         { return t.Ph }
func (t *toyInst) Iteration() int                        { return t.Iter }
func (t *toyInst) Attempt() int                          { return t.Att }
func (t *toyInst) Resumed()                              {}
func (t *toyInst) Snapshot() (json.RawMessage, error)    { return json.Marshal(t) }
func (t *toyInst) Decide(answer string) (workflow.Verdict, error) {
	if answer == "again" {
		t.Att = 1
		return workflow.Verdict{}, nil
	}
	return workflow.Verdict{Fail: "gave_up"}, nil
}
func (t *toyInst) Spec() (workflow.PhaseSpec, error) {
	return workflow.PhaseSpec{Phase: t.Ph, Input: "do " + t.Ph, ModeCeiling: core.PermPlan, Tools: []runtime.TurnTool{{
		Schema:   model.ToolSchema{Name: "next"},
		EndsTurn: true,
		Call: func(context.Context, json.RawMessage) (map[string]any, bool) {
			t.lk.Lock()
			defer t.lk.Unlock()
			t.recorded = true
			if err := t.save(); err != nil {
				t.recorded = false
				return map[string]any{"error": err.Error()}, true
			}
			return map[string]any{"message": "moved"}, false
		},
	}}}, nil
}
func (t *toyInst) After(o workflow.PhaseOutcome) (workflow.Verdict, error) {
	if !t.recorded {
		if o.Cancelled() {
			return workflow.Verdict{Pause: "cancelled"}, nil
		}
		t.Att++
		if t.Att > 2 {
			return workflow.Verdict{Ask: &core.Question{Question: "give up?"}}, nil
		}
		return workflow.Verdict{}, nil
	}
	t.recorded = false
	if t.Ph == "two" {
		return workflow.Verdict{Done: true}, nil
	}
	t.Ph, t.Iter, t.Att = "two", t.Iter+1, 1
	return workflow.Verdict{}, nil
}

func init() { workflow.Register(toy{}) }

// host runs each submitted task with behave, which returns the final state.
type host struct {
	answer   string
	asked    atomic.Int32
	mu       sync.Mutex
	d        *workflow.Driver
	specs    []workflow.PhaseSpec
	metas    []map[string]string
	behave   func(n int, spec workflow.PhaseSpec, taskID string) core.TaskState
	silent   bool // do not call TaskEnded: the poll must find it
	outcomes map[string]core.TaskState
	cancels  map[string]chan struct{}
	submits  func() // called before a task is there
}

func newHost(behave func(int, workflow.PhaseSpec, string) core.TaskState) *host {
	return &host{behave: behave, outcomes: map[string]core.TaskState{}, cancels: map[string]chan struct{}{}}
}

func (h *host) SubmitTask(_ context.Context, _, taskID string, spec workflow.PhaseSpec, meta map[string]string) error {
	if h.submits != nil {
		h.submits()
	}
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

func (h *host) TaskExists(_ context.Context, taskID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.cancels[taskID]
	return ok
}

func (h *host) ToolsRan(context.Context, string) int { return 0 }

func (h *host) Ask(ctx context.Context, _, _ string, q core.Question) (string, error) {
	h.asked.Add(1)
	return h.answer, nil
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
	if h.specs[0].ModeCeiling != core.PermPlan {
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

// A cancel between the choice of a phase's task and its submit finds no task to
// stop: the driver stops it once it is there.
func TestDriverCancelWhileAPhaseIsSubmitted(t *testing.T) {
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d := newDriver(h, time.Hour)
	defer d.Close()
	submitting, goOn := make(chan struct{}), make(chan struct{})
	h.submits = func() { close(submitting); <-goOn }
	run, err := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-submitting
	c, err := d.Cancel(context.Background(), run.ID)
	close(goOn)
	if err != nil || c.PhaseTaskID == "" {
		t.Fatalf("cancel %+v %v", c, err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if st, _, done := h.TaskOutcome(context.Background(), c.PhaseTaskID); done && st == core.TaskCancelled {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the phase of a cancelled run goes on")
		}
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
	// Pausing never kills work: the phase task keeps running.
	time.Sleep(20 * time.Millisecond)
	if r, _ := d.Get(run.ID); r.State != core.WorkflowPaused || r.PauseReason != "person" || r.PhaseTaskID == "" {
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
	d.CancelPhase(context.Background(), run.ID)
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

// Attempts without a transition end in the give-up question; its answer
// goes to Decide.
func TestDriverGiveUpQuestion(t *testing.T) {
	h := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return core.TaskCompleted })
	d := newDriver(h, time.Hour)
	defer d.Close()
	run, _ := d.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	failed := waitState(t, d, run.ID, core.WorkflowFailed)
	if failed.PauseReason != "gave_up" || h.asked.Load() != 1 {
		t.Fatalf("%+v asked %d", failed, h.asked.Load())
	}
}

// A store-backed driver saves every change with a CAS; a second driver on
// the same store does not take a run whose lease is live, takes it once
// the lease lapses, and the first then gets ErrOwnerConflict.
func TestDriverOwnershipAndRecover(t *testing.T) {
	st := store.NewMemory()
	h1 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d1 := workflow.NewDriver(h1, workflow.Options{Store: st, Owner: "a", LeaseTTL: 200 * time.Millisecond, RenewEvery: -1, PollEvery: time.Hour})
	h1.d = d1
	defer d1.Close()
	run, err := d1.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for r, _ := st.GetWorkflowRun(context.Background(), run.ID); r.PhaseTaskID == ""; r, _ = st.GetWorkflowRun(context.Background(), run.ID) {
		time.Sleep(time.Millisecond)
	}
	stored, _ := st.GetWorkflowRun(context.Background(), run.ID)
	if stored.Owner != "a" || stored.PhaseTaskIter != 1 {
		t.Fatalf("stored %+v", stored)
	}
	h2 := newHost(func(_ int, spec workflow.PhaseSpec, _ string) core.TaskState {
		callNext(t, spec)
		return core.TaskCompleted
	})
	d2 := workflow.NewDriver(h2, workflow.Options{Store: st, Owner: "b", LeaseTTL: time.Minute, RenewEvery: -1, PollEvery: 10 * time.Millisecond})
	h2.d = d2
	defer d2.Close()
	if n, _ := d2.Recover(context.Background()); n != 0 {
		t.Fatal("took a run with a live lease")
	}
	time.Sleep(250 * time.Millisecond)
	if n, _ := d2.Recover(context.Background()); n != 1 {
		t.Fatal("did not take the lapsed run")
	}
	// The loser's writes now conflict.
	if _, perr := d1.Pause(context.Background(), run.ID, ""); !errors.Is(perr, workflow.ErrOwnerConflict) {
		t.Fatalf("loser pause: %v", perr)
	}
	if _, gerr := d1.Pause(context.Background(), run.ID, ""); !errors.Is(gerr, workflow.ErrNotFound) {
		t.Fatalf("the loser still holds the run: %v", gerr)
	}
	// d2 settles the dead phase task (unknown to its host: never submitted
	// there) and drives the run to completion.
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _ := st.GetWorkflowRun(context.Background(), run.ID)
		if r.State == core.WorkflowCompleted {
			if r.Owner != "b" {
				t.Fatalf("owner %s", r.Owner)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %+v", r)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A clean shutdown pauses running runs (daemon_stopped); the next driver
// resumes them.
func TestDriverShutdownAndResume(t *testing.T) {
	st := store.NewMemory()
	h1 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d1 := workflow.NewDriver(h1, workflow.Options{Store: st, Owner: "a", RenewEvery: -1, PollEvery: time.Hour})
	h1.d = d1
	run, _ := d1.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	for r, _ := d1.Get(run.ID); r.PhaseTaskID == ""; r, _ = d1.Get(run.ID) {
		time.Sleep(time.Millisecond)
	}
	d1.Shutdown()
	r, _ := st.GetWorkflowRun(context.Background(), run.ID)
	if r.State != core.WorkflowPaused || r.PauseReason != "daemon_stopped" || r.Owner != "" {
		t.Fatalf("after shutdown %+v", r)
	}
	h2 := newHost(func(_ int, spec workflow.PhaseSpec, _ string) core.TaskState {
		callNext(t, spec)
		return core.TaskCompleted
	})
	d2 := workflow.NewDriver(h2, workflow.Options{Store: st, Owner: "b", RenewEvery: -1, PollEvery: 10 * time.Millisecond})
	h2.d = d2
	defer d2.Close()
	if n, err := d2.Recover(context.Background()); n != 1 || err != nil {
		t.Fatalf("recover %d %v", n, err)
	}
	done := waitState(t, d2, run.ID, core.WorkflowCompleted)
	if done.Attempt != 1 {
		t.Fatalf("a clean stop counted an attempt: %+v", done)
	}
}

// A paused (or failed) run is released by a clean stop, so the next daemon
// adopts it at once and Resume works there (found in the live run: the
// old lease was still live and Resume answered not found).
func TestDriverShutdownReleasesPausedRuns(t *testing.T) {
	st := store.NewMemory()
	h1 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d1 := workflow.NewDriver(h1, workflow.Options{Store: st, Owner: "a", RenewEvery: -1, PollEvery: time.Hour})
	h1.d = d1
	run, _ := d1.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	if _, err := d1.Pause(context.Background(), run.ID, ""); err != nil {
		t.Fatal(err)
	}
	d1.Shutdown()
	r, _ := st.GetWorkflowRun(context.Background(), run.ID)
	if r.State != core.WorkflowPaused || r.PauseReason != "person" || r.Owner != "" {
		t.Fatalf("after shutdown %+v", r)
	}
	h2 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d2 := workflow.NewDriver(h2, workflow.Options{Store: st, Owner: "b", RenewEvery: -1, PollEvery: time.Hour})
	h2.d = d2
	defer d2.Close()
	if n, _ := d2.Recover(context.Background()); n != 1 {
		t.Fatalf("recovered %d", n)
	}
	if got, _ := d2.Get(run.ID); got.State != core.WorkflowPaused {
		t.Fatalf("a person's pause was undone: %+v", got)
	}
	if _, err := d2.Resume(context.Background(), run.ID); err != nil {
		t.Fatalf("resume on the next daemon: %v", err)
	}
}

// A daemon that is already up takes over a crashed daemon's run once its
// lease lapses, without a restart of its own.
func TestDriverPeriodicTakeover(t *testing.T) {
	st := store.NewMemory()
	clock := time.Now()
	var mu sync.Mutex
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	h1 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d1 := workflow.NewDriver(h1, workflow.Options{Store: st, Owner: "a", RenewEvery: -1, PollEvery: time.Hour, Clock: now})
	h1.d = d1
	run, _ := d1.Start(context.Background(), "ses_1", "toy", "intent", workflow.StartOptions{})
	_, _ = d1.Pause(context.Background(), run.ID, "")
	d1.Close() // a crash: the claim stays
	h2 := newHost(func(int, workflow.PhaseSpec, string) core.TaskState { return "" })
	d2 := workflow.NewDriver(h2, workflow.Options{Store: st, Owner: "b", RenewEvery: 5 * time.Millisecond, PollEvery: time.Hour, Clock: now})
	h2.d = d2
	defer d2.Close()
	time.Sleep(30 * time.Millisecond)
	if _, err := d2.Resume(context.Background(), run.ID); err == nil {
		t.Fatal("took over a live claim")
	}
	mu.Lock()
	clock = clock.Add(time.Minute)
	mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := d2.Resume(context.Background(), run.ID); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never took the lapsed run over")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
