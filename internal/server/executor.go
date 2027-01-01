package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// Executor launches submitted tasks on the Freehand runtime. It owns session
// creation, workspace materialisation, event persistence and the final state
// transition, so the API layer stays free of runtime internals.
type Executor struct {
	// onChange, when set, publishes lightweight task/session change
	// notifications to API stream subscribers (PRD-002).
	onChange func(api.Notification)
	srv      *Server
	// events batches event persistence (PRD-030); one writer per server.
	events *eventWriter
	parts  *answerParts // nil but in a daemon

	// stateMu guards the State of the tasks that run: only the run changes
	// it, but what works beside it reports events with it.
	stateMu sync.Mutex

	mu       sync.Mutex
	inflight map[string]context.CancelFunc
	// stopsWait counts the stops the store has not taken (stop_unstored.go).
	stopsWait atomic.Int32
	stopsCtx  context.Context
	stopsEnd  context.CancelFunc
	// leased stops each run that holds a task lease, subagents' too.
	leased map[string]func()
	lost   sync.Map // the tasks that run here and are not this server's any more (abandoned.go)
	leases leaseKeeper
	// children are the subagents' runs, apart from inflight, which counts
	// the turns that keep the daemon up.
	children   map[string]context.CancelFunc
	places     map[string]int       // subagents at work, by conversation: see place
	comebacks  map[string]*comeback // by task
	exchanges  exchanges
	trees      treeUsers
	engineOpts runtime.Options
	// checked holds the sessions already searched for tool calls a crash
	// interrupted (PRD-062).
	checked map[string]bool
	// toldSwitches is what reportSwitches last said, by session.
	toldSwitches map[string]string
	// endDue are the reasons of the SessionEnd hooks that wait for a turn to
	// end, and ended the last task they ran after, both by session.
	endDue, ended map[string]*sessionEnd
	// See model_switch.go.
	watches     map[string]*hookWatch // by session
	channels    channels
	monitorsMu  sync.Mutex
	monitors    map[string]map[string]string // by session: a monitor's key to its shell (monitors.go)
	watching    sync.WaitGroup
	switchNotes map[string]*switchNote       // by session
	askedSwitch map[string]bool              // by session and model
	interrupts  map[string]api.InterruptedBy // by task
	asyncHooks  hooks.Async
	usedSkills  hooks.InUse       // for their hooks
	unsaved     map[string]string // by session: why the last turn's files could not be saved, until it is told
	closed      bool              // under mu
}

// NewExecutor builds a task executor bound to the server.
func (s *Server) NewExecutor() *Executor {
	e := &Executor{
		srv:        s,
		inflight:   make(map[string]context.CancelFunc),
		leased:     make(map[string]func()),
		children:   make(map[string]context.CancelFunc),
		places:     map[string]int{},
		engineOpts: runtime.Options{},

		toldSwitches: map[string]string{},
		endDue:       map[string]*sessionEnd{},
		ended:        map[string]*sessionEnd{},
		unsaved:      map[string]string{},
	}
	e.stopsCtx, e.stopsEnd = context.WithCancel(context.Background())
	e.usedSkills.Load, e.usedSkills.Save = e.loadSkillHooks, e.saveSkillHooks
	e.events = newEventWriter(func() store.Store { return s.Store }, eventWriterOptions{})
	return e
}

// Run launches a task. It returns as soon as the task is accepted; execution
// continues in the background. It is wired to api.TaskExecutor. A task that
// runs already, here or in another live server, is refused.
func (e *Executor) Run(ctx context.Context, taskID string) error {
	// The run context outlives this call: it is cancelled by Cancel or when the
	// run itself finishes.
	// A run started from inside a conversation (a teammate's message) keeps
	// that conversation's session id for its model requests.
	// While the database is away the run waits for it.
	ctx = store.Patient(ctx)
	runCtx, cancel := context.WithCancel(store.Patient(model.WithSessionID(context.Background(), model.SessionIDFrom(ctx))))
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		cancel()
		return errors.New("the server is stopping")
	}
	if _, running := e.inflight[taskID]; running {
		e.mu.Unlock()
		cancel()
		return errs.Errorf("task %s is running: %w", taskID, core.ErrInvalidTransition)
	}
	e.inflight[taskID] = cancel
	e.mu.Unlock()
	letGo := func() {
		e.mu.Lock()
		delete(e.inflight, taskID)
		e.mu.Unlock()
		cancel()
	}
	launched := false
	defer func() {
		if !launched {
			letGo()
		}
	}()
	// Before the task is read, so what is read is what the last owner left.
	release, task, err := e.lease(ctx, taskID, cancel)
	if err != nil {
		e.srv.turns.abandon(taskID)
		return err
	}
	defer func() {
		if !launched {
			release()
		}
	}()
	e.srv.Logger.Info("launching task", "task_id", taskID)

	if task == nil {
		if task, err = e.srv.Store.GetTask(ctx, taskID); err != nil {
			e.srv.turns.abandon(taskID)
			return errs.Errorf("load task %s: %w", taskID, err)
		}
	}
	after := e.srv.turns.began(task.SessionID, task)
	agent := api.SubmittedTo(ctx, task.AgentID)
	if agent == nil {
		agent, err = e.srv.Store.GetAgent(ctx, task.AgentID)
	}
	if err != nil {
		e.fail(ctx, task, errs.Errorf("load agent %s: %w", task.AgentID, err))
		e.cameBack(task.ID, "", nil)
		e.srv.turns.ended(task.SessionID, task.ID)
		return nil
	}
	if _, err := e.srv.providerFor(agent.Provider); err != nil {
		e.fail(ctx, task, err)
		e.cameBack(task.ID, "", nil)
		e.srv.turns.ended(task.SessionID, task.ID)
		return nil
	}

	launched = true
	go func() {
		defer func() {
			release()
			e.mu.Lock()
			delete(e.inflight, taskID)
			// In the same step: whoever sees that the run is over can rely on
			// the scheduler looking at it.
			e.srv.schedules.taskEnded(task)
			e.mu.Unlock()
			cancel()
		}()
		// A turn the daemon started runs to its end first (PRD-065).
		e.srv.turns.wait(runCtx, after)
		// Before inflight is cleared, so a wake that follows keeps the
		// daemon up without a gap. The first turn learns its session late.
		left := ""
		defer func() {
			e.cameBack(task.ID, left, nil)
			e.srv.turns.ended(task.SessionID, task.ID)
		}()
		leave, err := e.enterTree(runCtx, task.Metadata, task.ParentTaskID != "")
		if err != nil {
			e.fail(context.WithoutCancel(runCtx), task, err)
			return
		}
		defer func() { left = leave() }()
		e.execute(runCtx, task, agent)
	}()
	return nil
}

// start runs a task the caller has just created. One that cannot be started is
// marked failed with the reason, so it does not stay accepted for ever, unless
// it was refused because another server runs it.
func (e *Executor) start(ctx context.Context, task *core.Task) error {
	err := e.Run(ctx, task.ID)
	if err != nil && !alreadyRuns(err) {
		e.fail(ctx, task, err)
	}
	return err
}

// alreadyRuns reports whether Run refused a task because it runs already.
func alreadyRuns(err error) bool {
	return errors.Is(err, store.ErrConflict) || errors.Is(err, core.ErrInvalidTransition)
}

// lease claims a task for one run and renews the claim until release is
// called, so no other server on the same database starts it meanwhile. It
// fails with store.ErrConflict while another run has it. Only a server that
// crashed leaves a lease behind, which lapses by itself. Close calls cancel to
// stop the run. A store only one server uses needs no lease.
// The task comes with it where the store hands it out, else nil.
func (e *Executor) lease(ctx context.Context, taskID string, cancel func()) (release func(), task *core.Task, err error) {
	st, ok := e.srv.Store.(store.TaskLeaseStore)
	if !ok {
		return func() {}, nil, nil
	}
	ttl := e.srv.leaseTTL()
	owner := core.NewID("run_") // of this run alone: it never releases a later one's
	if c, ok := st.(store.TaskClaimStore); ok {
		task, err = c.ClaimedTask(ctx, taskID, owner, ttl)
	} else {
		err = st.ClaimTask(ctx, taskID, owner, ttl)
	}
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, nil, errs.Errorf("task %s is running, or the server that ran it crashed less than %s ago: %w", taskID, ttl, err)
		}
		return nil, nil, errs.Errorf("claim task %s: %w", taskID, err)
	}
	e.mu.Lock()
	e.leased[owner] = cancel
	e.mu.Unlock()
	drop := e.leases.keep(st, taskID, owner, ttl, func() { e.lost.Store(taskID, true); cancel() })
	return func() {
		drop()
		defer e.lost.Delete(taskID)
		e.flushEvents(taskID) // the run's last writes
		// Its own context: the run's may have been cancelled.
		rctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := st.ReleaseTask(rctx, taskID, owner); err != nil {
			slog.Warn("release the task's lease", "task_id", taskID, "err", err)
		}
		e.mu.Lock()
		delete(e.leased, owner)
		e.mu.Unlock()
	}, task, nil
}

// Close cancels every in-flight task and waits briefly for the goroutines to
// stop, so shutdown does not race with task output. Subagents that hold a lease
// are stopped too: another server may resume what this one no longer runs. It
// then drains and stops the event writer. No task starts any more.
func (e *Executor) Close() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for first := true; first || time.Now().Before(deadline); first = false {
		// Each time: a run may have started a subagent just before it stopped.
		e.mu.Lock()
		n := len(e.inflight) + len(e.leased) + len(e.children)
		for _, c := range e.inflight {
			c()
		}
		for _, c := range e.leased {
			c()
		}
		for _, c := range e.children { // one in the background outlives its parent's turn
			c()
		}
		e.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.unwatchAll()
	e.asyncHooks.Close()
	if e.events != nil {
		_ = e.events.Close()
	}
}

func (e *Executor) stopping() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

// Cancel stops an in-flight task. Idempotent.
func (e *Executor) Cancel(taskID string) {
	e.mu.Lock()
	cancel, ok := e.inflight[taskID]
	if !ok {
		cancel, ok = e.children[taskID]
	}
	e.mu.Unlock()
	if ok {
		cancel()
	}
}

