package server

// The turn gate and the server's wakes (PRD-065). An idle interactive session
// hears of its background work in a turn the daemon starts, whether or not a
// terminal is attached. Everything that creates a turn in a session does so
// under that session's gate, so a prompt and a wake cannot both find it idle.

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// wakeGather is how long events are collected before a wake is tried.
	wakeGather = 2 * time.Second
	// wakeSpacing is the least time between a wake's end and the next.
	wakeSpacing = 10 * time.Second
)

// errSessionBusy refuses a turn that may only start in an idle session.
var errSessionBusy = errors.New("the session is busy")

// turnGates orders the turns the daemon starts by itself against all others.
type turnGates struct {
	srv   *Server
	clock clock

	mu       sync.Mutex
	sessions map[string]*sessionGate
	closed   bool
	trying   sync.WaitGroup
	tries    int
}

// sessionGate is one session's record. mu is held while a turn is created;
// the other fields are guarded by turnGates.mu, which is only held briefly.
type sessionGate struct {
	mu sync.Mutex

	// running holds this process's runs of the session until their
	// goroutine is done: a cancelled task is terminal in the store before
	// its run has stopped writing the transcript.
	running map[string]bool
	// tail is the newest turn later ones must wait for: a turn the daemon
	// started, or one that waited behind such a turn.
	tail *turnLink

	wakes    int // in a row, without a prompt from a person
	wakeTask string
	lastWake time.Time // the end of the last wake

	stop func() // the pending try, nil for none
}

type turnLink struct {
	taskID string
	done   chan struct{}
	closed bool
	prev   *turnLink
}

func newTurnGates(s *Server, c clock) *turnGates {
	if c == nil {
		c = realClock{}
	}
	return &turnGates{srv: s, clock: c, sessions: map[string]*sessionGate{}}
}

// gate is the session's record. t.mu is held.
//
//go:noinline
func (t *turnGates) gate(sessionID string) *sessionGate {
	g := t.sessions[sessionID]
	if g == nil {
		g = &sessionGate{running: map[string]bool{}}
		t.sessions[sessionID] = g
	}
	return g
}

// lock takes the session's gate; no turn is created in it by anyone else
// until the returned function is called. "" (a session yet to be made) needs
// none.
func (t *turnGates) lock(sessionID string) func() {
	if t == nil || sessionID == "" {
		return func() {}
	}
	t.mu.Lock()
	g := t.gate(sessionID)
	t.mu.Unlock()
	g.mu.Lock()
	return g.mu.Unlock
}

// create stores task under its session's gate, if admit (nil for always) lets
// it.
func (t *turnGates) create(ctx context.Context, task *core.Task, admit func() error) error {
	defer t.lock(task.SessionID)()
	if admit != nil {
		if err := admit(); err != nil {
			return err
		}
	}
	if err := t.srv.Store.CreateTask(ctx, task); err != nil {
		return errs.Errorf("create task: %w", err)
	}
	if daemonTurn(task) {
		t.link(task.SessionID, task)
	}
	return nil
}

// daemonTurn reports whether the daemon started the task by itself, so later
// turns of the session wait for it.
//
//go:noinline
func daemonTurn(task *core.Task) bool {
	return task.Metadata[core.MetaWake] != "" || task.Metadata[core.MetaSchedule] != ""
}

// link makes task the turn later ones wait for. The gate is held, or nobody
// else knows the session yet.
func (t *turnGates) link(sessionID string, task *core.Task) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.linkLocked(t.gate(sessionID), task)
}

func (t *turnGates) linkLocked(g *sessionGate, task *core.Task) *turnLink {
	if g.tail != nil && g.tail.taskID == task.ID {
		return g.tail
	}
	g.tail = &turnLink{taskID: task.ID, done: make(chan struct{}), prev: g.tail}
	if task.Metadata[core.MetaWake] != "" {
		g.wakeTask = task.ID
	}
	return g.tail
}

// began records a run of the session and returns what must end before it may
// start.
func (t *turnGates) began(sessionID string, task *core.Task) *turnLink {
	if t == nil || sessionID == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.gate(sessionID)
	g.running[task.ID] = true
	if m := t.srv.teams.began(sessionID, task.ID); m != nil {
		t.srv.shells.AgentStarted(m.lead) // a turn the person started
	}
	if g.tail == nil && !daemonTurn(task) {
		return nil
	}
	return t.linkLocked(g, task).prev
}

