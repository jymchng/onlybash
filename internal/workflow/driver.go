package workflow

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Host is what the driver needs from the server: running tasks on a
// session through the same path as POST /v1/sessions/{id}/tasks.
type Host interface {
	// SubmitTask creates task taskID on the session for spec, labelled with
	// meta, and starts it.
	SubmitTask(ctx context.Context, sessionID, taskID string, spec PhaseSpec, meta map[string]string) error
	// CancelTask cancels a running task.
	CancelTask(ctx context.Context, taskID string)
	// TaskOutcome reports a task's terminal state; ok is false while it is
	// not terminal. The driver's fallback when TaskEnded is not called.
	TaskOutcome(ctx context.Context, taskID string) (state core.TaskState, errMsg string, ok bool)
}

// Options configure a Driver.
type Options struct {
	// Clock defaults to core.Now.
	Clock func() time.Time
	// PollEvery is how often a waiting run checks its task in the store
	// (default 2s); TaskEnded normally wakes it at once.
	PollEvery time.Duration
	// OnChange is told about every change to a run (event is
	// workflow.started, workflow.phase, workflow.paused, workflow.resumed,
	// workflow.completed, workflow.failed or workflow.cancelled). Called
	// without locks held.
	OnChange func(run *core.WorkflowRun, event string)
	// Save persists a run after each change (nil: runs live in memory).
	Save func(ctx context.Context, run *core.WorkflowRun) error
}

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
}

type binding struct {
	run    *active
	tools  []runtime.TurnTool
	person bool
	ended  chan PhaseOutcome
}

// NewDriver returns a driver; Close stops its goroutines.
func NewDriver(host Host, opts Options) *Driver {
	if opts.Clock == nil {
		opts.Clock = core.Now
	}
	if opts.PollEvery <= 0 {
		opts.PollEvery = 2 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Driver{
		host: host, opts: opts, ctx: ctx, cancel: cancel,
		runs: map[string]*active{}, bySession: map[string]string{}, bindings: map[string]*binding{},
	}
}

// Close stops every run's goroutine and waits for them. Runs keep their
// state; a running phase task is left to its own shutdown handling.
func (d *Driver) Close() {
	d.cancel()
	d.wg.Wait()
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
	}
	a := &active{run: run, inst: inst, wake: make(chan struct{}, 1)}
	d.mu.Lock()
	if _, busy := d.bySession[sessionID]; busy {
		d.mu.Unlock()
		return nil, ErrRunActive
	}
	d.runs[run.ID] = a
	d.bySession[sessionID] = run.ID
	d.mu.Unlock()
	if d.opts.Save != nil {
		if err := d.opts.Save(ctx, run.Clone()); err != nil {
			d.mu.Lock()
			delete(d.runs, run.ID)
			delete(d.bySession, sessionID)
			d.mu.Unlock()
			return nil, err
		}
	}
	started := run.Clone()
	d.notify(started.Clone(), "workflow.started")
	d.wg.Add(1)
	go d.loop(a)
	return started, nil
}

// Adopt takes over a run restored from storage (022): a running run starts
// its goroutine; paused and failed runs wait for Resume.
func (d *Driver) Adopt(run *core.WorkflowRun) error {
	w, ok := Lookup(run.Workflow)
	if !ok {
		return ErrUnknownWorkflow
	}
	inst, err := w.Restore(run.Context)
	if err != nil {
		return err
	}
	a := &active{run: run.Clone(), inst: inst, wake: make(chan struct{}, 1)}
	a.run.PhaseTaskID = ""
	d.mu.Lock()
	d.runs[run.ID] = a
	if !run.State.Terminal() {
		if _, busy := d.bySession[run.SessionID]; busy {
			d.mu.Unlock()
			return ErrRunActive
		}
		d.bySession[run.SessionID] = run.ID
	}
	d.mu.Unlock()
	if !run.State.Terminal() {
		d.wg.Add(1)
		go d.loop(a)
	}
	return nil
}