// Tracked reports whether a task is currently executing in this process.
func (e *Executor) Tracked(taskID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.inflight[taskID]
	return ok
}

// active is Tracked for subagents' tasks too.
func (e *Executor) active(taskID string) bool {
	e.mu.Lock()
	_, child := e.children[taskID]
	e.mu.Unlock()
	return child || e.Tracked(taskID)
}

// trackChild lets Cancel reach a subagent's run until the returned function
// is called.
func (e *Executor) trackChild(ctx context.Context, taskID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	if e.closed {
		cancel() // it is not started any more
	}
	e.children[taskID] = cancel
	e.mu.Unlock()
	return ctx, func() {
		cancel()
		e.mu.Lock()
		delete(e.children, taskID)
		e.mu.Unlock()
	}
}

func (e *Executor) execute(ctx context.Context, task *core.Task, agent *core.Agent) {
	// Top-level runs report through the task store only.
	e.executeTracked(ctx, task, agent, 0, nil)
}

// executeTracked runs a task and, when out is non-nil, also reports the final
// output/error to the caller. It is shared by top-level tasks and delegated
// child runs so both go through one state machine.
func (e *Executor) executeTracked(ctx context.Context, task *core.Task, agent *core.Agent, depth int, out chan<- runOutcome) {
	s := e.srv
	started := time.Now() // measures also when the clock is set
	if depth > 0 {        // Run holds the lease of a top-level task
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		release, _, err := e.lease(context.WithoutCancel(ctx), task.ID, cancel)
		if err != nil {
			if !alreadyRuns(err) {
				e.fail(ctx, task, err)
			}
			e.report(out, "", err)
			return
		}
		defer release()
	}
	e.inheritSettingsDir(ctx, task)
	if depth == 0 { // after the workflow has started its next phase
		defer func() { e.turnOver(ctx, task.SessionID) }()
	}
	if depth == 0 && s.workflows != nil {
		// A workflow phase (or a person's prompt that carried its tools)
		// ends here, whatever the outcome (PRD-018).
		defer func() { s.workflows.TaskEnded(task.ID, task.State, task.Error) }()
	}

	tally := &runTally{}
	settle := func() { // what the run cost is saved with its end
		others := 0.0
		if depth == 0 {
			others = s.ledger.other(task.SessionID, true)
		}
		task.Spent = tally.spent(others)
	}
	defer func() {
		if v := recover(); v != nil {
			settle()
			e.crashed(ctx, task, out, v)
		}
	}()

	session, err := e.ensureSession(ctx, task, agent)
	if err != nil {
		// A cancelled run during setup is a cancellation, not a failure.
		if ctx.Err() != nil {
			task.Error = "cancelled"
			e.flushEvents(task.ID)
			_ = e.transition(context.WithoutCancel(ctx), task, core.TaskCancelled)
			e.recordEvent(ctx, task, nil, core.Event{Type: "task.cancelled"})
			e.report(out, "", ctx.Err())
			return
		}
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}

	if err := e.restrict(ctx, task, session); err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	if depth == 0 {
		e.enterStored(ctx, task, session)
		if typedByPerson(task) {
			e.exchanges.over(session.ID)
		}
		s.turns.began(session.ID, task) // a first turn had no session yet
		s.modes.In(session.ID, settingsDir(task))
		if task.Metadata[SessionStartKey] != "" {
			e.sessionContinues(session.ID)
			e.resumesWithoutSkills(task, session.ID)
		}
	}
	if depth == 0 && task.Metadata["no_session_persistence"] == "true" && e.onlyTask(ctx, session.ID, task.ID) {
		// Claude Code's --no-session-persistence: nothing is kept to resume.
		defer func() {
			_, _ = e.endSession(context.WithoutCancel(ctx), session.ID, "other") // it cannot come later
			e.forgetSession(ctx, session)
		}()
	}
	takenUp := task.State == core.TaskRunning
	if takenUp {
		// Resumed after the process that ran it died; Run refuses a task that
		// runs in this one.
		if err := e.transition(context.WithoutCancel(ctx), task, core.TaskRecovering); err != nil {
			e.fail(ctx, task, err)
			e.report(out, "", err)
			return
		}
	}
	// A run cancelled by now ends as cancelled below, not as failed here.
	if err := e.transition(context.WithoutCancel(ctx), task, core.TaskRunning); err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}

	perms, err := taskPermissionSettings(task)
	if err == nil && (s.ext == nil || !s.ext.localProjects) {
		_, err = config.ParseTaskFlag(task.Metadata[flagKey], true)
	}
	if err == nil {
		err = e.keepSandboxDirs(ctx, task)
	}
	if err == nil && depth == 0 {
		err = e.runAs(ctx, task, agent, session)
	}
	workdir := ""
	if err == nil {
		workdir, err = findProjectWorkdir(task)
	}
	if err != nil {
		e.fail(ctx, task, err)
		e.notifySpawner(ctx, task, session, "failed", err.Error())
		e.replyFabric(ctx, task, session, "failed", err.Error())
		e.report(out, "", err)
		return
	}

	ws, err := e.workspace(session)
	if err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	forked, err := e.openFork(ctx, task, ws)
	if err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	// The session's own model wins over its agent's: /model's session-only
	// choice is stored on the session (PATCH /v1/sessions/{id}) so a switch
	// applies to this conversation only and survives reattach and restart.
	if session.Model != "" || session.Provider != "" || agent.Model == "" {
		a := *agent
		if session.Model != "" {
			a.Model = session.Model
		}
		if session.Provider != "" {
			a.Provider = session.Provider
		}
		agent = &a
	}
	if m := task.Metadata[metaPhaseModel]; m != "" {
		// A goal-max phase's model (settings goalFlow.models, PRD-026),
		// on the session's provider.
		a := *agent
		a.Model = m
		agent = &a
	}
	named := *agent
	st, _ := config.ModelSettings(settingsDir(task), taskFlag(task)) // allowedModel deals with the error
	var planModel string
	named.Model, planModel = s.runModel(ctx, agent.Provider, agent.Model, st)
	agent = &named
	if agent, err = e.allowedModel(ctx, task, session, agent, depth); err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	var runSkills []skills.Skill
	var runTools []runtime.ExternalTool
	var about map[string]any
	var live []*mcp.Live
	var connected []runtime.MCPServer
	var again func(context.Context) runtime.MCPNow
	var arrived func() bool
	var skillsAgain func(context.Context) []skills.Skill
	var offered []mcp.Status // the MCP servers
	ownTurn := false         // of the conversation itself, for listenTurn
	bare, custom := task.Metadata["bare"] == "true", customized(task)
	if s.ext != nil {
		md := task.Metadata
		if bare {
			// --bare: only --mcp-config servers, and no skills.
			md = map[string]string{"mcp_config": task.Metadata["mcp_config"], "strict_mcp_config": "true", flagKey: task.Metadata[flagKey], InteractiveKey: task.Metadata[InteractiveKey]}
		}
		if task.Metadata[safeModeKey] == "true" {
			md = map[string]string{"strict_mcp_config": "true"}
		}
		var servers []mcp.Status
		if task.Metadata[agentServersKey] != "" {
			defer s.ext.mcp.Leave(task.ID)
		}
		runSkills, runTools, servers, arrived = s.ext.forRun(ctx, task.Metadata[ProjectDirKey], md, e.runServers(task)...)
		if !custom {
			runSkills = nil
		}
		if !s.ext.typedHere(task) {
			untypedSkills(runSkills)
		}
		if task.Metadata[core.MetaReminder] != "" {
			runSkills = reminderSkills(runSkills)
		}
		live, connected = liveServers(servers), connections(servers)
		offered = servers
		if custom && task.Metadata[core.MetaReminder] == "" {
			skillsAgain = func(ctx context.Context) []skills.Skill {
				found, _, _, _ := s.ext.forRun(ctx, task.Metadata[ProjectDirKey], md, e.runServers(task)...)
				return found
			}
		}
		again = func(ctx context.Context) runtime.MCPNow {
			_, tools, servers, arrived := s.ext.forRun(ctx, task.Metadata[ProjectDirKey], md, e.runServers(task)...)
			if ownTurn {
				e.listenTurn(ctx, task, session, servers)
			}
			return runtime.MCPNow{Tools: tools, Live: liveServers(servers), Servers: connections(servers), Arrived: arrived}
		}
		if task.Metadata[core.MetaDescribe] == "true" {
			about = s.ext.about(ctx, task.Metadata, servers)
		}
	}
	var nested *skillsBelow
	if s.ext != nil && custom && task.Metadata[core.MetaReminder] == "" && session != nil {
		nested = s.ext.skillsBelow(s.ext.projectDir(task.Metadata[ProjectDirKey]), task.Metadata[sourcesKey], runSkills, taskFlag(task), session.SkillFolders)
		if nested != nil {
			runSkills = append(runSkills, nested.all...)
		}
	}
	judgeAs := agent // a skill does not choose who judges it
	if (depth == 0 || task.Metadata[forkedSkillKey] != "" && !envvar.Truthy(envvar.SubagentModelForce)) && task.Metadata[metaPhaseModel] == "" {
		agent = e.skillModel(ctx, task, session, agent, runSkills)
	}
	if agent.Provider != judgeAs.Provider {
		judgeAs = agent
	}
	provider, err := s.providerFor(agent.Provider)
	if err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	if depth == 0 { // a subagent's are its parent's
		e.reportSwitches(ctx, task, session)
	}
	if workdir == "" {
		workdir = filepath.Join(ws, "workspace")
		if forked != nil {
			workdir = filepath.Join(forked.StateDir, "workspace")
		}
	}
	if !takenUp || !e.hasMode(session.ID) {
		e.adoptTurnMode(ctx, task, session)
	}
	mode := permissionModeWith(e, task, session, perms)
	extraDirs := taskExtraDirs(task, perms)
	// The run's model requests carry the main conversation's id: a
	// subagent or teammate session resolves to the session that spawned it,
	// also when its turn was sent from the agents hub.
	conversation, below := conversationPath(ctx, s.Store, session.ID, task)
	onlyFiles := restricted(task) && !runtime.NamesTool(task.Metadata["tools"], "bash") // it starts no command
	executor, network, err := e.executorFor(ctx, agent, workdir, mode, extraDirs, sandboxDirs(task), taskFlag(task), e.asksPerson(ctx, conversation, task, session), restricted(task) && !onlyFiles)
	if err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	defer func() { _ = executor.Close() }()
	e.reportUnenforced(ctx, task, session, agent)

	// The sandbox root is the project folder the client sent (or, without
	// one, the session's workspace directory), matching the executor policy.
	// Memory lives in the session folder, outside it, so shell commands
	// cannot rewrite the transcript; only the transcript tool can.
	hold := &completionHold{}
	// The runtime ends the task it is given when the run ends, before the
	// executor has saved that. It gets its own, so that nobody sees it early.
	runTask := *task
	if d, ok := config.UntrustedSettings(settingsDir(task)); ok {
		slog.Warn(d.String(), "task_id", task.ID)
	}
	flag := taskFlag(task)
	on, _ := taskSwitches(task) // off when they cannot be read: reportSwitches says so

	if depth == 0 && len(below) > 0 && s.teams.of(session.ID) == nil { // a subagent that goes on
		defer e.place(conversation, 0)()
	}
	of := ""
	var budget *runtime.SessionBudget
	team := false // it spends from the budget of the conversation above it
	if depth > 0 {
		of = conversation // a subagent's cost counts there
		team = task.Metadata[teammateKey] != ""
	} else if s.teams.of(session.ID) != nil { // the person wrote to a teammate
		of, team = conversation, true
	} else if len(below) > 0 { // a subagent that goes on
		of, team = conversation, true
		if back := e.comebackOf(task.ID); back != nil {
			ctx = runtime.PaidFrom(ctx, back.within)
		}
	}
	paidBy := conversation
	if main := e.asideOf(ctx, task); main != "" {
		of, paidBy = main, main
	}
	within, script := runtime.BudgetOf(ctx), (*runtime.BudgetMeter)(nil)
	if runtime.SpentInScript(ctx) != nil { // a workflow counts its agents itself
		within, script = nil, within
	}
	switch {
	case within != nil: // it spends from the budget of the turn that started it
	case team:
		budget = s.teamBudget(ctx, conversation, tally, on.SessionBudgetUSD)
	case depth == 0 || forked != nil: // other subagents have none (childExecution)
		budget, err = s.sessionBudget(ctx, task, agent, firstNonEmpty(of, session.ID), on.SessionBudgetUSD)
	}
	if err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	spent := s.spentBy(task, tally, agent.Provider, paidBy, of)
	if add := runtime.SpentInScript(ctx); add != nil { // an agent of a workflow, or one of its agents
		count := spent
		spent = func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool) {
			count(modelID, sentAt, u, usd, priced)
			add(usd, u.Total())
		}
	}
	talk := &messenger{exec: e, task: task, session: session}
	cfg := runtime.Config{
		Session:        session,
		Agent:          agent,
		Task:           &runTask,
		Provider:       provider,
		Executor:       executor,
		Shells:         s.shells,
		Unread:         func(m *runtime.UserMessage) { e.unread(session.ID, m) },
		Crashes:        s.crashes,
		PricingFor:     s.pricesOf(ctx, agent.Provider),
		Spent:          spent,
		SessionBudget:  budget,
		Within:         within,
		Script:         script,
		Telemetry:      e.telemetry(ctx, task, conversation, depth > 0 || conversation != session.ID),
		RepeatNotice:   config.RepeatCallNotice(flag),
		DefaultTimeout: 120 * time.Second,
		Workspace:      workdir,
		StateDir:       ws,
		TranscriptPath: filepath.Join(ws, "memory", "transcript.json"),
		Unsaved:        s.transcripts,
		Conversations:  e.conversations(task),
		Past:           e.past(task),
		// Read per run so /autocompact applies from the next turn.
		AutoCompactTokens: config.AutoCompactWindow(agent.Model, flag),
		CompactWarm:       config.CompactWarm(flag),
		CompactKeepTokens: config.CompactKeepTokens(flag),
		NoThinking:        config.ThinkingOff(settingsDir(task), ruleSources(task), flag),
		ThinkingSummary:   (task.Metadata[InteractiveKey] == "true" || task.Metadata[PromptUserKey] == "true") && config.ThinkingSummaries(settingsDir(task), ruleSources(task), flag),
		FallbackModels:    fallbackModels(task),
		NoWeb:             !on.WebTools,
		ProviderSearch:    config.ProviderSearch(flag),
		MaxOutputTokens:   config.MaxOutputTokens(flag),
		PromptCache:       promptCachePolicy(flag),
		Prompt:            task.Input,
		Execution:         task.Execution,
		Events: s.withModelUsage(task, tally, func(m string) (window, output int) {
			return s.providers.contextWindow(context.WithoutCancel(ctx), agent.Provider, m), runtime.OutputLimit(provider, m, config.MaxOutputTokens(flag))
		}, e.eventSink(ctx, task, session, hold)),
		Skills:            runSkills,
		NoSkillCommands:   !on.SkillCommands,
		Ask:               e.askUser(task, session, depth),
		PermissionAsk:     e.permissionAsk(task, session, depth),
		Remind:            s.schedules.reminders(task),
		Team:              e.teamFor(conversation, session, agent),
		Messenger:         talk,
		StopAgent:         talk.stopAgent,
		StopWaiting:       talk.stopWaiting,
		Spawner:           e.spawnerFor(task, session, on),
		ControlSocket:     s.ctl.ensure(session.ID),
		Fork:              forked,
		Modes:             s.modes,
		Rules:             taskPermissionRules(task, perms),
		RuleStore:         e.ruleStore(task),
		EffortCap:         config.EffortCap(settingsDir(task), ruleSources(task), flag),
		SettingsProblem:   settingsWatch(task),
		ExternalTools:     runTools,
		HookTools:         runTools,
		HookFields:        e.hookFields(task, session, conversation),
		HookModel:         e.hookModel(task, agent, depth),
		MCP:               live,
		MCPAgain:          again,
		MCPArrived:        arrived,
		MCPServers:        connected,
		MCPCommands:       s.ext.typedHere(task),
		Checkpoints:       &checkpointAdapter{st: s.Store},
		Approvals:         e.approvalGate(task),
		OnlyReads:         task.Metadata[onlyReadsKey] == "true",
		ConversationPlans: e.conversationPlans(ctx, task, conversation),
		ModeCeiling:       core.PermissionMode(task.Metadata[metaModeCeiling]),
		Network:           network,
		NetworkOff:        !network && config.SandboxNetworkOff(taskFlag(task)),
		Sandbox:           SandboxInfo(executor, sandboxDirs(task), flag),
		ExtraDirs:         extraDirs,
		NamedFiles:        s.ext.namedFiles(task),
		MentionsOff:       task.Metadata[core.MetaMentionsOff] == "true",
		TypedHere:         s.ext != nil && s.ext.localProjects && task.ParentTaskID == "",
	}
	s.schedules.watching(ctx, task, &cfg)
	if (depth == 0 || forked != nil) && s.ext != nil && !bare {
		cfg.Workflows = s.ext.runWorkflows(ctx, task.Metadata[ProjectDirKey], task.Metadata, on)
		cfg.WorkflowsIn = settingsDir(task)
		cfg.WorkflowSize = config.WorkflowSize(s.ext.projectDir(task.Metadata[ProjectDirKey]), flag)
		cfg.SaveWorkflowsIn = s.ext.saveWorkflowsIn(s.ext.projectDir(task.Metadata[ProjectDirKey]))
	}
	cfg.NoWorkflows = !on.Workflows || bare || task.Metadata["disable_skills"] == "true"
	cfg.InheritPermissionMode = true // adoptTurnMode did it
	cfg.Apart = apartOf(workdir, session.Worktree)
	cfg.SkillsAgain = skillsAgain
	if nested != nil && cfg.Sandbox == nil {
		if skillsAgain != nil {
			cfg.SkillsAgain = func(ctx context.Context) []skills.Skill { return append(skillsAgain(ctx), nested.all...) }
		}
		nested.save = func(dir string) { e.addSkillFolder(session.ID, dir) }
		cfg.SkillsBelow = nested.find
	} else if nested != nil { // as Claude Code: not while a sandbox is on
		runSkills = slices.DeleteFunc(slices.Clone(runSkills), func(sk skills.Skill) bool { return sk.Folder != "" })
		cfg.Skills = runSkills
	}
	if s.ext != nil {
		cfg.Languages, cfg.PluginBins = s.ext.pluginParts(ctx, task.Metadata[ProjectDirKey], task.Metadata)
		dir := s.ext.projectDir(task.Metadata[ProjectDirKey])
		cfg.ProjectTrusted = config.TrustedRepository(dir)
		if cfg.SkillsDir = dir; dir != "" {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				cfg.SkillsDir = real
			}
		}
	}
	images, lost := s.ext.pastedImages(task, ws)
	cfg.Images = images
	for range lost {
		cfg.Prompt += "\n" + runtime.ImageGoneText
	}
	if depth == 0 && s.workflows != nil {
		cfg.TurnTools = s.workflows.TurnTools(task)
	}
	if bare && !namesWebTool(task.Metadata["tools"]) {
		cfg.NoWeb = true // --bare leaves the web tools out unless --tools names them
	}
	if s.ext != nil && s.ext.localProjects {
		cfg.ReviewChoices = filepath.Join(config.Home(), "review.json")
		dir := s.ext.projectDir(task.Metadata[ProjectDirKey])
		cfg.Writing, cfg.BashOutput = config.WritingInstructions(dir, depth > 0, flag), config.BashOutputLimit(dir, flag)
		cfg.NoAutoInPlan = !config.AutoModeDuringPlan(dir, flag)
		if cfg.BashEditDiff = config.BashEditDiff(dir, flag); config.FileSnapshotsEnabled(dir, flag) {
			cfg.FileChanges = s.snapshots.Watch
		}
	}
	if s.ext != nil && s.ext.localProjects && custom {
		dir := s.ext.projectDir(task.Metadata[ProjectDirKey])
		cfg.MemoryFiles, cfg.AutoMemory, err = config.ProjectMemory(dir, flag)
		if err != nil {
			slog.Warn("load project memory settings", "task_id", task.ID, "err", err)
		}
		cfg.MemoryImports = config.InstructionImports(dir)
		cfg.MemoryExcluded = config.ExcludedInstructions(dir, flag)
		cfg.MemoryIndex, err = config.InstructionIndex(ctx, dir, s.ext.indexer, flag)
		if err != nil {
			slog.Warn("load the instruction index", "task_id", task.ID, "err", err)
		}
	}
	e.applyAgentFields(&cfg, task)
	defs := slices.DeleteFunc(e.agents(task).Definitions, func(d agentdefs.Definition) bool { return !mayStart(task, d.Name) })
	cfg.TaskAgents = agentdefs.List(defs)
	if about != nil {
		about["slash_commands"], about["agents"], about["skills"] = typedNames(task, runSkills, live), definitionNames(defs), skillNames(task, runSkills)
		cfg.About = about
	}
	cfg.FileMentions = s.ext.fileMentions(task, defs, runTools)
	cfg.ShellOutput = shellOutput(task)
	applyPermissionSettings(&cfg, perms)
	applyRestricted(&cfg, task)
	cfg.Judge = e.autoJudge(ctx, task, judgeAs, perms, conversation, below)
	if task.Metadata[promptsKey] == "none" && !cfg.NoPrompts {
		refusePrompts(&cfg, "--permission-prompts none refuses")
	}
	cfg.ContextWindow = s.providers.contextWindow(ctx, agent.Provider, agent.Model)
	if planModel != "" && agent.Model == named.Model { // no skill or restriction put another in its place
		cfg.PlanModel = planModel
		// One threshold for both, as the conversation goes from one to the other.
		if w := s.providers.contextWindow(ctx, agent.Provider, planModel); w > 0 && (cfg.ContextWindow == 0 || w < cfg.ContextWindow) {
			cfg.ContextWindow = w
		}
	}
	cfg.AutoCompactTokens = config.CompactAt(cfg.AutoCompactTokens, cfg.ContextWindow)
	e.outputStyle(ctx, task, session, &cfg)
	if about != nil && cfg.OutputStyle != nil {
		about["output_style"] = cfg.OutputStyle.Name
	}
	if cfg.Rules == nil { // a skill can add some
		cfg.Rules = &runtime.PermissionRules{}
	}
	if allows := task.Metadata[forkedAllowsKey]; allows != "" {
		cfg.Rules.Grant(workdir, strings.Split(allows, "\n"))
	}
	var monitors []*hooks.Monitor
	if cfg.Hooks, cfg.SkillUsed, monitors, err = e.hooksFor(ctx, task, session, workdir, depth, runSkills); err != nil {
		e.fail(ctx, task, err)
		e.report(out, "", err)
		return
	}
	if depth == 0 && conversation == session.ID {
		e.giveTitle(ctx, task, session, agent, provider)
		e.noteBranch(ctx, task, session)
		defer e.noteBranch(ctx, task, session) // the turn may have changed it
		ownTurn = true
		e.listenTurn(ctx, task, session, offered)
		cfg.SkillUsed = e.monitorTurn(ctx, task, session, workdir, monitors, cfg.SkillUsed)
	}
	cfg.SkillUsed = s.ext.countSkills(cfg.SkillUsed)
	if depth == 0 {
		e.watchFiles(ctx, task, session, cfg.Hooks)
		cfg.WatchPaths = func(paths []string) { e.watchPaths(session.ID, paths) }
		setupHooks(&cfg, task)
	}
	if depth == 0 && session != nil {
		s.keepEnded(&cfg, task, session, provider, agent.Provider, conversation)
		cfg.LinkPR = func(link string) { e.linkPR(session.ID, link) }
	}
	if cfg.Telemetry != nil && depth == 0 && !takenUp && conversation == session.ID {
		if how := startType(e.sessionStart(ctx, task, session)); how != "" {
			cfg.Telemetry.Started(how)
		}
		cfg.Telemetry.Prompted(task.Input, false)
	}
	if cfg.Hooks != nil && depth == 0 && !takenUp {
		cfg.SessionStart = e.sessionStart(ctx, task, session)
		cfg.MovedFrom = e.movedFrom(ctx, task, session, workdir)
		cfg.SwitchTexts = func(ctx context.Context) []string { return e.switchTexts(ctx, session.ID) }
		cfg.SetTitle = func(title string) { e.setTitle(ctx, task, session, title) }
	}

	// Each run gets its own engine so a delegated child can execute while the
	// parent is still inside engine.Run: a single shared engine would deadlock
	// on the runtime's per-engine run mutex. State is per-run (runState), so
	// separate engines only cost one small allocation per task.
	engine := runtime.NewEngine(e.engineOpts)
	// Give this run the ability to create subagents. Depth bounds recursion;
	// the delegator spawns scoped child agents and runs them in child sessions.
	if depth > 0 {
		cfg.Roster = talk.roster(ctx)
	}
	at := depth
	if at == 0 && s.teams.of(session.ID) == nil {
		at = len(below) // written to again, a subagent stands where it did
	}
	engine.SetDelegator(e.delegatorFor(task, at))
	if s.ext != nil && s.ext.localProjects && (depth == 0 || forked != nil) && projectWorkdir(task) != "" && !bare {
		in := &sessionTrees{e: e, task: task, session: session, agent: agent, cfg: &cfg, engine: engine}
		defer in.close()
		cfg.Worktrees = in
		cfg.OwnTree = e.ownTree(ctx, task, session)
	}

	// The runtime owns strategy but not persistence: it annotates the task
	// cursor, and the executor alone decides the terminal transition. Only a
	// cancel changes the record besides, and it ends ctx: it is not read again.
	e.setState(task, core.TaskRunning)
	runCtx := model.WithBetas(model.WithSessionID(ctx, conversation), task.Metadata[betasKey])
	if depth == 0 {
		e.noteInterrupted(ctx, session, task.ID)
	}
	// The turn takes messages from here on: a snapshot can take seconds, and
	// a message refused meanwhile would start a second turn.
	s.shells.OpenInbox(session.ID, task.ID)
	if depth == 0 {
		as := *task // told from the goroutine that saves
		defer s.disk.watch(session.ID, func(reason, remedy string) {
			e.recordEvent(ctx, &as, session, core.Event{Type: "storage.failed", Data: map[string]any{"reason": reason, "remedy": remedy}})
		})()
	}
	snap, saved := e.snapshotBeside(ctx, task, session, depth, &cfg)
	defer func(began string) {
		// Whoever waited for the turn may go on; the snapshot of what it left
		// makes the session's next one wait before it changes a file (card #499).
		s.turns.release(session.ID, task.ID)
		saved()
		e.endSnapshot(ctx, task, session, snap, began)
		inserted, deleted := snap.Lines()
		cfg.Telemetry.Changed(inserted, deleted, cfg.Agent.Model)
	}(projectWorkdir(task))
	result, err := engine.Run(runCtx, cfg)
	s.shells.DropInbox(session.ID, task.ID) // when the run ended before it took over
	s.snapshots.Over(snap)
	settle()
	e.interruptHooks(ctx, task, session, err != nil && ctx.Err() != nil)
	switch {
	case e.isLost(task.ID): // what became of it, another server says
		e.report(out, "", errLost)
	case err == nil:
		e.finish(ctx, task, session, result, started, hold.take())
		e.notifySpawner(ctx, task, session, "completed", result.Output)
		e.replyFabric(ctx, task, session, "completed", result.Output)
		e.report(out, result.Output, nil)
	case ctx.Err() != nil && depth > 0 && task.Metadata["background"] == "true" && e.stopping():
		// Nobody cancelled it: it reads as one that a restart cut short.
		e.failWith(ctx, task, errors.New(core.InterruptedText(store.InterruptedError, "")), map[string]any{core.EventInterrupted: true})
		e.report(out, "", err)
	case errors.Is(err, runtime.ErrCancelled) || errors.Is(err, context.Canceled) || ctx.Err() != nil:
		now := core.Now()
		task.Error, task.FinishedAt = "cancelled", &now
		e.setState(task, core.TaskRunning)
		e.flushEvents(task.ID)
		_ = e.transition(context.WithoutCancel(ctx), task, core.TaskCancelled)
		e.recordEvent(ctx, task, session, core.Event{
			Type: "task.cancelled", Data: map[string]any{"elapsed_ms": max(0, time.Since(started).Milliseconds())},
		})
		e.releaseAfter(ctx, task)
		e.notifySpawner(ctx, task, session, "cancelled", "")
		e.replyFabric(ctx, task, session, "cancelled", "cancelled")
		e.report(out, "", err)
	default:
		e.fail(ctx, task, err)
		if errors.Is(err, runtime.ErrBudgetExceeded) {
			s.budgetExceeded(task, agent)
		}
		e.notifySpawner(ctx, task, session, "failed", err.Error())
		e.replyFabric(ctx, task, session, "failed", err.Error())
		e.report(out, "", err)
	}
}

