package workflow

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Host is what the driver needs from the server: running tasks on a
// session through the same path as POST /v1/sessions/{id}/tasks.
type Host interface {
	// SubmitTask creates task taskID on the session for spec, labelled with
	// meta, and starts it. A task that already exists is not created again.
	SubmitTask(ctx context.Context, sessionID, taskID string, spec PhaseSpec, meta map[string]string) error
	// CancelTask cancels a running task.
	CancelTask(ctx context.Context, taskID string)
	// TaskOutcome reports a task's terminal state; ok is false while it is
	// not terminal or does not exist.
	TaskOutcome(ctx context.Context, taskID string) (state core.TaskState, errMsg string, ok bool)
	// TaskExists reports whether the task was created.
	TaskExists(ctx context.Context, taskID string) bool
	// ToolsRan counts the task's finished tool calls from its events,
	// excluding read-only workflow tools.
	ToolsRan(ctx context.Context, taskID string) int
	// Ask asks the session's person a question and blocks until an answer
	// or ctx ends ("" when unanswered).
	Ask(ctx context.Context, sessionID, taskID string, q core.Question) (string, error)
}

// Options configure a Driver.
type Options struct {
	// Clock defaults to core.Now.
	Clock func() time.Time
	// PollEvery is how often a waiting run checks its task in the store
	// (default 2s); TaskEnded normally wakes it at once.
	PollEvery time.Duration
	// OnChange is told about every change to a run (event workflow.*),
	// with the run lock held: it must not call back into the driver.
	OnChange func(run *core.WorkflowRun, event string)
	// OnEvent is told about an instance's own events (Emitter), under the
	// same rule.
	OnEvent func(run *core.WorkflowRun, event string, data map[string]any)
	// Store persists runs (nil: they live in memory only).
	Store store.WorkflowStore
	// Stops notes what a person stopped until the store has it; nil: nothing
	// does.
	Stops StopNotes
	// Owner names this daemon instance in the runs it claims.
	Owner string
	// LeaseTTL is how long a claim lasts unrenewed (default 30s);
	// RenewEvery how often it is renewed (default LeaseTTL/3, negative:
	// never, for tests).
	LeaseTTL   time.Duration
	RenewEvery time.Duration
	// AskTimeout bounds the give-up question (default 15m): unanswered, the
	// run stops (failed, resumable).
	AskTimeout time.Duration
}

// ErrOwnerConflict: another daemon claimed the run; this one stops
// driving it and writes nothing more.
var ErrOwnerConflict = errors.New("goal_owner_conflict: another daemon owns this workflow run")