// wait blocks until l and everything before it ended, or ctx is done.
func (t *turnGates) wait(ctx context.Context, l *turnLink) {
	for l != nil {
		select {
		case <-l.done:
		case <-ctx.Done():
			return
		}
		t.mu.Lock()
		l = l.prev
		t.mu.Unlock()
	}
}

// release lets later turns start although task still runs: it waits for a
// person, whose next prompt must not hang behind it.
func (t *turnGates) release(sessionID, taskID string) {
	if t == nil || sessionID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.releaseLocked(t.gate(sessionID), taskID)
}

func (t *turnGates) releaseLocked(g *sessionGate, taskID string) {
	for l := g.tail; l != nil; l = l.prev {
		if l.taskID == taskID && !l.closed {
			l.closed = true
			close(l.done)
		}
	}
	for g.tail != nil && g.tail.closed {
		g.tail = g.tail.prev
	}
}

// releaseFor releases the turn a question of task belongs to: its own, or
// that of the conversation a subagent works for.
func (t *turnGates) releaseFor(ctx context.Context, task *core.Task) {
	if t == nil {
		return
	}
	for range 16 { // deeper than subagents nest
		t.release(task.SessionID, task.ID)
		if task.ParentTaskID == "" {
			return
		}
		parent, err := t.srv.Store.GetTask(context.WithoutCancel(ctx), task.ParentTaskID)
		if err != nil {
			return
		}
		task = parent
	}
}

// abandon ends a task whose run could not even be loaded.
func (t *turnGates) abandon(taskID string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, g := range t.sessions {
		t.releaseLocked(g, taskID)
	}
}

// ended records that a run is over and tries again to deliver what is still
// pending: a run that was cancelled or failed did not read it.
func (t *turnGates) ended(sessionID, taskID string) {
	if t == nil || sessionID == "" {
		return
	}
	t.mu.Lock()
	g := t.gate(sessionID)
	delete(g.running, taskID)
	t.releaseLocked(g, taskID)
	if g.wakeTask == taskID {
		g.wakeTask, g.lastWake = "", t.clock.Now()
	}
	t.tries++ // from the turn to what comes of it there is no moment with nothing pending
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.tries--
		t.mu.Unlock()
	}()
	if t.srv.teams.of(sessionID) != nil {
		t.srv.executor.teammateOver(sessionID, taskID, true)
		return
	}
	t.srv.goals.turnEnded(sessionID, taskID)
	t.poke(sessionID)
}

// poke schedules a wake try if something worth a turn is pending. It is the
// shells' OnNotice hook, so it must not block.
func (t *turnGates) poke(sessionID string) {
	if t == nil {
		return
	}
	if m := t.srv.teams.of(sessionID); m != nil {
		go t.srv.executor.wakeTeammate(m)
		return
	}
	t.deliver(sessionID)
	if t.srv.shells.PendingWake(sessionID) != "" {
		t.schedule(sessionID, wakeGather)
	}
}

func (t *turnGates) schedule(sessionID string, d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	g := t.gate(sessionID)
	if g.stop != nil {
		return // that try sees this notice too
	}
	g.stop = t.clock.AfterFunc(d, func() { t.fire(sessionID, g) })
}

func (t *turnGates) fire(sessionID string, g *sessionGate) {
	t.mu.Lock()
	if t.closed || g.stop == nil {
		t.mu.Unlock()
		return
	}
	g.stop = nil
	t.tries++
	t.trying.Add(1)
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.tries--
		t.mu.Unlock()
		t.trying.Done()
	}()
	if again := t.try(context.Background(), sessionID); again > 0 {
		t.schedule(sessionID, again)
	}
}

// pending counts wakes about to be tried, which keep the daemon up.
func (t *turnGates) pending() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.tries
	for _, g := range t.sessions {
		if g.stop != nil {
			n++
		}
	}
	return n
}

// close stops the timers and waits for a try in progress.
func (t *turnGates) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.closed = true
	for _, g := range t.sessions {
		if g.stop != nil {
			g.stop()
			g.stop = nil
		}
	}
	t.mu.Unlock()
	t.trying.Wait()
}