// spawnerFor gives a run spawn_session and session_status when the daemon
// allows them (nil otherwise, so neither tool is offered).
func (e *Executor) spawnerFor(task *core.Task, session *core.Session, on config.Switches) runtime.SessionSpawner {
	if !e.srv.spawnEnabled(on) || task.Metadata[agentDefinitionKey] != "" {
		// A spawned session runs with its own permissions, so it would be a
		// way around an agent file's restrictions.
		return nil
	}
	return &spawner{exec: e, task: task, session: session}
}

// report sends the run outcome to a delegating caller, if any.
//
//go:noinline
func (e *Executor) report(out chan<- runOutcome, output string, err error) {
	if out == nil {
		return
	}
	select {
	case out <- runOutcome{output: output, err: err}:
	default:
	}
}

func (e *Executor) finish(ctx context.Context, task *core.Task, session *core.Session, res *runtime.Result, started time.Time, runtimeData map[string]any) {
	now := core.Now()
	e.setState(task, core.TaskRunning)
	task.Result = res.Output
	task.FinishedAt = &now
	e.flushEvents(task.ID)
	if err := e.transition(context.WithoutCancel(ctx), task, core.TaskCompleted); err != nil {
		slog.Warn("complete task", "task_id", task.ID, "err", err)
	}
	// One task.completed, recorded after the state is saved: the runtime's
	// own completion fields (turn, structured_output, ...) are kept, and the
	// executor's totals win where both say the same thing.
	data := map[string]any{}
	for k, v := range runtimeData {
		data[k] = v
	}
	for k, v := range map[string]any{
		"turns":         res.Turns,
		"output":        res.Output,
		"tokens":        res.Usage.Total(),
		"input_tokens":  res.Usage.InputTokens,
		"output_tokens": res.Usage.OutputTokens,
		"cost_usd":      res.Cost,
		"elapsed_ms":    res.Elapsed.Milliseconds(),
	} {
		data[k] = v
	}
	e.recordEvent(ctx, task, session, core.Event{Type: "task.completed", Data: data})
	e.releaseSession(ctx, session)
}