// Driver runs workflow runs, one goroutine each.
type Driver struct {
	host Host
	opts Options

	mu        sync.Mutex
	runs      map[string]*active
	bySession map[string]string   // session id → its non-terminal run
	bindings  map[string]*binding // task id → the run and tools it carries

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type active struct {
	mu   sync.Mutex
	run  *core.WorkflowRun
	inst Instance
	wake chan struct{}
	// personTask is a person's prompt running with the phase's tools.
	personTask string
	// ask is a pending question for the person; askCancel ends its wait.
	ask       *core.Question
	askCancel context.CancelFunc
	// reattach: an adopted run whose PhaseTaskID must be settled first;
	// stopped: it was paused by a daemon shutdown (no attempt counted).
	reattach bool
	stopped  bool
	lost     bool
	unstored bool // stopped, and the store does not know it (stopping.go)
}

type binding struct {
	run    *active
	tools  []runtime.TurnTool
	person bool
	ended  chan PhaseOutcome
}

// NewDriver returns a driver; Shutdown (or Close) stops it.
func NewDriver(host Host, opts Options) *Driver {
	if opts.Clock == nil {
		opts.Clock = core.Now
	}
	if opts.PollEvery <= 0 {
		opts.PollEvery = 2 * time.Second
	}
	if opts.LeaseTTL <= 0 {
		opts.LeaseTTL = 30 * time.Second
	}
	if opts.RenewEvery == 0 {
		opts.RenewEvery = opts.LeaseTTL / 3
	}
	if opts.AskTimeout <= 0 {
		opts.AskTimeout = 15 * time.Minute
	}
	if opts.Owner == "" {
		opts.Owner = core.NewID("drv_")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &Driver{
		host: host, opts: opts, ctx: ctx, cancel: cancel,
		runs: map[string]*active{}, bySession: map[string]string{}, bindings: map[string]*binding{},
	}
	if opts.Store != nil && opts.RenewEvery > 0 {
		d.wg.Add(1)
		go d.renew()
	}
	return d
}

// Close stops every goroutine without changing the runs (a crash, for
// tests); Shutdown is the clean stop.
func (d *Driver) Close() {
	d.cancel()
	d.wg.Wait()
}

// Shutdown pauses this daemon's running runs with reason daemon_stopped
// (the next start resumes them, 022 §3), then stops. Call it before the
// executor cancels its tasks.
func (d *Driver) Shutdown() {
	d.storeStops()
	for _, a := range d.all() {
		a.mu.Lock()
		switch {
		case a.lost || a.run.State.Terminal():
		case a.run.State == core.WorkflowRunning:
			a.run.State, a.run.PauseReason = core.WorkflowPaused, "daemon_stopped"
			a.run.Owner, a.run.LeaseExpiry = "", time.Time{}
			if err := d.saveLocked(a, false); err == nil {
				d.notifyLocked(a, "workflow.paused")
			}
		default:
			// Paused or failed: release the claim, so the next daemon takes
			// the run over at once for Resume (found in the live run).
			a.run.Owner, a.run.LeaseExpiry = "", time.Time{}
			_ = d.saveLocked(a, false)
		}
		a.mu.Unlock()
	}
	d.Close()
}

// Start begins a run of workflow name on the session. At most one active
// run exists per session: a second Start answers ErrRunActive.
func (d *Driver) Start(ctx context.Context, sessionID, name, intent string, opts StartOptions) (*core.WorkflowRun, error) {
	w, ok := Lookup(name)
	if !ok {
		return nil, ErrUnknownWorkflow
	}
	inst, err := w.Start(intent, opts)
	if err != nil {
		return nil, err
	}
	snap, err := inst.Snapshot()
	if err != nil {
		return nil, err
	}
	now := d.opts.Clock()
	run := &core.WorkflowRun{
		ID: core.NewID(core.PrefixWorkflowRun), Workflow: name, SessionID: sessionID,
		State: core.WorkflowRunning, Intent: intent, Phase: inst.Phase(), PhaseIter: inst.Iteration(),
		Attempt: inst.Attempt(), Context: snap, Version: 1, CreatedAt: now, UpdatedAt: now,
		Owner: d.opts.Owner, LeaseExpiry: now.Add(d.opts.LeaseTTL), Settings: opts.Settings,
	}
	a := d.newActive(run, inst)
	// Who finds the run from here on waits until it is stored.
	a.mu.Lock()
	defer a.mu.Unlock()
	d.mu.Lock()
	if _, busy := d.bySession[sessionID]; busy {
		d.mu.Unlock()
		return nil, ErrRunActive
	}
	d.bySession[sessionID] = run.ID
	d.runs[run.ID] = a
	d.mu.Unlock()
	if d.opts.Store != nil {
		if err := d.opts.Store.CreateWorkflowRun(ctx, run.Clone()); err != nil {
			a.lost = true
			d.mu.Lock()
			delete(d.runs, run.ID)
			delete(d.bySession, sessionID)
			d.mu.Unlock()
			if errors.Is(err, store.ErrConflict) {
				return nil, ErrRunActive
			}
			return nil, err
		}
	}
	started := a.run.Clone()
	d.notifyLocked(a, "workflow.started")
	d.wg.Add(1)
	go d.loop(a)
	return started, nil
}

func (d *Driver) newActive(run *core.WorkflowRun, inst Instance) *active {
	a := &active{run: run, inst: inst, wake: make(chan struct{}, 1)}
	inst.Bind(&a.mu, func() error { return d.saveLocked(a, true) })
	if e, ok := inst.(Emitter); ok && d.opts.OnEvent != nil {
		e.BindEvents(func(event string, data map[string]any) { d.opts.OnEvent(a.run.Clone(), event, data) })
	}
	return a
}

// Recover claims the store's runs no live daemon owns: running runs whose
// lease expired (a crash: their phase task counts as an attempt) and runs a
// clean shutdown paused (resumed without counting one). Paused and failed
// runs are adopted as they are, for Resume. It returns how many runs it
// took over.
func (d *Driver) Recover(ctx context.Context) (int, error) {
	if d.opts.Store == nil {
		return 0, nil
	}
	runs, err := d.opts.Store.ListWorkflowRuns(ctx, store.WorkflowRunFilter{
		States: []core.WorkflowRunState{core.WorkflowRunning, core.WorkflowPaused, core.WorkflowFailed}})
	if err != nil {
		return 0, err
	}
	now := d.opts.Clock()
	n := 0
	for _, r := range runs {
		d.mu.Lock()
		_, mine := d.runs[r.ID]
		d.mu.Unlock()
		if mine {
			continue
		}
		if r.Owner != "" && r.Owner != d.opts.Owner && now.Before(r.LeaseExpiry) {
			continue // live elsewhere
		}
		claim := r.Clone()
		stopped := r.State == core.WorkflowPaused && r.PauseReason == "daemon_stopped"
		if stopped {
			claim.State, claim.PauseReason = core.WorkflowRunning, ""
		}
		noted, err := d.followNote(claim, now)
		if err != nil {
			return n, err // it might go on although the person stopped it
		}
		claim.Owner, claim.LeaseExpiry = d.opts.Owner, now.Add(d.opts.LeaseTTL)
		claim.Version = r.Version + 1
		if err := d.opts.Store.UpdateWorkflowRun(ctx, claim, r.Version); err != nil {
			continue // another daemon won the claim
		}
		if noted {
			if m, ok := d.opts.Store.(interface{ Save() error }); !ok || m.Save() == nil {
				d.opts.Stops.Drop(claim.ID)
			}
			stopped = stopped && claim.State == core.WorkflowRunning
			if claim.State.Terminal() {
				slog.Info("workflow: stopped before the restart", "run", claim.ID)
				continue
			}
		}
		if err := d.adopt(claim, stopped); err != nil {
			slog.Warn("workflow: adopt run", "run", r.ID, "err", err)
			continue
		}
		n++
	}
	return n, nil
}

// Adopt takes over a run without a store claim (tests and in-memory use).
func (d *Driver) Adopt(run *core.WorkflowRun) error { return d.adopt(run.Clone(), false) }

func (d *Driver) adopt(run *core.WorkflowRun, stopped bool) error {
	w, ok := Lookup(run.Workflow)
	if !ok {
		return ErrUnknownWorkflow
	}
	inst, err := w.Restore(run.Context)
	if err != nil {
		// A run that fails to decode is failed, never repaired (022 §5).
		if d.opts.Store != nil && run.State != core.WorkflowFailed {
			bad := run.Clone()
			bad.State, bad.PauseReason, bad.Version = core.WorkflowFailed, "error: "+err.Error(), run.Version+1
			_ = d.opts.Store.UpdateWorkflowRun(d.ctx, bad, run.Version)
		}
		return err
	}
	a := d.newActive(run, inst)
	a.reattach = run.PhaseTaskID != ""
	if p, ok := inst.(interface{ Pending() *core.Question }); ok && !a.reattach && run.State == core.WorkflowRunning {
		a.ask = p.Pending() // asked again, instead of another attempt
	}
	a.stopped = stopped
	live := !run.State.Terminal() // read before others can find the run
	d.mu.Lock()
	if live {
		if _, busy := d.bySession[run.SessionID]; busy {
			d.mu.Unlock()
			return ErrRunActive
		}
		d.bySession[run.SessionID] = run.ID
	}
	d.runs[run.ID] = a
	d.mu.Unlock()
	if live {
		d.wg.Add(1)
		go d.loop(a)
	}
	return nil
}

// Get returns a copy of a run: one this driver holds, else the store's.
func (d *Driver) Get(id string) (*core.WorkflowRun, error) {
	d.mu.Lock()
	a := d.runs[id]
	d.mu.Unlock()
	if a == nil {
		if d.opts.Store != nil {
			if r, err := d.opts.Store.GetWorkflowRun(d.ctx, id); err == nil {
				return r, nil
			}
		}
		return nil, ErrNotFound
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.run.Clone(), nil
}

// Active returns the session's non-terminal run, or ErrNotFound.
func (d *Driver) Active(sessionID string) (*core.WorkflowRun, error) {
	d.mu.Lock()
	id := d.bySession[sessionID]
	d.mu.Unlock()
	if id == "" {
		return nil, ErrNotFound
	}
	return d.Get(id)
}

// List returns the session's runs (all sessions when sessionID is empty),
// oldest first: this driver's, plus the store's others.
func (d *Driver) List(sessionID string) []*core.WorkflowRun {
	seen := map[string]bool{}
	var out []*core.WorkflowRun
	for _, a := range d.all() {
		a.mu.Lock()
		if sessionID == "" || a.run.SessionID == sessionID {
			out = append(out, a.run.Clone())
			seen[a.run.ID] = true
		}
		a.mu.Unlock()
	}
	if d.opts.Store != nil {
		if rs, err := d.opts.Store.ListWorkflowRuns(d.ctx, store.WorkflowRunFilter{SessionID: sessionID}); err == nil {
			for _, r := range rs {
				if !seen[r.ID] {
					out = append(out, r)
				}
			}
		}
	}
	sortRuns(out)
	return out
}

// WithRun runs fn with the run's instance under its lock (person-side
// reads and mutations, 020 §3); a save fn triggers persists the run.
func (d *Driver) WithRun(id string, fn func(Instance) error) error {
	a, err := d.lookup(id)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lost {
		return ErrOwnerConflict
	}
	return fn(a.inst)
}

// CancelPhase cancels the run's running phase task, if any (a person's
// control of the active goal, 021 §5). It reports whether one ran.
func (d *Driver) CancelPhase(ctx context.Context, id string) bool {
	a, err := d.lookup(id)
	if err != nil {
		return false
	}
	a.mu.Lock()
	task := a.run.PhaseTaskID
	a.mu.Unlock()
	if task != "" {
		d.host.CancelTask(ctx, task)
	}
	return task != ""
}

// Pause pauses a running run. A running phase task is not killed: it
// finishes, its outcome is recorded, and no next phase starts (023 §5). Only
// a goal's check that is running is stopped, its result discarded (064).
func (d *Driver) Pause(ctx context.Context, id, reason string) (*core.WorkflowRun, error) {
	if reason == "" {
		reason = "person"
	}
	a, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run.State != core.WorkflowRunning && a.run.ResumeAt == nil {
		return nil, badState(a.run, "pause")
	}
	a.run.State, a.run.PauseReason = core.WorkflowPaused, reason
	a.run.PauseDetail, a.run.ResumeAt, a.run.Waits = "", nil, 0
	if a.askCancel != nil {
		a.askCancel()
	}
	err = d.storeStopLocked(a)
	if errors.Is(err, ErrOwnerConflict) {
		return nil, err
	}
	if i, ok := a.inst.(Interrupter); ok {
		i.Interrupt()
	}
	d.notifyLocked(a, "workflow.paused")
	return stopped(a.run.Clone(), err), nil
}

// Resume restarts a paused or failed run at its current phase.
func (d *Driver) Resume(ctx context.Context, id string) (*core.WorkflowRun, error) {
	a, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run.State != core.WorkflowPaused && a.run.State != core.WorkflowFailed {
		return nil, badState(a.run, "resume")
	}
	next, terr := a.run.State.TransitionTo(core.WorkflowRunning)
	if terr != nil {
		return nil, terr
	}
	prev, reason, detail, at, waits := a.run.State, a.run.PauseReason, a.run.PauseDetail, a.run.ResumeAt, a.run.Waits
	a.run.State, a.run.PauseReason, a.run.PauseDetail, a.run.ResumeAt, a.run.Waits = next, "", "", nil, 0
	a.inst.Resumed()
	if err := d.saveLocked(a, false); err != nil {
		a.run.State, a.run.PauseReason, a.run.PauseDetail, a.run.ResumeAt, a.run.Waits = prev, reason, detail, at, waits
		return nil, err
	}
	a.unstored = false
	if d.opts.Stops != nil {
		d.opts.Stops.Drop(a.run.ID)
	}
	d.notifyLocked(a, "workflow.resumed")
	poke(a)
	return a.run.Clone(), nil
}

// Cancel ends a run for good; its running phase task is cancelled.
func (d *Driver) Cancel(ctx context.Context, id string) (*core.WorkflowRun, error) {
	a, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	next, terr := a.run.State.TransitionTo(core.WorkflowCancelled)
	if terr != nil {
		defer a.mu.Unlock()
		return nil, badState(a.run, "cancel")
	}
	a.run.State, a.run.ResumeAt = next, nil
	err = d.storeStopLocked(a)
	if errors.Is(err, ErrOwnerConflict) {
		a.mu.Unlock()
		return nil, err
	}
	d.finishLocked(a)
	if a.askCancel != nil {
		a.askCancel()
	}
	if i, ok := a.inst.(Interrupter); ok {
		i.Interrupt()
	}
	task := a.run.PhaseTaskID
	d.notifyLocked(a, "workflow.cancelled")
	snap := a.run.Clone()
	a.mu.Unlock()
	if task != "" {
		d.host.CancelTask(ctx, task)
	}
	poke(a)
	return stopped(snap, err), nil
}

// TurnTools returns the turn tools for task t: a phase task's own, or,
// for a person's prompt on a session whose run has no phase task running
// (between phases or paused), the current phase's tools; the driver then
// waits for that task before the next phase (018 §3). Nil otherwise.
func (d *Driver) TurnTools(t *core.Task) []runtime.TurnTool {
	if t == nil {
		return nil
	}
	d.mu.Lock()
	if b := d.bindings[t.ID]; b != nil {
		d.mu.Unlock()
		return b.tools
	}
	if t.Metadata[core.MetaWorkflowRunID] != "" || t.ParentTaskID != "" {
		d.mu.Unlock()
		return nil
	}
	a := d.runs[d.bySession[t.SessionID]]
	d.mu.Unlock()
	if a == nil {
		return nil
	}
	a.mu.Lock()
	if a.lost || a.run.State.Terminal() || a.run.PhaseTaskID != "" || a.personTask != "" || a.ask != nil {
		a.mu.Unlock()
		return nil
	}
	spec, err := a.inst.Spec()
	if err != nil {
		a.mu.Unlock()
		return nil
	}
	a.personTask = t.ID
	b := &binding{run: a, tools: spec.Tools, person: true, ended: make(chan PhaseOutcome, 1)}
	d.mu.Lock()
	d.bindings[t.ID] = b
	d.mu.Unlock()
	a.mu.Unlock()
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		out, ok := d.wait(t.ID, b)
		d.unbind(t.ID)
		a.mu.Lock()
		a.personTask = ""
		a.mu.Unlock()
		if ok {
			out.Person = true
			d.apply(a, out)
		}
		poke(a)
	}()
	return spec.Tools
}

// TaskEnded tells the driver a task reached a terminal state.
func (d *Driver) TaskEnded(taskID string, state core.TaskState, errMsg string) {
	d.mu.Lock()
	b := d.bindings[taskID]
	d.mu.Unlock()
	if b == nil {
		return
	}
	select {
	case b.ended <- PhaseOutcome{TaskID: taskID, State: state, Error: errMsg}:
	default:
	}
}

func (d *Driver) loop(a *active) {
	defer d.wg.Done()
	for {
		if d.ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.lost || a.run.State.Terminal() {
			a.mu.Unlock()
			return
		}
		if a.reattach {
			a.reattach = false
			a.mu.Unlock()
			d.settle(a)
			continue
		}
		if q := a.ask; q != nil && a.run.State == core.WorkflowRunning {
			ctx, cancel := context.WithTimeout(d.ctx, d.opts.AskTimeout)
			a.askCancel = cancel
			session, task := a.run.SessionID, lastTask(a.run)
			a.mu.Unlock()
			answer, _ := d.host.Ask(ctx, session, task, *q)
			cancel()
			if d.ctx.Err() != nil {
				return
			}
			a.mu.Lock()
			a.ask, a.askCancel = nil, nil
			if a.run.State == core.WorkflowRunning && !a.lost {
				v, err := a.inst.Decide(answer)
				d.verdictLocked(a, v, err)
			}
			a.mu.Unlock()
			continue
		}
		if a.run.State != core.WorkflowRunning || a.personTask != "" || a.ask != nil {
			var due <-chan time.Time
			if a.personTask == "" && a.ask == nil {
				if d.goOnLocked(a) {
					a.mu.Unlock()
					continue
				}
				if a.run.ResumeAt != nil {
					// Looked at often: a timer stands still while the computer sleeps.
					due = time.After(min(waitLook, max(time.Millisecond, a.run.ResumeAt.Sub(d.opts.Clock()))))
				}
			}
			a.mu.Unlock()
			select {
			case <-a.wake:
				continue
			case <-due:
				continue
			case <-d.ctx.Done():
				return
			}
		}
		spec, err := a.inst.Spec()
		if err != nil {
			d.verdictLocked(a, Verdict{}, err)
			a.mu.Unlock()
			continue
		}
		taskID := core.NewID(core.PrefixTask)
		b := &binding{run: a, tools: spec.Tools, ended: make(chan PhaseOutcome, 1)}
		d.mu.Lock()
		d.bindings[taskID] = b
		d.mu.Unlock()
		a.run.PhaseTaskID, a.run.PhaseTaskIter = taskID, a.inst.Iteration()
		a.run.PhaseTasks = append(a.run.PhaseTasks, taskID)
		// Phase entry is saved before the submit, with the task id
		// pre-allocated, so a crash cannot submit a phase twice (022 §4).
		if err := d.saveLocked(a, false); err != nil {
			a.run.PhaseTaskID = ""
			a.run.PhaseTasks = a.run.PhaseTasks[:len(a.run.PhaseTasks)-1]
			lost := a.lost
			a.mu.Unlock()
			d.unbind(taskID)
			if lost {
				return
			}
			d.pause(a, "error")
			continue
		}
		d.notifyLocked(a, "workflow.phase")
		meta := map[string]string{
			core.MetaWorkflowRunID:   a.run.ID,
			core.MetaWorkflowPhase:   a.inst.Phase(),
			core.MetaWorkflowAttempt: strconv.Itoa(a.inst.Attempt()),
		}
		for k, v := range spec.Labels {
			if _, taken := meta[k]; !taken {
				meta[k] = v
			}
		}
		session := a.run.SessionID
		a.mu.Unlock()
		if err := d.host.SubmitTask(d.ctx, session, taskID, spec, meta); err != nil {
			d.unbind(taskID)
			if d.ctx.Err() != nil {
				return
			}
			slog.Warn("workflow: submit phase task", "task", taskID, "err", err)
			a.mu.Lock()
			a.run.PhaseTaskID = ""
			a.mu.Unlock()
			d.pause(a, "error")
			continue
		}
		a.mu.Lock()
		cancelled := a.run.State == core.WorkflowCancelled
		a.mu.Unlock()
		if cancelled { // Cancel came before the task was there to be stopped
			d.host.CancelTask(d.ctx, taskID)
		}
		out, ok := d.wait(taskID, b)
		d.unbind(taskID)
		if !ok {
			return // the driver is stopping
		}
		d.apply(a, out)
	}
}

// settle decides what an adopted run's recorded phase task means (022 §6).
func (d *Driver) settle(a *active) {
	a.mu.Lock()
	taskID, iter, stopped := a.run.PhaseTaskID, a.run.PhaseTaskIter, a.stopped
	a.stopped = false
	a.mu.Unlock()
	clear := func() {
		a.mu.Lock()
		a.run.PhaseTaskID = ""
		_ = d.saveLocked(a, false)
		a.mu.Unlock()
	}
	if taskID == "" || !d.host.TaskExists(d.ctx, taskID) {
		clear() // never submitted: the loop submits the phase afresh
		return
	}
	st, msg, done := d.host.TaskOutcome(d.ctx, taskID)
	if !done {
		// Not terminal and not ours: its daemon died mid-run.
		st, msg = core.TaskFailed, "the daemon stopped while this phase ran"
	}
	a.mu.Lock()
	moved := a.inst.Iteration() != iter
	a.mu.Unlock()
	if moved || stopped {
		clear() // the transition was saved with it, or a clean stop: no attempt
		return
	}
	d.apply(a, PhaseOutcome{TaskID: taskID, State: st, Error: msg, ToolsRan: d.host.ToolsRan(d.ctx, taskID)})
}

// wait blocks until the task ends; ok is false when the driver stops.
func (d *Driver) wait(taskID string, b *binding) (PhaseOutcome, bool) {
	tick := time.NewTicker(d.opts.PollEvery)
	defer tick.Stop()
	for {
		select {
		case out := <-b.ended:
			return out, true
		case <-tick.C:
			if st, msg, done := d.host.TaskOutcome(d.ctx, taskID); done {
				return PhaseOutcome{TaskID: taskID, State: st, Error: msg}, true
			}
		case <-d.ctx.Done():
			return PhaseOutcome{}, false
		}
	}
}

// apply hands a task's outcome to the workflow and records the verdict.
func (d *Driver) apply(a *active, out PhaseOutcome) {
	if out.ToolsRan == 0 && out.State != core.TaskCancelled {
		out.ToolsRan = d.host.ToolsRan(d.ctx, out.TaskID)
	}
	if h, ok := d.host.(failureHost); ok && out.State == core.TaskFailed {
		out.Failure, out.RetryAt = h.Failure(d.ctx, out.TaskID)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run.PhaseTaskID == out.TaskID {
		a.run.PhaseTaskID = ""
	}
	if a.lost || a.run.State.Terminal() {
		return
	}
	v, err := a.inst.After(out)
	d.verdictLocked(a, v, err)
}

// verdictLocked records a workflow decision (a.mu held) and saves.
func (d *Driver) verdictLocked(a *active, v Verdict, err error) {
	event := "workflow.saved"
	switch {
	case err != nil && (errors.Is(err, ErrOwnerConflict) || a.lost):
		return
	case err != nil:
		a.run.State, a.run.PauseReason = core.WorkflowFailed, "error: "+err.Error()
		event = "workflow.failed"
	case v.Done:
		a.run.State = core.WorkflowCompleted
		event = "workflow.completed"
	case v.Ask != nil:
		a.ask = v.Ask
		event = "workflow.gave_up"
	case v.Fail != "" && a.run.State == core.WorkflowRunning:
		a.run.State, a.run.PauseReason = core.WorkflowFailed, v.Fail
		event = "workflow.failed"
	case v.Pause != "" && a.run.State == core.WorkflowRunning:
		a.run.State, a.run.PauseReason, a.run.PauseDetail = core.WorkflowPaused, v.Pause, v.Detail
		d.waitLocked(a, v)
		event = "workflow.paused"
	}
	if v.Pause == "" {
		a.run.Waits = 0 // the provider answered
	}
	if err := d.saveLocked(a, false); err != nil {
		return
	}
	if a.run.State.Terminal() {
		d.finishLocked(a)
	}
	d.notifyLocked(a, event)
}

func (d *Driver) pause(a *active, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run.State != core.WorkflowRunning {
		return
	}
	a.run.State, a.run.PauseReason = core.WorkflowPaused, reason
	if d.saveLocked(a, false) == nil {
		d.notifyLocked(a, "workflow.paused")
	}
}

// saveLocked refreshes the run record from the instance and stores it with
// a CAS on its version (a.mu held). A conflict means another daemon owns
// the run: this driver drops it. fromTool marks saves the instance makes
// (goal mutations, transitions), which also tell OnChange.
func (d *Driver) saveLocked(a *active, fromTool bool) error {
	return d.saveWithinLocked(context.WithoutCancel(d.ctx), a, fromTool)
}

func (d *Driver) saveWithinLocked(ctx context.Context, a *active, fromTool bool) error {
	if a.lost {
		return ErrOwnerConflict
	}
	r := a.run
	r.Phase, r.PhaseIter, r.Attempt = a.inst.Phase(), a.inst.Iteration(), a.inst.Attempt()
	if snap, err := a.inst.Snapshot(); err == nil {
		r.Context = snap
	}
	now := d.opts.Clock()
	r.UpdatedAt = now
	if !r.State.Terminal() && r.Owner != "" {
		r.LeaseExpiry = now.Add(d.opts.LeaseTTL)
	}
	if r.State == core.WorkflowRunning && r.Owner == "" {
		r.Owner, r.LeaseExpiry = d.opts.Owner, now.Add(d.opts.LeaseTTL)
	}
	if r.State.Terminal() && r.FinishedAt == nil {
		r.FinishedAt = &now
	}
	if d.opts.Store == nil {
		r.Version++
	} else {
		rec := r.Clone()
		rec.Version = r.Version + 1
		if err := d.opts.Store.UpdateWorkflowRun(ctx, rec, r.Version); err != nil {
			if errors.Is(err, store.ErrConflict) {
				a.lost = true
				d.dropLocked(a)
				slog.Warn("workflow: lost the run to another daemon", "run", r.ID)
				return ErrOwnerConflict
			}
			return errs.Errorf("save workflow run: %w", err)
		}
		r.Version = rec.Version
	}
	if fromTool {
		d.notifyLocked(a, "workflow.saved")
	}
	// Other saves (lease renewals, phase entry) are told by their caller.
	return nil
}

// renew extends the leases of this daemon's runs.
func (d *Driver) renew() {
	defer d.wg.Done()
	t := time.NewTicker(d.opts.RenewEvery)
	defer t.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-t.C:
			// Take over the runs of daemons whose lease lapsed (a crash
			// while this daemon was already up).
			if _, err := d.Recover(d.ctx); err != nil && d.ctx.Err() == nil {
				slog.Warn("workflow: recover runs", "err", err)
			}
			d.storeStops()
			for _, a := range d.all() {
				a.mu.Lock()
				if !a.lost && !a.run.State.Terminal() && a.run.Owner == d.opts.Owner {
					_ = d.saveLocked(a, false)
				}
				a.mu.Unlock()
			}
		}
	}
}

// finishLocked frees the session of a terminal run (a.mu held).
func (d *Driver) finishLocked(a *active) {
	d.mu.Lock()
	if d.bySession[a.run.SessionID] == a.run.ID {
		delete(d.bySession, a.run.SessionID)
	}
	d.mu.Unlock()
}

// dropLocked forgets a lost run (a.mu held).
func (d *Driver) dropLocked(a *active) {
	d.mu.Lock()
	if d.bySession[a.run.SessionID] == a.run.ID {
		delete(d.bySession, a.run.SessionID)
	}
	delete(d.runs, a.run.ID)
	d.mu.Unlock()
	poke(a)
}

// Forget drops a deleted session's runs from memory; their loops stop.
func (d *Driver) Forget(sessionID string) {
	for _, a := range d.all() {
		a.mu.Lock()
		if a.run.SessionID == sessionID {
			a.lost = true
			d.dropLocked(a)
		}
		a.mu.Unlock()
	}
}

func (d *Driver) all() []*active {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]*active, 0, len(d.runs))
	for _, a := range d.runs {
		out = append(out, a)
	}
	return out
}

func (d *Driver) lookup(id string) (*active, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if a := d.runs[id]; a != nil {
		return a, nil
	}
	return nil, ErrNotFound
}

func (d *Driver) unbind(taskID string) {
	d.mu.Lock()
	delete(d.bindings, taskID)
	d.mu.Unlock()
}

func (d *Driver) notifyLocked(a *active, event string) {
	if d.opts.OnChange != nil {
		d.opts.OnChange(a.run.Clone(), event)
	}
}

func lastTask(r *core.WorkflowRun) string {
	if n := len(r.PhaseTasks); n > 0 {
		return r.PhaseTasks[n-1]
	}
	return ""
}

func poke(a *active) {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func sortRuns(rs []*core.WorkflowRun) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && rs[j].CreatedAt.Before(rs[j-1].CreatedAt); j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}