// idle lists the session's top-level tasks, oldest first, and says whether
// nothing runs in it. What cannot be read counts as busy, with the error.
func (t *turnGates) idle(ctx context.Context, sessionID string) ([]*core.Task, bool, error) {
	tasks, err := t.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, false, err
	}
	for _, k := range tasks {
		if !k.State.Terminal() {
			return tasks, false, nil
		}
	}
	t.mu.Lock()
	running := len(t.gate(sessionID).running)
	t.mu.Unlock()
	if running > 0 {
		return tasks, false, nil
	}
	if _, err := t.srv.Store.ActiveWorkflowRun(ctx, sessionID); err == nil {
		return tasks, false, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return tasks, false, err
	}
	return tasks, true, nil
}

// inTurn says whether a turn of the session is not through, although its task
// may have ended already.
func (t *turnGates) inTurn(sessionID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.gate(sessionID).running) > 0
}

// clientTask is the newest task a client submitted: not a wake, a schedule's
// run, a message
// from another agent, or a workflow's phase.
//
//go:noinline
func clientTask(tasks []*core.Task) *core.Task {
	var program *core.Task
	for i := len(tasks) - 1; i >= 0; i-- {
		k := tasks[i]
		if daemonTurn(k) || k.Metadata["message_from"] != "" || k.Metadata[core.MetaWorkflowRunID] != "" {
			continue
		}
		if k.Metadata[core.MetaFromProgram] == "" {
			return k
		}
		if program == nil {
			program = k
		}
	}
	return program // its flags hold only where the person has none
}

// allowance is the settings' word on wakes for the session of last.
func (t *turnGates) allowance(last *core.Task) (on bool, limit int) {
	dir := ""
	if last != nil && t.srv.ext != nil && t.srv.ext.localProjects {
		dir = last.Metadata[ProjectDirKey]
	}
	return config.BackgroundWake(dir, taskFlag(last))
}

// try starts a wake if the session is idle, eligible and has a notice worth a
// turn. It returns when to try again, 0 to wait for the next event (a notice,
// or the end of a turn or workflow run).
func (t *turnGates) try(ctx context.Context, sessionID string) time.Duration {
	defer t.lock(sessionID)()
	kind := t.srv.shells.PendingWake(sessionID)
	if kind == "" {
		return 0
	}
	if _, err := t.srv.Store.GetSession(ctx, sessionID); err != nil {
		return 0
	}
	tasks, idle, err := t.idle(ctx, sessionID)
	if err != nil {
		slog.Warn("wake: read the session's tasks", "session_id", sessionID, "err", err)
		return wakeSpacing
	}
	last := clientTask(tasks)
	if !idle || last == nil || last.Metadata[InteractiveKey] != "true" {
		return 0
	}
	on, limit := t.allowance(last)
	t.mu.Lock()
	g := t.gate(sessionID)
	wakes, since := g.wakes, t.clock.Now().Sub(g.lastWake)
	t.mu.Unlock()
	if !on || wakes >= limit {
		return 0
	}
	if since < wakeSpacing {
		return wakeSpacing - since
	}
	task, err := wakeTask(last, kind)
	if newest := tasks[len(tasks)-1]; err == nil && keepsCeiling(newest) {
		inheritCeiling(task.Metadata, newest, t.srv.modes)
	}
	if _, set := t.srv.modes.Get(sessionID); !set && err == nil {
		task.Execution.PermissionMode = last.Execution.PermissionMode
	}
	if err == nil {
		err = t.srv.Store.CreateTask(ctx, task)
	}
	if err != nil {
		slog.Warn("wake: create the task", "session_id", sessionID, "err", err)
		return wakeSpacing
	}
	t.countWake(sessionID, task)
	if t.srv.executor.onChange != nil {
		t.srv.executor.onChange(api.Notification{Type: "task.changed", TaskID: task.ID, SessionID: sessionID, AgentID: task.AgentID, State: string(task.State)})
	}
	if err := t.srv.executor.start(ctx, task); err != nil {
		slog.Warn("wake: start the task", "task_id", task.ID, "err", err)
		t.ended(sessionID, task.ID)
	}
	return 0
}

func (t *turnGates) countWake(sessionID string, task *core.Task) {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.gate(sessionID)
	g.wakes++
	t.linkLocked(g, task)
}