//go:noinline
func (e *Executor) fail(ctx context.Context, task *core.Task, cause error) {
	e.failWith(ctx, task, cause, nil)
}

// failWith is fail with more data for the task.failed event.
func (e *Executor) failWith(ctx context.Context, task *core.Task, cause error, data map[string]any) {
	if e.isLost(task.ID) {
		return
	}
	slog.Warn("task failed", "task_id", task.ID, "err", cause)
	task.Error = cause.Error()
	now := core.Now()
	task.FinishedAt = &now
	// A task that never reached RUNNING (e.g. session creation failed) is
	// still ACCEPTED; both edges are legal.
	e.setState(task, core.TaskRunning)
	if stored, serr := e.srv.Store.GetTask(context.WithoutCancel(ctx), task.ID); serr == nil {
		task.Version = stored.Version
		if stored.State.Terminal() {
			return
		}
		if stored.State == core.TaskAccepted || stored.State == core.TaskCreated {
			e.setState(task, stored.State)
		}
	}
	e.flushEvents(task.ID)
	if err := e.transition(context.WithoutCancel(ctx), task, core.TaskFailed); err != nil {
		slog.Warn("persist failed task", "task_id", task.ID, "err", err)
	}
	ev := core.Event{Type: "task.failed", Data: map[string]any{"error": cause.Error()}}
	maps.Copy(ev.Data, data)
	e.recordEvent(ctx, task, nil, ev)
	e.releaseAfter(ctx, task)
}