// Get returns a copy of a run.
func (d *Driver) Get(id string) (*core.WorkflowRun, error) {
	d.mu.Lock()
	a := d.runs[id]
	d.mu.Unlock()
	if a == nil {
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
// oldest first.
func (d *Driver) List(sessionID string) []*core.WorkflowRun {
	d.mu.Lock()
	var as []*active
	for _, a := range d.runs {
		as = append(as, a)
	}
	d.mu.Unlock()
	var out []*core.WorkflowRun
	for _, a := range as {
		a.mu.Lock()
		if sessionID == "" || a.run.SessionID == sessionID {
			out = append(out, a.run.Clone())
		}
		a.mu.Unlock()
	}
	sortRuns(out)
	return out
}

// Instance returns a run's live instance (for workflow-specific reads and
// person-side mutations, 020/024).
func (d *Driver) Instance(id string) (Instance, error) {
	d.mu.Lock()
	a := d.runs[id]
	d.mu.Unlock()
	if a == nil {
		return nil, ErrNotFound
	}
	return a.inst, nil
}

// Pause pauses a running run; its running phase task is cancelled.
func (d *Driver) Pause(ctx context.Context, id, reason string) (*core.WorkflowRun, error) {
	if reason == "" {
		reason = "person"
	}
	a, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	next, terr := a.run.State.TransitionTo(core.WorkflowPaused)
	if terr != nil || a.run.State != core.WorkflowRunning {
		defer a.mu.Unlock()
		return nil, badState(a.run, "pause")
	}
	a.run.State, a.run.PauseReason = next, reason
	task := a.run.PhaseTaskID
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(ctx, snap)
	d.notify(snap, "workflow.paused")
	if task != "" {
		d.host.CancelTask(ctx, task)
	}
	return snap, nil
}

// Resume restarts a paused or failed run at its current phase.
func (d *Driver) Resume(ctx context.Context, id string) (*core.WorkflowRun, error) {
	a, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	if a.run.State != core.WorkflowPaused && a.run.State != core.WorkflowFailed {
		defer a.mu.Unlock()
		return nil, badState(a.run, "resume")
	}
	next, terr := a.run.State.TransitionTo(core.WorkflowRunning)
	if terr != nil {
		defer a.mu.Unlock()
		return nil, terr
	}
	a.run.State, a.run.PauseReason = next, ""
	a.inst.Resumed()
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(ctx, snap)
	d.notify(snap, "workflow.resumed")
	poke(a)
	return snap, nil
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
	a.run.State = next
	task := a.run.PhaseTaskID
	d.finishLocked(a)
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(ctx, snap)
	d.notify(snap, "workflow.cancelled")
	if task != "" {
		d.host.CancelTask(ctx, task)
	}
	poke(a)
	return snap, nil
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
	if a.run.State.Terminal() || a.run.PhaseTaskID != "" || a.personTask != "" {
		a.mu.Unlock()
		return nil
	}
	spec, err := a.inst.Spec()
	if err != nil {
		a.mu.Unlock()
		return nil
	}
	a.personTask = t.ID
	a.mu.Unlock()
	b := &binding{run: a, tools: spec.Tools, person: true, ended: make(chan PhaseOutcome, 1)}
	d.mu.Lock()
	d.bindings[t.ID] = b
	d.mu.Unlock()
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
		a.mu.Lock()
		if a.run.State.Terminal() {
			a.mu.Unlock()
			return
		}
		if a.run.State != core.WorkflowRunning || a.personTask != "" {
			a.mu.Unlock()
			select {
			case <-a.wake:
				continue
			case <-d.ctx.Done():
				return
			}
		}
		spec, err := a.inst.Spec()
		if err != nil {
			a.mu.Unlock()
			d.fail(a, "error: "+err.Error())
			continue
		}
		taskID := core.NewID(core.PrefixTask)
		b := &binding{run: a, tools: spec.Tools, ended: make(chan PhaseOutcome, 1)}
		d.mu.Lock()
		d.bindings[taskID] = b
		d.mu.Unlock()
		a.run.PhaseTaskID = taskID
		a.run.PhaseTasks = append(a.run.PhaseTasks, taskID)
		snap := d.touch(a)
		meta := map[string]string{
			core.MetaWorkflowRunID:   a.run.ID,
			core.MetaWorkflowPhase:   a.inst.Phase(),
			core.MetaWorkflowAttempt: strconv.Itoa(a.inst.Attempt()),
		}
		session := a.run.SessionID
		a.mu.Unlock()
		d.persist(d.ctx, snap)
		d.notify(snap, "workflow.phase")
		if err := d.host.SubmitTask(d.ctx, session, taskID, spec, meta); err != nil {
			d.unbind(taskID)
			a.mu.Lock()
			a.run.PhaseTaskID = ""
			a.mu.Unlock()
			if d.ctx.Err() != nil {
				return
			}
			slog.Warn("workflow: submit phase task", "run", snap.ID, "err", err)
			d.pause(a, "error")
			continue
		}
		out, ok := d.wait(taskID, b)
		d.unbind(taskID)
		if !ok {
			return // the driver is closing
		}
		d.apply(a, out)
	}
}

// wait blocks until the task ends; ok is false when the driver closes.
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
	a.mu.Lock()
	if a.run.PhaseTaskID == out.TaskID {
		a.run.PhaseTaskID = ""
	}
	if a.run.State.Terminal() {
		a.mu.Unlock()
		return
	}
	v, err := a.inst.After(out)
	event := "workflow.phase"
	switch {
	case err != nil:
		a.run.State, a.run.PauseReason = core.WorkflowFailed, "error: "+err.Error()
		event = "workflow.failed"
	case v.Done:
		a.run.State = core.WorkflowCompleted
		d.finishLocked(a)
		event = "workflow.completed"
	case v.Fail != "":
		if a.run.State == core.WorkflowRunning {
			a.run.State = core.WorkflowFailed
		}
		a.run.PauseReason = v.Fail
		event = "workflow.failed"
	case v.Pause != "" && a.run.State == core.WorkflowRunning:
		a.run.State, a.run.PauseReason = core.WorkflowPaused, v.Pause
		event = "workflow.paused"
	}
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(d.ctx, snap)
	d.notify(snap, event)
}