// wakeDropped are the keys of a client's task that belong to that one turn.
var wakeDropped = []string{"message_from", core.MetaFromProgram, core.MetaProgramOf, core.MetaLeftOut, runtime.WorkflowKeywordKey, runtime.PlanAskedKey, "new_session_id", core.MetaLate, core.MetaDescribe, core.MetaPromptHost, core.MetaEndUnread, core.MetaBrowser, core.MetaNamedFiles, core.MetaFileMentions, core.MetaPastedImages, core.MetaShellOutput, core.MetaGoal, core.MetaNarrowed, setupKey, setupOnlyKey,
	core.MetaWorkflowRunID, core.MetaWorkflowPhase, core.MetaWorkflowAttempt, metaPhaseModel, metaModeCeiling,
	metaAMPReplyMachine, metaAMPReplySession, metaAMPReplyAgent, metaAMPCorrelation, metaAMPDelivery}

// wakeTask is a turn like last, the client's own, for a notice of kind. The
// permission mode is left to the session: the one of last may have been
// changed since, and naming it here would undo that.
func wakeTask(last *core.Task, kind string) (*core.Task, error) {
	meta := make(map[string]string, len(last.Metadata)+1)
	for k, v := range last.Metadata {
		meta[k] = v
	}
	for _, k := range wakeDropped {
		delete(meta, k)
	}
	meta[core.MetaWake] = kind
	exec := last.Execution
	exec.PermissionMode = ""
	k := &core.Task{
		ID: core.NewID(core.PrefixTask), AgentID: last.AgentID, SessionID: last.SessionID, State: core.TaskCreated,
		Input: core.WakeInput(kind), Execution: exec, Metadata: meta, CreatedAt: core.Now(), Version: 1,
	}
	accepted, err := k.State.TransitionTo(core.TaskAccepted)
	if err != nil {
		return nil, err
	}
	k.State, k.AcceptedAt = accepted, nowPtr()
	return k, nil
}

// Submit implements api.TurnGate: create runs under the session's gate. A
// wake submitted by a client that still does so itself becomes the wake if
// one is due; otherwise nothing is created and the newest turn, which took
// the notice, is returned.
func (t *turnGates) Submit(ctx context.Context, task *core.Task, create func() (*core.Task, error)) (*core.Task, error) {
	delete(task.Metadata, core.MetaWake)
	delete(task.Metadata, core.MetaSchedule)
	if task.Metadata[core.MetaFromProgram] != "" {
		for _, k := range askersKeys {
			delete(task.Metadata, k)
		}
	}
	if task.SessionID == "" {
		return create()
	}
	defer t.lock(task.SessionID)()
	if !core.IsWakeInput(task.Input) {
		existing, err := create()
		if err == nil && existing == nil && task.Metadata["message_from"] == "" && task.Metadata[core.MetaFromProgram] == "" {
			t.mu.Lock()
			t.gate(task.SessionID).wakes = 0 // a person is there again
			t.mu.Unlock()
			t.srv.teams.personWrote(task.SessionID)
		}
		return existing, err
	}
	tasks, idle, err := t.idle(ctx, task.SessionID)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return create()
	}
	kind := t.srv.shells.PendingWake(task.SessionID)
	_, limit := t.allowance(clientTask(tasks))
	t.mu.Lock()
	capped := t.gate(task.SessionID).wakes >= limit
	t.mu.Unlock()
	if !idle || kind == "" || capped {
		return tasks[len(tasks)-1], nil
	}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	task.Metadata[core.MetaWake] = kind
	existing, err := create()
	if err == nil && existing == nil {
		t.countWake(task.SessionID, task)
	}
	return existing, err
}

// WakeHeld implements api.TurnGate: no turn will start for the session's
// pending notices until its next prompt.
func (t *turnGates) WakeHeld(ctx context.Context, sessionID string) bool {
	if t.srv.shells.PendingWake(sessionID) == "" {
		return false
	}
	tasks, err := t.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return false
	}
	last := clientTask(tasks)
	if last == nil || last.Metadata[InteractiveKey] != "true" {
		return true
	}
	on, limit := t.allowance(last)
	t.mu.Lock()
	defer t.mu.Unlock()
	return !on || t.gate(sessionID).wakes >= limit
}