// crashed ends a run that panicked, so the daemon and every other run go on.
// Its transcript may lack the last calls, as after a crash of the daemon: the
// next run looks for them (see noteInterrupted).
func (e *Executor) crashed(ctx context.Context, task *core.Task, out chan<- runOutcome, v any) {
	path := e.srv.crashes.Panic("a turn", v, debug.Stack())
	slog.Error("a run panicked", "task_id", task.ID, "reason", crash.Reason(v), "log", path)
	err := errors.New(core.InterruptedText(crash.Sentence("this turn", ""), path))
	e.failWith(ctx, task, err, map[string]any{core.EventInterrupted: true})
	e.mu.Lock()
	delete(e.checked, task.SessionID)
	e.mu.Unlock()
	e.report(out, "", err)
}

func (e *Executor) setState(task *core.Task, state core.TaskState) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	task.State = state
}

func (e *Executor) transition(ctx context.Context, task *core.Task, next core.TaskState) error {
	if _, err := task.State.TransitionTo(next); err != nil {
		return err
	}
	if e.isLost(task.ID) {
		return errLost
	}
	prevVersion := task.Version
	prevState := task.State
	e.setState(task, next)
	if next == core.TaskRunning && task.StartedAt == nil {
		now := core.Now()
		task.StartedAt = &now
	}
	if err := e.srv.Store.CompareAndSwapTask(ctx, task, prevState, prevVersion); err != nil {
		return errs.Errorf("transition %s -> %s: %w", prevState, next, err)
	}
	// The store is authoritative on version; keep the local copy in step.
	task.Version = prevVersion + 1
	if e.onChange != nil {
		e.onChange(api.Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(next)})
	}
	return nil
}

func (e *Executor) recordEvent(ctx context.Context, task *core.Task, session *core.Session, ev core.Event) {
	if e.isLost(task.ID) {
		return
	}
	ev.ID = core.NewID(core.PrefixEvent)
	ev.TaskID = task.ID
	// The store numbers the events. The runtime's own number would leave a gap
	// when a piece of text and an event of the turn come at the same moment.
	ev.Seq = 0
	if session != nil {
		ev.SessionID = session.ID
	}
	if ev.At.IsZero() {
		ev.At = core.Now()
	}
	if e.parts != nil && session != nil {
		e.parts.see(&ev, func() (string, error) { return e.workspace(session) })
	}
	// The notification is published after the write, from the writer's
	// goroutine, with the sequence the store assigned (PRD-030). Capture what
	// it reports now: the task may have moved on by the time it is stored.
	e.stateMu.Lock()
	agentID, state := task.AgentID, string(task.State)
	e.stateMu.Unlock()
	onChange := e.onChange
	notify := func(stored *core.Event) {
		if onChange == nil {
			return
		}
		onChange(api.Notification{Type: "task.changed", TaskID: stored.TaskID, SessionID: stored.SessionID, AgentID: agentID, State: state, Seq: stored.Seq})
		if stored.Type == "session.notice_delivered" {
			// Its task may be over, so no stream of it brings this one.
			onChange(api.Notification{Type: "session.notice", TaskID: stored.TaskID, SessionID: stored.SessionID, Seq: stored.Seq})
		}
	}
	// Best effort: events must never fail the run. The run's own context may
	// end before the write; persistence outlives it.
	if e.events == nil { // an Executor built without NewExecutor
		if err := e.srv.Store.AppendEvent(context.WithoutCancel(ctx), &ev); err == nil {
			notify(&ev)
		}
		return
	}
	e.events.Record(context.WithoutCancel(ctx), &ev, notify)
}

// flushEvents stores what a task has queued before its state changes, so a
// client that sees the new state can fetch every event that describes it.
func (e *Executor) flushEvents(taskID string) {
	if e.events == nil {
		return
	}
	if err := e.events.FlushTask(taskID); err != nil {
		slog.Warn("flush events", "task_id", taskID, "err", err)
	}
}

func (e *Executor) approvalGate(task *core.Task) runtime.ApprovalGate {
	policy := task.Execution.ApprovalPolicy
	if policy == "" || policy == core.ApprovalNever || task.Metadata[NoApprovalQueueKey] == "true" {
		return nil
	}
	return func(ctx context.Context, t *core.Task, action, detail string) error {
		apr := &core.Approval{
			ID:          core.NewID(core.PrefixApproval),
			TaskID:      t.ID,
			Action:      action,
			Detail:      detail,
			State:       core.ApprovalPending,
			RequestedAt: core.Now(),
		}
		if err := e.srv.Store.CreateApproval(context.WithoutCancel(ctx), apr); err != nil {
			return errs.Errorf("record approval: %w", err)
		}
		// In autonomous/server mode the gate is async: the request is recorded and
		// the operator decides through the API. For synchronous policies, block
		// until decided or the context ends.
		e.srv.turns.releaseFor(ctx, t)
		return waitForDecision(ctx, e.srv.Store, apr.ID)
	}
}

func waitForDecision(ctx context.Context, st store.Store, id string) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			a, err := st.GetApproval(ctx, id)
			if err != nil {
				return err
			}
			switch a.State {
			case core.ApprovalApproved:
				return nil
			case core.ApprovalDenied, core.ApprovalExpired:
				return runtime.ErrApprovalDenied
			}
		}
	}
}

func (e *Executor) ensureSession(ctx context.Context, task *core.Task, agent *core.Agent) (*core.Session, error) {
	if task.SessionID != "" {
		if s, err := e.srv.Store.GetSession(ctx, task.SessionID); err == nil {
			// Its inbox closed with the last turn; the lease this turn holds
			// sends envelopes there again.
			if in := e.srv.inbox; in != nil {
				in.onRegistration(s, true)
			}
			// A session left stopped by a prior turn becomes live again when
			// the conversation continues; its workspace and transcript are
			// reused.
			if s.Status == core.SessionStopped || s.Status == core.SessionIdle {
				s.Status = core.SessionRunning
				s.UpdatedAt = core.Now()
				if uerr := e.srv.Store.UpdateSession(context.WithoutCancel(ctx), s, s.Version); uerr != nil {
					slog.Warn("reactivate session", "session_id", s.ID, "err", uerr)
				}
			}
			return s, nil
		}
	}
	now := core.Now()
	id := core.NewID(core.PrefixSession)
	if task.SessionID != "" && task.Metadata["new_session_id"] == "true" && (validSessionID(task.SessionID) || task.Metadata[teammateKey] != "") {
		id = task.SessionID // Claude Code's --session-id: the caller's UUID
	}
	sess := &core.Session{
		ID:        id,
		AgentID:   agent.ID,
		MachineID: e.srv.Config.MachineID,
		Runtime:   core.RuntimeFreehand,
		Model:     agent.Model,
		Provider:  agent.Provider,
		Status:    core.SessionRunning,
		Endpoint:  core.Endpoint{Transport: e.srv.Config.Transport, Subject: core.SubjectFor("")},
		Resources: core.Resources{
			MaxTokens:  task.Execution.MaxTokens,
			MaxRuntime: task.Execution.MaxRuntimeSec,
			MaxCost:    task.Execution.MaxBudgetUSD,
			StartedAt:  now,
		},
		Capabilities: agent.Capabilities,
		LeaseExpiry:  now.Add(e.srv.Config.LeaseTTL),
		HeartbeatAt:  now,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
		Restricted:   restricted(task),
	}
	sess.Endpoint.Subject = core.SubjectFor(sess.ID)
	if err := e.srv.Store.CreateSession(ctx, sess); err != nil {
		return nil, errs.Errorf("create session: %w", err)
	}
	e.stampAgentOwner(ctx, agent, sess.ID)
	if e.onChange != nil {
		e.onChange(api.Notification{Type: "session.changed", SessionID: sess.ID, AgentID: sess.AgentID})
	}
	if e.srv.Fabric != nil {
		if err := e.srv.Fabric.Registry().Register(ctx, sess, e.srv.Config.LeaseTTL); err != nil {
			slog.Warn("register session", "session_id", sess.ID, "err", err)
		}
	}
	task.SessionID = sess.ID
	prevVersion := task.Version
	task.Version = prevVersion + 1
	if err := e.srv.Store.UpdateTask(ctx, task, prevVersion); err != nil {
		task.Version = prevVersion // not saved: a cancelled task still has to be
		return nil, errs.Errorf("attach session: %w", err)
	}
	return sess, nil
}