func (d *Driver) pause(a *active, reason string) {
	a.mu.Lock()
	if a.run.State != core.WorkflowRunning {
		a.mu.Unlock()
		return
	}
	a.run.State, a.run.PauseReason = core.WorkflowPaused, reason
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(d.ctx, snap)
	d.notify(snap, "workflow.paused")
}

func (d *Driver) fail(a *active, reason string) {
	a.mu.Lock()
	if a.run.State != core.WorkflowRunning {
		a.mu.Unlock()
		return
	}
	a.run.State, a.run.PauseReason = core.WorkflowFailed, reason
	snap := d.touch(a)
	a.mu.Unlock()
	d.persist(d.ctx, snap)
	d.notify(snap, "workflow.failed")
}

// touch refreshes the run record from the instance (a.mu held) and
// returns a copy.
func (d *Driver) touch(a *active) *core.WorkflowRun {
	a.run.Phase = a.inst.Phase()
	a.run.PhaseIter = a.inst.Iteration()
	a.run.Attempt = a.inst.Attempt()
	if snap, err := a.inst.Snapshot(); err == nil {
		a.run.Context = snap
	}
	a.run.UpdatedAt = d.opts.Clock()
	a.run.Version++
	return a.run.Clone()
}

// finishLocked stamps a terminal run and frees its session (a.mu held).
func (d *Driver) finishLocked(a *active) {
	now := d.opts.Clock()
	a.run.FinishedAt = &now
	d.mu.Lock()
	if d.bySession[a.run.SessionID] == a.run.ID {
		delete(d.bySession, a.run.SessionID)
	}
	d.mu.Unlock()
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

func (d *Driver) persist(ctx context.Context, run *core.WorkflowRun) {
	if d.opts.Save == nil {
		return
	}
	if err := d.opts.Save(context.WithoutCancel(ctx), run); err != nil {
		slog.Warn("workflow: save run", "run", run.ID, "err", err)
	}
}

func (d *Driver) notify(run *core.WorkflowRun, event string) {
	if d.opts.OnChange != nil {
		d.opts.OnChange(run, event)
	}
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