// stampAgentOwner records the session that owns a session-scoped auto agent
// (a subagent's or spawned one's), so purging that session can delete the
// agent once nothing references it (PRD-035). CLI agents are shared across
// runs and stay unowned.
func (e *Executor) stampAgentOwner(ctx context.Context, agent *core.Agent, sessionID string) {
	if agent == nil || sessionID == "" || agent.Labels["auto"] != "true" || agent.Labels["auto_kind"] == "cli" {
		return
	}
	cur, err := e.srv.Store.GetAgent(ctx, agent.ID)
	if err != nil || cur.Labels["created_by"] != "" {
		return
	}
	labels := make(map[string]string, len(cur.Labels)+1)
	for k, v := range cur.Labels {
		labels[k] = v
	}
	labels["created_by"] = sessionID
	cur.Labels = labels
	if err := e.srv.Store.UpdateAgent(ctx, cur, cur.Version); err != nil {
		slog.Debug("record agent owner", "agent_id", agent.ID, "session_id", sessionID, "err", err)
	}
}

// releaseAfter is releaseSession after a turn that failed or was cancelled,
// unless another turn of the session goes on.
func (e *Executor) releaseAfter(ctx context.Context, task *core.Task) {
	if task.SessionID == "" {
		return
	}
	tasks, err := e.srv.Store.ListTasks(context.WithoutCancel(ctx), store.TaskFilter{SessionID: task.SessionID, NoTexts: true})
	for _, t := range tasks {
		if t.ID != task.ID && !t.State.Terminal() {
			return
		}
	}
	if err == nil {
		e.releaseSession(ctx, &core.Session{ID: task.SessionID})
	}
}

func (e *Executor) releaseSession(ctx context.Context, sess *core.Session) {
	if sess == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if e.srv.Fabric != nil {
		_ = e.srv.Fabric.Registry().Unregister(ctx, sess.ID)
	}
}

// onlyTask reports whether the session has had no task but this and others
// of runs that keep nothing: one that has is a conversation from before this
// run, never the run's to delete.
func (e *Executor) onlyTask(ctx context.Context, sessionID, taskID string) bool {
	tasks, err := e.srv.Store.ListTasks(context.WithoutCancel(ctx), store.TaskFilter{SessionID: sessionID, NoTexts: true})
	if err != nil {
		slog.Warn("no session persistence: session kept", "session_id", sessionID, "err", err)
		return false
	}
	for _, t := range tasks {
		if t.ID != taskID && t.Metadata["no_session_persistence"] != "true" {
			return false
		}
	}
	return true
}

// forgetSession deletes a session record and its folder (transcript,
// scratch workspace, memory), so it can't be listed or resumed. Its running
// shells are stopped first: nothing could address them afterwards.
func (e *Executor) forgetSession(ctx context.Context, sess *core.Session) {
	ctx = context.WithoutCancel(ctx)
	e.endMonitors(sess.ID, nil)
	if e.srv.shells != nil && sess.ID != "" { // List("") is every session's
		for _, sh := range e.srv.shells.List(sess.ID) {
			if sh.State == runtime.ShellRunning {
				e.srv.shells.Kill(sh.ID)
			}
		}
	}
	if err := e.srv.Store.DeleteSession(ctx, sess.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Warn("forget session", "session_id", sess.ID, "err", err)
	}
	e.srv.snapshots.Forget(ctx, sess.ID)
	if root, err := e.srv.DataDir(); err == nil && sess.ID != "" {
		_ = disk.RemoveFolder(filepath.Join(root, "sessions", sess.ID))
	}
}

func (e *Executor) workspace(sess *core.Session) (string, error) {
	root, err := e.srv.DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "sessions", sess.ID)
	for _, sub := range []string{"workspace", "memory", "artifact"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return "", errs.Errorf("the conversation has no folder: %w", disk.Explain(err))
		}
	}
	return dir, nil
}

// reportUnenforced records one sandbox.unenforced event when the agent itself
// sets limits its executor does not enforce. It never fails a run.
func (e *Executor) reportUnenforced(ctx context.Context, task *core.Task, session *core.Session, agent *core.Agent) {
	name := firstNonEmpty(agent.Sandbox.Executor, e.srv.Config.Executor)
	limits := sandbox.UnenforcedForAgent(name, agent.Sandbox)
	if len(limits) == 0 {
		return
	}
	e.recordEvent(ctx, task, session, core.Event{Type: "sandbox.unenforced", Data: map[string]any{
		"executor": firstNonEmpty(name, "local"), "limits": limits,
	}})
}

// executorFor builds the executor for a run rooted at workdir and returns the
// network value in force. With the settings' sandbox on, local commands are
// confined or the run does not start; chosenIn are the folders whose /sandbox
// counts; the permission mode, --bare and
// --setting-sources do not change that. ask answers for hosts that the
// settings do not name, and for paths that they close.
func (e *Executor) executorFor(ctx context.Context, agent *core.Agent, workdir string, mode core.PermissionMode, extraDirs, chosenIn []string, flag *config.Settings, ask asked, restricted bool) (sandbox.Executor, bool, error) {
	sb := agent.Sandbox
	policy := sandboxPolicyFor(agent, workdir, mode)
	policy.Network = policy.Network || e.srv.Config.SandboxNet
	if flag != nil && flag.SandboxNetwork != nil && !*flag.SandboxNetwork {
		policy.Network = false
	}
	policy.SecretEnv = e.srv.Config.SecretEnv()
	if flag != nil {
		policy.Env = flag.Env
	}
	policy.CPULimit = firstNonEmpty(sb.CPULimit, e.srv.Config.SandboxCPUs)
	policy.MemoryLimit = firstNonEmpty(sb.MemoryLimit, e.srv.Config.SandboxMemory)
	name := firstNonEmpty(sb.Executor, e.srv.Config.Executor)
	switch name {
	case "docker":
		if restricted {
			_, network, err := config.RestrictedSandbox(flag)
			if err != nil {
				return nil, false, err
			}
			policy.Network = network
		}
		ex, err := sandbox.NewDocker(policy)
		return ex, policy.Network, err
	case "none":
		if restricted {
			return nil, false, errors.New("nothing was run: --restricted lets bash run only in the command sandbox, and the executor is none")
		}
		return sandbox.NewNoop(), policy.Network, nil
	}
	if restricted {
		return e.restrictedExecutor(ctx, policy, extraDirs, flag)
	}
	st, err := config.SandboxSettingIn(chosenIn, flag)
	if err != nil {
		return nil, false, err
	}
	if !st.On() {
		return sandbox.NewLocal(policy), policy.Network, nil
	}
	if err := st.Close(ask.dir, ask.paths, flag); err != nil {
		return nil, false, err
	}
	unconfined := policy
	network := e.sandboxNetwork(agent, flag, st)
	policy.Network, policy.Hosts = network, sandboxHosts(st, network, flag, ask.host)
	if policy.Hosts != nil {
		policy.Network = false // not as a whole
	}
	policy.Replaced = ask.lost
	dataDir, err := e.srv.DataDir()
	if err != nil {
		return nil, false, err
	}
	ex, err := ConfinedExecutor(ctx, st, policy, extraDirs, dataDir, e.srv.sandboxProber)
	if errors.Is(err, sandbox.ErrMissing) && st.MayBeMissing() {
		if problem := sandbox.Unconfined + sandbox.Reason(err) + ". To have them refused instead, set sandbox.failIfUnavailable"; ask.open != nil {
			ask.open(problem)
		} else {
			slog.Warn(problem)
		}
		return sandbox.NewLocal(unconfined), unconfined.Network, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ask.open != nil {
		ask.open("")
	}
	return ex, network, nil
}

// checkpointAdapter saves runtime checkpoints into the store.
type checkpointAdapter struct{ st store.Store }

func (c *checkpointAdapter) Save(ctx context.Context, cp *core.Checkpoint) error {
	return c.st.PutCheckpoint(ctx, cp)
}

func (c *checkpointAdapter) Latest(ctx context.Context, sessionID string) (*core.Checkpoint, error) {
	return c.st.LatestCheckpoint(ctx, sessionID)
}

// effectiveModel is the model and provider a session runs on: the session's
// own stored choice when set (PATCH /v1/sessions/{id} from /model), else its
// agent's.
func effectiveModel(sess *core.Session, agent *core.Agent) (modelID, provider string) {
	if agent != nil {
		modelID, provider = agent.Model, agent.Provider
	}
	if sess != nil {
		if sess.Model != "" {
			modelID = sess.Model
		}
		if sess.Provider != "" {
			provider = sess.Provider
		}
	}
	return modelID, provider
}

//go:noinline
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ensure json is referenced (events may carry arbitrary payloads).
var _ = json.Marshal

// Active is the number of tasks currently running.
func (e *Executor) Active() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.inflight)
}

// CompactSession summarises a session's transcript with the session agent's
// provider and model, so the next turn starts from the summary. The caller
// ensures no task is running in the session.
func (e *Executor) CompactSession(ctx context.Context, sessionID string, in *api.CompactRequest) (*runtime.CompactResult, error) {
	s := e.srv
	session, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	agent, err := s.Store.GetAgent(ctx, session.AgentID)
	if err != nil {
		return nil, err
	}
	modelName, providerName := effectiveModel(session, agent)
	modelName, _ = s.runModel(ctx, providerName, modelName, nil)
	provider, err := s.providerFor(providerName)
	if err != nil {
		return nil, err
	}
	ws, err := e.workspace(session)
	if err != nil {
		return nil, err
	}
	// Compare with the event log while the transcript still has its calls.
	e.noteInterrupted(ctx, session, "")
	tr, err := s.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
	if err != nil {
		return nil, err
	}
	at := 0
	if in.Part != "" {
		if at, err = partAt(tr, in); err != nil {
			return nil, err
		}
	}
	complete, cost := s.pricedCall(ctx, provider, providerName, modelName, session.ID)
	last, err := e.asOpened(ctx, session, newestTopLevelTask(ctx, s.Store, session.ID))
	if err != nil {
		return nil, err
	}
	flag := taskFlag(last)
	run, req, err := e.sessionHooks(ctx, session, last)
	if err != nil {
		return nil, err
	}
	var said []string
	counted, began := s.outside(session.ID, last), time.Now()
	res, err := runtime.CompactWith(model.WithSessionID(telemetry.For(ctx, "compact"), conversationID(ctx, s.Store, session.ID, nil)), complete, modelName, tr, runtime.CompactOptions{
		Trigger:           runtime.CompactManual,
		Instructions:      in.Instructions,
		Part:              in.Part,
		At:                at,
		Memory:            s.instructionFiles(ctx, last),
		Running:           s.shells.StillRunning(session.ID),
		Folder:            projectWorkdir(last),
		KeepTokens:        config.CompactKeepTokens(flag),
		AutoCompactTokens: config.CompactAt(config.AutoCompactWindow(modelName, flag), s.providers.contextWindow(ctx, providerName, modelName)),
		Hooks:             &runtime.CompactHooks{Hooks: run, Request: req, Emit: hookMessages(&said), WS: &runtime.Workspace{Memory: filepath.Join(ws, "memory")}},
	})
	if err != nil {
		counted.Compacted(false, true, time.Since(began), 0, 0)
		var failed *runtime.CompactError
		if errors.As(err, &failed) {
			failed.Usage.CostUSD = cost()
		}
		return nil, err
	}
	counted.Compacted(false, false, time.Since(began), res.TokensBefore, res.TokensAfter)
	res.CostUSD, res.HookMessages = cost(), said
	return res, nil
}

// CheckGoal judges a /goal condition against the session's transcript with
// the session agent's model.
func (e *Executor) CheckGoal(ctx context.Context, sessionID, goal string) (*runtime.GoalCheck, error) {
	s := e.srv
	session, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	agent, err := s.Store.GetAgent(ctx, session.AgentID)
	if err != nil {
		return nil, err
	}
	modelName, providerName := effectiveModel(session, agent)
	modelName, _ = s.runModel(ctx, providerName, modelName, nil)
	provider, err := s.providerFor(providerName)
	if err != nil {
		return nil, err
	}
	ws, err := e.workspace(session)
	if err != nil {
		return nil, err
	}
	tr, err := s.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
	if err != nil {
		return nil, err
	}
	complete, cost := s.pricedCall(ctx, provider, providerName, modelName, session.ID)
	res, err := runtime.CheckGoal(model.WithSessionID(ctx, conversationID(ctx, s.Store, session.ID, nil)), complete, modelName, tr, goal)
	if model.Passes(model.Failure(err)) {
		return nil, api.NewError(http.StatusBadGateway, core.CodeProviderAway, err.Error())
	}
	if err != nil {
		return nil, err
	}
	res.CostUSD = cost()
	return res, nil
}

// promptCachePolicy reads the caching settings for one run; the runtime adds
// the session id as the cache key.
func promptCachePolicy(flag *config.Settings) model.PromptCache {
	disabled, ttl := config.PromptCachePolicy(flag)
	return model.PromptCache{Disabled: disabled, TTL: ttl}
}

// eventSink records a run's events on its task and, for a delegated run,
// also hands them to the parent's observer (see childProgress). The observer
// is taken from ctx once, so a grandchild reports to its own parent only.
// completionHold keeps the runtime's task.completed event until the executor
// has saved the COMPLETED state. Recorded at once, it reached clients while
// the stored task was still RUNNING, and the result they then asked for was
// refused with 409 "task is not finished".
type completionHold struct {
	mu   sync.Mutex
	data map[string]any
}

func (h *completionHold) put(data map[string]any) {
	h.mu.Lock()
	h.data = data
	h.mu.Unlock()
}

func (h *completionHold) take() map[string]any {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.data
	h.data = nil
	return d
}

func (e *Executor) eventSink(ctx context.Context, task *core.Task, session *core.Session, hold *completionHold) func(core.Event) {
	observe := childObserverFrom(ctx)
	return func(ev core.Event) {
		if ev.Type == "task.completed" && hold != nil {
			hold.put(ev.Data) // finish records it, after the state is saved
		} else {
			e.recordEvent(ctx, task, session, ev)
		}
		if ev.Type == "tool.start" && ev.Data["tool"] != "send_message" {
			e.exchanges.worked(session.ID)
		}
		if typed, _ := ev.Data["typed_ids"].([]string); ev.Type == "user.message" && len(typed) > 0 {
			e.exchanges.over(session.ID) // the person wrote while the turn runs
		}
		if ev.Type == "instructions.imports" {
			files, _ := ev.Data["files"].([]map[string]any)
			for _, f := range files {
				if f["not_loaded"] == memory.ImportOutside {
					slog.Warn("instruction import left out: nobody has agreed to files from outside the folder; run onlybash trust there",
						"task_id", task.ID, "import", f["named"], "in", f["from"])
				}
			}
		}
		if observe != nil {
			observe(ev)
		}
	}
}

// InteractiveKey is the task metadata a client sets ("true") when a person
// is watching and can answer the agent's questions.
const InteractiveKey = "interactive"

// PromptUserKey marks a delegated child of an interactive conversation
// ("true"): it gets no ask_user_question tool, but its permission prompts go
// to the person, who sees them in the TUI (its subagent poll), instead of
// waiting in an approval queue nobody watches.
const PromptUserKey = "prompt_user"

// NoApprovalQueueKey marks a task whose client never decides queued
// approvals ("true"; the onlybash TUI and print mode set it, and children
// inherit it). Its runs get no approval gate: what needs permission is asked
// of the person when someone can be asked, and refused with the reason
// otherwise, instead of waiting in a queue until the run's time limit.
const NoApprovalQueueKey = "no_approval_queue"

// askUser gives a run the ask_user_question tool when someone can answer:
// an interactive client's own task, never a delegated child (as in Claude
// Code, subagents cannot ask). The question is recorded as an approval of
// kind "question", the task waits in WAITING_FOR_APPROVAL, and the client
// answers through POST /v1/approvals/{id}/answer (or declines with the
// "denied" decision).
func (e *Executor) askUser(task *core.Task, session *core.Session, depth int) runtime.AskFunc {
	if task.Metadata[forkKey] != "" && task.Metadata[PromptUserKey] == "true" {
		return e.questionAsker(task, session) // it has the conversation's tools
	}
	if depth > 0 || task.Metadata[InteractiveKey] != "true" && task.Metadata[core.MetaPromptHost] != "true" {
		return nil
	}
	return e.questionAsker(task, session)
}

// permissionAsk is how a delegated child of an interactive conversation asks
// the person for a permission (see PromptUserKey). The question is recorded
// on the child's own task, where the TUI finds it. A message to the child runs
// as a task of its own at depth 0.
func (e *Executor) permissionAsk(task *core.Task, session *core.Session, depth int) runtime.AskFunc {
	if depth == 0 && task.Metadata["delegated"] != "true" || task.Metadata[PromptUserKey] != "true" {
		return nil
	}
	return e.questionAsker(task, session)
}

// questionAsker records questions as an approval on task, marks it waiting,
// and blocks until they are answered or declined.
func (e *Executor) questionAsker(task *core.Task, session *core.Session) runtime.AskFunc {
	return func(ctx context.Context, questions []core.Question) (map[string]string, error) {
		questions[0].ToolUseID = runtime.CallID(ctx)
		apr := &core.Approval{
			ID:          core.NewID(core.PrefixApproval),
			TaskID:      task.ID,
			Action:      firstNonEmpty(questions[0].Action, "ask_user_question"),
			Detail:      questions[0].Question,
			Kind:        core.ApprovalKindQuestion,
			Questions:   questions,
			State:       core.ApprovalPending,
			RequestedAt: core.Now(),
		}
		if session != nil {
			apr.SessionID = session.ID
		}
		if err := e.srv.Store.CreateApproval(context.WithoutCancel(ctx), apr); err != nil {
			return nil, errs.Errorf("record question: %w", err)
		}
		if err := e.transition(context.WithoutCancel(ctx), task, core.TaskWaitingApproval); err != nil {
			slog.Warn("question: mark waiting", "task_id", task.ID, "err", err)
		}
		defer func() {
			if task.State == core.TaskWaitingApproval {
				if err := e.transition(context.WithoutCancel(ctx), task, core.TaskRunning); err != nil {
					slog.Warn("question: resume", "task_id", task.ID, "err", err)
				}
			}
		}()
		e.srv.turns.releaseFor(ctx, task)
		e.recordEvent(ctx, task, session, core.Event{Type: "question.asked", Data: map[string]any{
			"approval_id": apr.ID, "questions": questions,
		}})
		answers, err := waitForAnswers(ctx, e.srv.Store, e.srv.modes, apr.ID, time.Duration(questions[0].TimeoutSeconds)*time.Second)
		data := map[string]any{"approval_id": apr.ID}
		switch {
		case err == nil:
			data["answers"] = answers
		case errors.Is(err, runtime.ErrDeclined):
			data["declined"] = true
		case errors.Is(err, runtime.ErrNoAnswer):
			data["expired"] = true // closes the dialog where it is open
		case ctx.Err() != nil && questions[0].Kind == core.QuestionServer:
			// The server's call ended, and the question with it.
			ctx = context.WithoutCancel(ctx)
			_ = e.srv.Store.DecideApproval(ctx, apr.ID, core.ApprovalExpired, "withdrawn", core.Now())
			data["withdrawn"] = true
		default:
			return nil, err
		}
		e.recordEvent(ctx, task, session, core.Event{Type: "question.answered", Data: data})
		return answers, err
	}
}

// waitForAnswers polls a question approval until it is answered or declined,
// or, with a limit that nobody lifted (Modes.HoldQuestion), until that ends.
func waitForAnswers(ctx context.Context, st store.Store, modes *runtime.Modes, id string, limit time.Duration) (map[string]string, error) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var expired <-chan time.Time
	if limit > 0 {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		defer modes.QuestionHeld(id, true)
		expired = timer.C
	}
	for {
		select {
		case <-expired:
			if modes.QuestionHeld(id, false) {
				continue // the channel fires once: no limit from here on
			}
			a, err := st.GetApproval(ctx, id)
			if err != nil {
				return nil, err
			}
			if a.State != core.ApprovalPending {
				continue // answered at the last moment
			}
			if err := st.DecideApproval(ctx, id, core.ApprovalExpired, "timeout", core.Now()); errors.Is(err, store.ErrConflict) {
				continue // answered at the last moment
			} else if err != nil {
				return nil, err
			}
			return nil, runtime.ErrNoAnswer
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			a, err := st.GetApproval(ctx, id)
			if err != nil {
				return nil, err
			}
			switch a.State {
			case core.ApprovalApproved:
				return a.Answers, nil
			case core.ApprovalDenied, core.ApprovalExpired:
				return nil, runtime.ErrDeclined
			}
		}
	}
}

// permissionRules are the settings' rules p, each deny rule with its file.
func permissionRules(task *core.Task, p *config.PermissionSettings) *runtime.PermissionRules {
	if len(p.Allow)+len(p.Ask)+len(p.Deny) == 0 {
		return nil
	}
	rules := &runtime.PermissionRules{Allow: p.Allow, Ask: p.Ask, Deny: p.Deny}
	if len(p.Deny) > 0 {
		rules.Source, rules.Project = map[string]string{}, map[string]bool{}
		for _, r := range config.PermissionRules(settingsDir(task), settingSources(task), taskFlag(task)) {
			if r.List != "deny" {
				continue
			}
			ofProject := r.Scope == config.ScopeProject || r.Scope == config.ScopeLocal
			if from := rules.Source[r.Rule]; from == "" || rules.Project[r.Rule] && !ofProject {
				rules.Source[r.Rule], rules.Project[r.Rule] = r.Path, ofProject
			}
		}
	}
	return rules
}

// taskPermissionSettings reads the permission settings for the task's own
// settings folder (see settingsDir; not the daemon's working directory), limited to the
// sources in metadata setting_sources (--setting-sources). A run reads them
// once, when it starts, so an edit applies from the next turn. Managed
// settings always apply; with --bare they are the only ones. An error means
// that rules are missing, and then the run may not start.
func taskPermissionSettings(task *core.Task) (*config.PermissionSettings, error) {
	if task == nil {
		task = &core.Task{}
	}
	flag, err := config.ParseTaskFlag(task.Metadata[flagKey], false)
	if err != nil {
		return nil, errs.Errorf("nothing was run: %w", err)
	}
	p, err := config.ReadTaskPermissions(settingsDir(task), ruleSources(task), flag)
	if err != nil {
		return nil, errs.Errorf("nothing was run, because the permission rules of a settings file cannot be read: %w. "+
			"Correct the file, then try again; `onlybash config check` in the project's folder shows what is wrong", err)
	}
	return p, nil
}

// ruleSources are the settings files whose permission rules apply to a task
// besides the managed ones.
//
//go:noinline
func ruleSources(task *core.Task) []string {
	if task.Metadata["bare"] == "true" {
		return []string{"none"}
	}
	return settingSources(task)
}

// taskSwitches reads the switches for a task, from the settings files its
// permission rules come from (see config.ReadSwitches).
func taskSwitches(task *core.Task) (config.Switches, error) {
	return config.ReadSwitches(settingsDir(task), ruleSources(task), taskFlag(task))
}

// reportSwitches says once in a session that the switches are off because a
// settings file cannot be read.
func (e *Executor) reportSwitches(ctx context.Context, task *core.Task, session *core.Session) {
	e.reportSettings(ctx, task, session, session.ID, config.SwitchProblem())
}

// reportSettings says a problem with the settings, once while it lasts; key
// names the kind of problem in this session.
func (e *Executor) reportSettings(ctx context.Context, task *core.Task, session *core.Session, key, problem string) {
	e.mu.Lock()
	news := problem != e.toldSwitches[key]
	if problem == "" {
		delete(e.toldSwitches, key)
	} else {
		e.toldSwitches[key] = problem
	}
	e.mu.Unlock()
	if problem != "" && news {
		e.srv.Logger.Warn(problem, "task_id", task.ID)
		e.recordEvent(ctx, task, session, core.Event{Type: "settings.switches_off", Data: map[string]any{"message": problem}})
	}
}

// settingsWatch tells a run, once each time, that a settings file can no
// longer be read: often it was the agent's own edit, and the next turn would
// not start.
func settingsWatch(task *core.Task) func() string {
	dir, sources, flag := settingsDir(task), ruleSources(task), taskFlag(task)
	var mu sync.Mutex
	last := ""
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		err := config.CheckTaskPermissions(dir, sources, flag)
		if err != nil && err.Error() == last {
			return ""
		}
		if err != nil { // not just being saved?
			_, err = config.ReadTaskPermissions(dir, sources, flag)
		}
		if err == nil {
			last = ""
			return ""
		}
		last = err.Error()
		return last + ". This turn keeps the permission rules it started with, but no new turn or subagent can start until the file is correct. If you changed it, correct it now."
	}
}

// taskPermissionRules adds a task's own rules (Claude Code's --allowedTools
// and --disallowedTools, sent as the metadata allowed_tools and
// disallowed_tools, one rule per line) to the settings' rules p.
func taskPermissionRules(task *core.Task, p *config.PermissionSettings) *runtime.PermissionRules {
	rules := permissionRules(task, p)
	lines := func(key string) []string {
		var out []string
		for _, l := range strings.Split(task.Metadata[key], "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	allow, deny := lines("allowed_tools"), lines("disallowed_tools")
	if p != nil && p.ManagedRulesOnly {
		allow = nil
	}
	if len(allow) == 0 && len(deny) == 0 {
		return rules
	}
	merged := &runtime.PermissionRules{}
	if rules != nil {
		merged.Allow = append(merged.Allow, rules.Allow...)
		merged.Ask = append(merged.Ask, rules.Ask...)
		merged.Deny = append(merged.Deny, rules.Deny...)
	}
	merged.Allow = append(merged.Allow, allow...)
	merged.Source = map[string]string{}
	if rules != nil {
		maps.Copy(merged.Source, rules.Source)
		merged.Project = rules.Project
	}
	source := func(rule, where string) {
		if merged.Source[rule] == "" {
			merged.Source[rule] = where
		}
	}
	agents := map[string]bool{}
	for _, l := range lines(disallowedFromKey) {
		if path, rule, ok := strings.Cut(l, "\t"); ok {
			agents[rule] = true
			source(rule, "the agent file "+path)
		}
	}
	// An agent file's rules stay whole, whatever the person carves out.
	own := slices.DeleteFunc(slices.Clone(deny), func(rule string) bool { return agents[rule] })
	theirs := slices.DeleteFunc(slices.Clone(deny), func(rule string) bool { return !agents[rule] })
	merged.Deny = append(append(merged.Deny, config.CarveOut(own)...), theirs...)
	for _, rule := range deny {
		source(rule, "this conversation's own rules (--disallowedTools)")
	}
	return merged
}

// applyPermissionSettings sets a run's default permission mode and the
// modes settings forbid (permissions.defaultMode, disableBypassPermissionsMode,
// disableAutoMode).
func applyPermissionSettings(cfg *runtime.Config, p *config.PermissionSettings) {
	if m, ok := core.ParsePermissionMode(p.DefaultMode); ok && m != "" {
		cfg.DefaultPermission = m
	}
	cfg.NoBypass = p.DisableBypassPermissionsMode == "disable"
	cfg.NoAuto = p.DisableAutoMode == "disable"
	cfg.BlockReads, cfg.BlockWrites = p.BlockReads, p.BlockWrites
	cfg.HooksLocked = config.PluginOnly(config.LockHooks)
	if cfg.ManagedRulesOnly = p.ManagedRulesOnly; p.ManagedRulesOnly {
		cfg.RuleStore = nil // it would not count
	}
	if p.DenyInsteadOfPrompting {
		refusePrompts(cfg, "the settings (permissions.denyInsteadOfPrompting) refuse")
	}
}

// refusePrompts makes a run wait for no answer: no questions, no plan
// approval, and the approval queue refuses. who says what wants it so.
func refusePrompts(cfg *runtime.Config, who string) {
	cfg.NoPrompts, cfg.Ask, cfg.PermissionAsk = true, nil, nil
	if cfg.Approvals != nil {
		cfg.Approvals = func(context.Context, *core.Task, string, string) error {
			return errors.New("it needs approval, and " + who + " instead of asking")
		}
	}
}

// validSessionID accepts a caller-chosen session id: a canonical UUID, so it
// is safe as a folder name and cannot pose as another kind of id.
func validSessionID(id string) bool {
	return uuidRE.MatchString(id)
}

var uuidRE = lazyregexp.New(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// namesWebTool reports whether a --tools list names a web tool.
func namesWebTool(spec string) bool {
	for _, n := range strings.FieldsFunc(spec, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' }) {
		switch strings.ToLower(n) {
		case "webfetch", "websearch", "web_fetch", "web_search":
			return true
		}
	}
	return false
}
