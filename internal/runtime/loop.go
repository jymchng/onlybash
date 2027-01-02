package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
)

// checkpointEvery is how many turns pass between routine checkpoints. A tool
// error forces a checkpoint regardless.
const checkpointEvery = 5

// EngineImpl is the Freehand execution loop. One engine may be reused for
// successive runs; Pause, Resume and Cancel apply to the run in progress and
// are safe to call concurrently.
type EngineImpl struct {
	maxToolOutput    int
	temperature      float64
	maxTokensPerTurn int
	fileTools        bool
	delegator        Delegator

	pauseMu  sync.Mutex
	paused   bool
	resumeCh chan struct{}

	cancel    atomic.Bool
	runMu     sync.Mutex
	runCancel context.CancelFunc
	runSerial sync.Mutex
	seq       atomic.Int64
}

// Pause asks the loop to wait before starting the next turn. Pausing before a
// run starts holds its first turn until Resume.
func (e *EngineImpl) Pause() {
	e.pauseMu.Lock()
	defer e.pauseMu.Unlock()
	if !e.paused {
		e.paused = true
		e.resumeCh = make(chan struct{})
	}
}

// NewEngine constructs an Engine. Options that are unset receive safe
// defaults: 64 KiB tool output, temperature 0.7 and 8192 completion tokens.
// Use SetDelegator (or WrapDelegator) to enable the task tool.
func NewEngine(opts Options) *EngineImpl {
	e := &EngineImpl{
		maxToolOutput:    opts.MaxToolOutputBytes,
		temperature:      opts.Temperature,
		maxTokensPerTurn: opts.MaxTokensPerTurn,
		fileTools:        opts.FileTools,
	}
	if e.maxToolOutput <= 0 {
		e.maxToolOutput = 64 * 1024
	}
	if e.temperature <= 0 {
		e.temperature = 0.7
	}
	if e.maxTokensPerTurn <= 0 {
		e.maxTokensPerTurn = 8192
	}
	return e
}

// SetDelegator installs the delegator used by the task tool. Passing nil
// unregisters the tool.
func (e *EngineImpl) SetDelegator(d Delegator) { e.delegator = d }

var _ Engine = (*EngineImpl)(nil)

// Resume clears a pause and wakes a waiting loop.
func (e *EngineImpl) Resume() {
	e.pauseMu.Lock()
	defer e.pauseMu.Unlock()
	if e.paused {
		e.paused = false
		if e.resumeCh != nil {
			close(e.resumeCh)
			e.resumeCh = nil
		}
	}
}

// Cancel stops the run at the next safe point. It also unblocks a paused loop
// and cancels in-flight model and tool calls.
func (e *EngineImpl) Cancel() {
	e.cancel.Store(true)
	e.pauseMu.Lock()
	e.paused = false
	if e.resumeCh != nil {
		close(e.resumeCh)
		e.resumeCh = nil
	}
	e.pauseMu.Unlock()
	e.runMu.Lock()
	cf := e.runCancel
	e.runMu.Unlock()
	if cf != nil {
		cf()
	}
}

func (e *EngineImpl) setRunCancel(cf context.CancelFunc) {
	e.runMu.Lock()
	e.runCancel = cf
	e.runMu.Unlock()
}

func (e *EngineImpl) waitIfPaused(ctx context.Context) error {
	for {
		e.pauseMu.Lock()
		if !e.paused {
			e.pauseMu.Unlock()
			if e.cancel.Load() {
				return ErrCancelled
			}
			return nil
		}
		ch := e.resumeCh
		e.pauseMu.Unlock()
		if e.cancel.Load() {
			return ErrCancelled
		}
		select {
		case <-ch:
		case <-ctx.Done():
			if e.cancel.Load() {
				return ErrCancelled
			}
			return ctx.Err()
		}
	}
}

// runState holds per-run collaborators so the engine itself stays stateless.
type runState struct {
	// moved: what belongs to the person goes into the first message, as
	// first has it (moved_sections.go).
	moved bool
	first string
	// goal is the goal of an onlybash -p run (goal_run.go).
	goal runGoal
	// endedByTool names the turn tool whose success ended the run.
	endedByTool string
	// stopReason is why the model's last reply ended.
	stopReason string
	// deferred is the call that a hook put off (defer.go).
	deferred *deferredCall
	// sent is the last request that was answered (aside.go).
	sent sentRequest
	// firstReply is how long the first reply took, 0 before it.
	firstReply time.Duration
	// earlier are the answers after which background work that ended had the
	// run go on.
	earlier   []string
	due       []string             // answers that go to the parent with the last one (due.go)
	stopped   []string             // background work that ran past the wait for it (print_wait.go)
	startedAt time.Time            // when the run began
	watch     func() time.Duration // since then, for the completion's elapsed_ms
	clock     func() time.Time
	// style is the output style in the system prompt, and styleMark names
	// the one this run's prompt changes to (output_style.go).
	style     core.OutputStyle
	styleMark string
	// structured is the structured_output result (--json-schema), and
	// misses how many answers did not have its form.
	structured string
	misses     int
	// stopRow counts the Stop hook continuations since the last tool call,
	// stopTotal those of the run (hooks.go).
	stopRow, stopTotal int

	cfg          *Config
	exec         core.ExecutionConfig
	ws           *Workspace
	tr           *Transcript
	meter        *BudgetMeter
	landed       func()  // for the request under way (budget_gate.go)
	lastReply    float64 // what the last reply cost
	tools        *toolRegistry
	callerCtx    context.Context
	turn         int
	lastStep     string
	instructions string
	// startFiles are the instruction files in it, by their real paths.
	startFiles []string
	scopedMu   sync.Mutex // calls that run together load a file once
	gitRepo    bool
	// memory is the instruction files the run started with.
	memory []memory.Loaded
	// contextTokens is the size of the last request plus its reply: the
	// context the next turn starts from.
	contextTokens int
	// partial is what came of an answer that broke off and ended the run.
	partial string
	// compactRetryAt is the context size at which automatic compaction is
	// tried again after it failed (PRD-057).
	compactRetryAt int
	// compactedAt is the turn before which the conversation was summarised
	// last, and refills how often in a row it was full again right after.
	compactedAt, refills int
	// fellBack counts the fallback models taken; notice says it before the
	// next reply.
	fellBack int
	notice   string
	// reasoningOff is set once model.reasoning_off was reported (PRD-055).
	reasoningOff bool
	spending     spending   // prices of this run's replies (metering.go)
	reply        replyFacts // about the reply whose tool calls run now
	repeat       repeatCounter
	// hookAdd is what hooks added to the prompt.
	hookAdd string
	// notes are the turn-context blocks given in this session (PRD-044).
	notes *turnNotes
	// images are the ones the last request held, by hash (PRD-073).
	images map[string]model.Image
}

// Run executes the Freehand loop for one task.
func (e *EngineImpl) Run(ctx context.Context, cfg Config) (*Result, error) {
	if cfg.Provider == nil {
		return nil, ErrNoModel
	}
	// One engine executes one run at a time; callers that need parallelism
	// create one engine per session.
	e.runSerial.Lock()
	defer e.runSerial.Unlock()
	notePluginBins(cfg.PluginBins)
	now := func() time.Time { return e.now(&cfg) }
	startedAt, watch := now(), e.stopwatch(&cfg)
	cfg.useHookRules()
	defer cfg.leftBehind()

	// A pause requested before Run begins holds the first turn until Resume,
	// and a Cancel requested before the run starts is honoured by the loop
	// below. The cancel flag is cleared when this run ends so it cannot leak
	// into a later run.
	exec := effectiveExecution(&cfg)

	// The runtime budget is also a real deadline, so a hung model or tool call
	// cannot outlive the wall clock the meter enforces. The caller's context is
	// kept separate so a caller cancellation is reported as ErrCancelled while
	// deadline expiry is reported as a budget breach.
	// Every model request of the run carries the conversation's session id;
	// a subagent's run keeps the id of the conversation it runs in.
	if cfg.Session != nil {
		ctx = model.WithSessionID(ctx, cfg.Session.ID)
	}
	callerCtx := ctx
	runCtx, cancel := context.WithCancel(ctx)
	if exec.MaxRuntimeSec > 0 {
		limit := time.Duration(exec.MaxRuntimeSec) * time.Second
		var deadlineCancel context.CancelFunc
		if cfg.Clock != nil {
			runCtx, deadlineCancel = context.WithDeadline(runCtx, startedAt.Add(limit))
		} else { // holds when the computer's clock is set
			runCtx, deadlineCancel = context.WithTimeout(runCtx, limit)
		}
		defer deadlineCancel()
	}
	runCtx, broke := context.WithCancelCause(runCtx)
	defer broke(nil)
	defer cfg.Within.join(broke)()
	e.setRunCancel(cancel)
	defer func() {
		e.setRunCancel(nil)
		cancel()
		e.cancel.Store(false)
	}()

	ws, tr, err := e.openRun(&cfg, exec, now())
	if err != nil {
		return nil, err
	}

	st := &runState{
		startedAt: startedAt,
		watch:     watch,
		clock:     now,
		cfg:       &cfg,
		exec:      exec,
		ws:        ws,
		tr:        tr,
		meter:     NewMeter(exec, startedAt),
		tools:     e.buildTools(&cfg, ws, tr),
		callerCtx: callerCtx,
		gitRepo:   inGitRepo(ws.Workspace),
	}
	st.meter.watch = watch
	cfg.meter = st.meter
	cfg.Ask, cfg.PermissionAsk = timed(cfg.Telemetry, cfg.Ask), timed(cfg.Telemetry, cfg.PermissionAsk)
	cfg.Telemetry.Working()
	defer cfg.Telemetry.Waiting()
	st.openMoved()
	styleNotice := st.openStyle()
	if len(cfg.ShellOutput) > 0 {
		// Saved at once: a turn that ends before its prompt keeps them too.
		for _, ran := range cfg.ShellOutput {
			tr.Append(TranscriptEntry{Role: model.RoleUser, Content: ran, Timestamp: now()})
		}
		if err := tr.Save(); err != nil {
			return nil, errs.Errorf("runtime: save transcript: %w", err)
		}
	}
	if b := cfg.SessionBudget; b != nil && b.LimitUSD > 0 && exec.MaxBudgetUSD == 0 {
		st.meter.session = b
	}
	st.meter.within, st.meter.script = cfg.Within, cfg.Script
	defer st.land()
	st.meter.tell = func(kind string, data map[string]any) { e.emit(&cfg, kind, data) }
	st.meter.unpriced = func(modelName string) { e.unpriced(&cfg, st, modelName) }
	runCtx = withBudget(runCtx, st.meter)
	if cfg.Session != nil {
		runCtx = sandbox.For(runCtx, cfg.Session.ID)
	}
	var instructions []memory.Loaded
	if len(cfg.MemoryFiles) > 0 || len(cfg.MemoryIndex.Entries) > 0 {
		instructions = loadInstructions(runCtx, &cfg)
		st.memory = instructions
		prompt, moved := e.baseSystemPrompt(&cfg, st, now())
		limit := memoryPromptLimit(&cfg, exec, prompt+moved)
		st.instructions = placeInstructions(&cfg, instructions, limit, ws.Workspace)
		for _, f := range instructions {
			if f.Why == "" {
				st.startFiles = append(st.startFiles, realPath(f.File.Path()))
			}
		}
	}
	cfg.complete = func(ctx context.Context, req model.Request) (*model.Response, error) {
		return e.meteredComplete(ctx, &cfg, st, req)
	}
	if cfg.Judge != nil {
		cfg.Judge.calls = func() []model.ToolCall { return madeCalls(tr) }
		if cfg.Judge.Typed && !cfg.NoPrompt {
			cfg.Modes.hear(cfg.Judge, cfg.Judge.Prompt)
		}
	}
	e.transitionTask(&cfg, core.TaskRunning, "", "")
	started := map[string]any{"mode": string(exec.Mode)}
	if cfg.About != nil {
		cfg.About["tools"] = append([]string{}, st.tools.order...)
		started["about"] = cfg.About
	}
	if from := runFrom(&cfg); from != nil {
		started["from"] = from
	}
	e.emit(&cfg, "task.started", started)
	st.meter.warnEarlier()
	e.reportImports(&cfg, instructions)

	waiting := takeDeferred(ws) // a prompt drops it
	cfg.resumesCall = waiting != nil && cfg.NoPrompt
	hookAdd := ""
	e.instructionsHook(runCtx, &cfg, instructions)
	if cfg.Hooks != nil && isSubagent(&cfg) {
		hookAdd = e.subagentStart(runCtx, &cfg, st)
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
	}
	if cfg.Hooks != nil && !isSubagent(&cfg) {
		e.setup(runCtx, &cfg)
		e.folderChanged(runCtx, &cfg)
		start := e.sessionStart(runCtx, &cfg, st)
		if cfg.SwitchTexts != nil {
			start += hookBlock(hookNotes(st.ws, hooks.PostModelSwitch, cfg.SwitchTexts(runCtx)))
		}
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
		if cfg.SetupOnly {
			return e.answerAlone(st, "")
		}
		add, blocked, by := "", "", errPromptBlocked
		if _, compacts := invokedCompact(&cfg); !cfg.NoPrompt && !compacts {
			add, blocked = e.promptHook(runCtx, &cfg, st, cfg.Prompt, cfg.Images)
		}
		if blocked == "" {
			start += add
			add, blocked = e.expansionHook(runCtx, &cfg, st)
			by = errExpansionBlocked
		}
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
		if blocked != "" {
			err := errs.Errorf("%w: %s", by, blocked)
			e.failRun(st, err, "failed")
			return &Result{Elapsed: watch()}, err
		}
		hookAdd = start + add
		st.hookAdd = hookAdd
	}
	if cfg.Session != nil && !cfg.InheritPermissionMode && cfg.Execution.PermissionMode != "" {
		// The mode the client sent with this turn is the session's mode.
		_ = cfg.Modes.Set(cfg.Session.ID, cfg.Execution.PermissionMode)
		if taskFlag(&cfg, DontAskPlanKey) {
			cfg.Modes.PlanWithoutQuestions(cfg.Session.ID)
		}
	}
	if cfg.Reply != "" || cfg.SetupOnly {
		return e.answerAlone(st, cfg.Reply)
	}
	if cfg.NoPrompt && !cfg.resumesCall {
		e.failRun(st, errNoPrompt, "failed")
		return &Result{Elapsed: watch()}, errNoPrompt
	}
	if focus, ok := invokedCompact(&cfg); ok {
		return e.typedCompact(runCtx, st, focus)
	}
	cfg.said, cfg.loaded = tr, nil
	if state, _ := cfg.batchState(); state == batchPlan {
		cfg.holdAgents()
	}
	if cfg.Watched {
		cfg.guardShip(reviewGit{ctx: runCtx, cfg: &cfg, dir: ws.Workspace}, &shipTurn{alone: true, noWatch: "nobody typed this turn"})
	}
	var prompt string
	if cfg.resumesCall {
		prompt = hookAdd
	} else if name, args, ok := invokedLoop(&cfg); ok {
		if !st.tools.has("reminder") {
			return e.answerAlone(st, "/"+name+" does not work here. It needs a conversation that stays open, and the tool reminder, which ONLYBASH_DISABLE_CRON or a deny rule takes away.")
		}
		prompt = cfg.loads(name, "", skills.CommandMarks(name, strings.TrimSpace(args))+loopPrompt(&cfg, ws.Workspace, args)) + hookAdd
	} else if name, args, ok := invokedBundled(&cfg); ok {
		text, said, err := e.bundledPrompt(runCtx, &cfg, ws.Workspace, name, args)
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
		if err != nil {
			e.failRun(st, err, "failed")
			return &Result{Elapsed: watch()}, err
		}
		if said != "" {
			return e.answerAlone(st, said)
		}
		prompt = cfg.loads(name, "", skills.CommandMarks(name, strings.TrimSpace(args))+text) + hookAdd
	} else if list, args := cfg.typedSkills(); len(list) > 0 && forksSkill(&cfg, st.tools, list[0]) {
		said, err := e.typedFork(runCtx, &cfg, st, list[0], args)
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
		if err != nil {
			e.failRun(st, err, "failed")
			return &Result{Elapsed: watch()}, err
		}
		return e.answerAlone(st, said)
	} else {
		text, err := e.userPrompt(runCtx, &cfg, ws, st.tools)
		if berr := e.interruption(runCtx, st); berr != nil {
			return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
		}
		if err != nil {
			e.failRun(st, err, "failed")
			return &Result{Elapsed: watch()}, err
		}
		prompt = e.preloaded(runCtx, &cfg, ws, st.tools) + cfg.forkedPrompt(text) + hookAdd
	}
	if permissionMode(&cfg) == core.PermPlan && cfg.ModeCeiling != core.PermPlan {
		// A plan ceiling (a read-only workflow phase) states its own task:
		// no "present your plan" reminder.
		prompt = planReminder + "\n\n" + prompt
	}
	if cfg.Fork != nil {
		prompt = forkNote + prompt
	}
	prompt = withPlanNote(&cfg, prompt+unknownCommandNote(&cfg))
	if taskFlag(&cfg, WorkflowKeywordKey) && e.startsWorkflows(&cfg) {
		prompt += keywordNote
	}
	shown := core.Shown{Text: cfg.Prompt}
	if core.IsWakeInput(cfg.Prompt) || cfg.resumesCall {
		shown.Text = "" // nobody typed it
	}
	taskID := ""
	if cfg.Task != nil {
		taskID = cfg.Task.ID
	}
	if cfg.Shells != nil && cfg.Session != nil {
		// Background shells that ended since the last turn, as Claude Code
		// tells the model.
		if n := cfg.Shells.nextNotices(cfg.Session.ID, taskID, permissionMode(&cfg), tr.Entries); len(n.texts) > 0 {
			prompt = noticeMessage(n.texts) + "\n\n" + prompt
			shown.Notices = n.rows
			e.showChannels(&cfg, n.rows)
		}
	}
	files, block, pictures := e.mentionFiles(runCtx, &cfg, st, cfg.FileMentions, cfg.NamedFiles)
	if berr := e.interruption(runCtx, st); berr != nil {
		return &Result{Elapsed: watch(), Cancelled: errors.Is(berr, ErrCancelled)}, berr
	}
	prompt = styleNotice + prompt + block
	if len(files) > 0 {
		e.emit(&cfg, "prompt.files", map[string]any{"files": files})
	}
	for i, ref := range cfg.Images {
		if ref.From != "" {
			prompt += fmt.Sprintf("\n[Pasted image %d is %s]", i+1, ref)
		}
	}
	entry := TranscriptEntry{Role: model.RoleUser, Content: prompt, Images: append(slices.Clip(cfg.Images), pictures...), Timestamp: now(), TaskID: taskID, Style: st.styleMark, Loaded: loadedIn(prompt, cfg.loaded)}
	if shown.Files = files; prompt != shown.Text {
		entry.Shown = &shown
	}
	if !cfg.resumesCall || strings.TrimSpace(prompt) != "" {
		tr.Append(entry)
	}
	if err := tr.Save(); err != nil {
		return nil, errs.Errorf("runtime: save transcript: %w", err)
	}

	st.contextTokens = EstimateTokens(tr.Size() + tr.ImageBytes())

	result := &Result{}
	if cfg.Shells != nil && cfg.Session != nil {
		// What the user types from now on reaches this run at its next
		// tool boundary (inbox.go).
		cfg.Shells.OpenInbox(cfg.Session.ID, taskID)
	}
	finalize := func(err error) (*Result, error) {
		if cfg.Shells != nil && cfg.Session != nil {
			// Unread messages go back to the client, which sends them as
			// the next turn (a finished run has none: see CloseInbox).
			e.unread(&cfg, st, cfg.Shells.DropInbox(cfg.Session.ID, taskID))
		}
		if serr := tr.saveIfChanged(); serr != nil && err == nil {
			err = errs.Errorf("runtime: save transcript: %w", serr)
		}
		result.Turns = st.meter.Turns()
		result.Usage = st.meter.Usage()
		result.Cost = st.meter.Cost()
		result.Elapsed = watch()
		result.Cancelled = errors.Is(err, ErrCancelled)
		return result, err
	}
	if cfg.resumesCall {
		text, ended, err := e.makeDeferred(runCtx, &cfg, st, waiting)
		if text != "" {
			result.Output = text
			_ = e.checkpoint(runCtx, st, "completed")
			e.transitionTask(&cfg, core.TaskCompleted, text, "")
			e.reportEnded(&cfg, st)
			e.emit(&cfg, "task.completed", completionPayload(st, text))
		}
		if ended {
			return finalize(err)
		}
	}

	for {
		if berr := e.interruption(runCtx, st); berr != nil {
			return finalize(berr)
		}

		if err := e.waitIfPaused(runCtx); err != nil {
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
			return finalize(errs.Errorf("runtime: %w", err))
		}

		// A pause cleared by Cancel returns without error from the wait;
		// re-check before starting another turn.
		if berr := e.interruption(runCtx, st); berr != nil {
			return finalize(berr)
		}

		if err := budgetBreach(st.meter, now()); err != nil {
			e.failRun(st, err, "budget_exceeded")
			return finalize(err)
		}

		if cfg.AgentTurns > 0 && st.meter.Turns() >= cfg.AgentTurns {
			result.Output = partialAnswer(tr.Entries(), taskID, cfg.AgentTurns)
			if err := tr.Save(); err != nil {
				return finalize(errs.Errorf("runtime: save transcript: %w", err))
			}
			_ = e.checkpoint(runCtx, st, "completed")
			e.transitionTask(&cfg, core.TaskCompleted, result.Output, "")
			data := completionPayload(st, result.Output)
			data["partial"] = true
			e.emit(&cfg, "task.completed", data)
			return finalize(nil)
		}
		if cfg.AgentTurns > 1 && st.meter.Turns() == cfg.AgentTurns-1 && taskSchema(&cfg) != nil {
			tr.Append(TranscriptEntry{Role: model.RoleUser, Timestamp: now(), Content: "This is your last step. Call " + structuredToolName +
				" now with what you have; any other call is lost."})
		}
		if err := st.meter.ReserveTurn(); err != nil {
			e.failRun(st, err, "max_turns")
			return finalize(err)
		}
		st.turn = st.meter.Turns()
		st.lastStep = fmt.Sprintf("turn-%d", st.turn)
		if cfg.MCPAgain != nil && (slices.ContainsFunc(cfg.MCP, (*mcp.Live).Changed) || cfg.MCPArrived != nil && cfg.MCPArrived()) {
			cfg.takeMCP(cfg.MCPAgain(runCtx))
			st.tools = e.buildTools(&cfg, ws, tr)
		}

		e.emit(&cfg, "turn.start", map[string]any{
			"turn":   st.turn,
			"mode":   string(exec.Mode),
			"budget": resourcesMap(st.meter.Snapshot(now())),
		})

		// Each wait before a model request is sent again is reported, so
		// clients can show "rate limited · retrying in 8s (3/10)" (PRD-045).
		turn := st.turn
		modelCtx := model.WithRetryNotifier(runCtx, func(i model.RetryInfo) {
			data := map[string]any{
				"turn":           turn,
				"attempt":        i.Attempt,
				"max_attempts":   i.MaxAttempts,
				"delay_ms":       i.Delay.Milliseconds(),
				"status":         i.Status,
				"reason":         i.Reason,
				"retry_after_ms": i.RetryAfter.Milliseconds(),
				"host":           i.Host,
			}
			if i.Waited > 0 {
				data["waited_ms"] = i.Waited.Milliseconds()
			}
			if i.SignIn != "" {
				data["sign_in"] = i.SignIn
			}
			e.emit(&cfg, "model.retry", data)
		})
		modelCtx = model.WithLessonTeller(modelCtx, func(l model.Lesson) {
			data := map[string]any{"turn": turn, "kind": l.Kind, "provider": l.Provider, "model": l.Model}
			if l.Limit > 0 {
				data["limit"] = l.Limit
			}
			if l.API != "" {
				data["api"] = string(l.API)
			}
			if !l.Until.IsZero() {
				data["until"] = l.Until.UTC().Format(time.RFC3339)
			}
			e.emit(&cfg, "model.learned", data)
		})
		modelCtx = model.WithSilenceNotifier(modelCtx, func(i model.SilenceInfo) {
			data := map[string]any{"turn": turn, "over": true}
			if !i.Over {
				data = map[string]any{"turn": turn, "silent_ms": i.Silent.Milliseconds(), "left_ms": i.Left.Milliseconds(), "again": i.Again, "another_model": i.Another, "local": i.Local}
			}
			e.emit(&cfg, "model.waiting", data)
		})
		if st.autoCompactDue() {
			// A failed compaction is reported and the turn goes ahead: the
			// provider may still accept the request.
			if err := e.compactRun(modelCtx, st, CompactAuto, ""); errors.Is(err, errRefilled) {
				e.failRun(st, err, "failed")
				return finalize(err)
			}
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
			if err := budgetBreach(st.meter, now()); err != nil {
				e.failRun(st, err, "budget_exceeded")
				return finalize(err)
			}
		}
		system := e.systemPrompt(&cfg, st, now())
		if cap := effectiveMaxInputBytes(exec); cap > 0 && len(system)+len(st.first) > cap {
			// Emergency guard for tiny contexts; the model normally prunes its
			// own memory via the transcript tool.
			_ = tr.Prune(cap / 2)
			tr.SaveAsync()
			e.emit(&cfg, "memory.updated", map[string]any{"action": "auto_prune", "entries": tr.Len()})
			system = e.systemPrompt(&cfg, st, now())
		}
		req := e.turnRequest(&cfg, st, system)
		deltas := newDeltaStream(runCtx, e, &cfg, st.turn)
		resp, sentAt, err := e.askModel(modelCtx, st, &req, deltas)
		if err != nil {
			// The person saw what came of the answer, so the model knows it
			// too, whether they stopped the turn or the provider broke off.
			text := deltas.kept()
			broke := strings.TrimSpace(text) != "" && !e.cancel.Load() && runCtx.Err() == nil
			if strings.TrimSpace(text) != "" {
				entry := TranscriptEntry{Role: model.RoleAssistant, Content: text, Timestamp: now()}
				if broke {
					entry.Notice = "This answer broke off and may be incomplete."
					st.partial = text
				}
				tr.Append(entry)
			}
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
			if errors.Is(err, ErrBudgetExceeded) {
				e.failRun(st, err, "budget_exceeded")
				return finalize(err)
			}
			if errors.Is(err, context.DeadlineExceeded) {
				werr := errs.Errorf("%w: model call exceeded the run deadline: %v", ErrBudgetExceeded, err)
				e.failRun(st, werr, "budget_exceeded")
				return finalize(werr)
			}
			werr := err // a Problem is a sentence for the person already
			if p := (*model.Problem)(nil); !errors.As(err, &p) {
				werr = errs.Errorf("runtime: model turn %d: %w", st.turn, err)
			}
			if broke {
				sep := " "
				if !strings.HasSuffix(werr.Error(), ".") {
					sep = " · "
				}
				werr = errs.Errorf("%w%sThe answer above may be incomplete: send “continue” to go on.", werr, sep)
			}
			e.stopFailureHook(runCtx, &cfg, err, werr.Error())
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
			e.failRun(st, werr, "failed")
			return finalize(werr)
		}
		if resp == nil {
			resp = &model.Response{}
		}
		st.stopReason = resp.StopReason
		if cfg.Ended != nil {
			st.sent = sentRequest{req: req, entries: tr.Len(), at: now(), cached: int64(resp.Usage.CacheRead) + int64(resp.Usage.CacheWrite)}
		}
		if st.firstReply == 0 && st.watch != nil {
			st.firstReply = max(st.watch(), time.Millisecond)
		}
		replied := req.Model
		if resp.ReasoningOff > 0 && !st.reasoningOff {
			st.reasoningOff = true
			e.emit(&cfg, "model.reasoning_off", map[string]any{"turn": st.turn, "missing": resp.ReasoningOff})
		}
		e.tellEffort(&cfg, st.turn, replied, resp.EffortRefused)

		err = e.charge(&cfg, st, req.Model, sentAt, resp, "")
		st.land()
		if err != nil {
			e.failRun(st, err, "budget_exceeded")
			return finalize(err)
		}

		if n := int(promptAndReply(resp.Usage)); n > 0 {
			st.contextTokens = n
		} else {
			st.contextTokens = EstimateTokens(len(req.System) + len(st.first) + tr.Size() + tr.ImageBytes() + len(resp.Message.Content))
		}
		toolBytes, mcpBytes := st.tools.schemaBytes()
		// The runtime's breakdown is the request as sent: system prompt,
		// messages and tools. Providers report the actual billed total.
		usage := map[string]any{
			"context_tokens":     st.contextTokens,
			"autocompact_tokens": cfg.AutoCompactTokens,
			"breakdown":          contextBreakdown(len(req.System)+len(st.first), tr.MessageBytes()+tr.ImageBytes(), toolBytes, mcpBytes),
			// This request's prompt accounting, so clients can show how much
			// of the prompt was read from the provider's cache (PRD-044).
			"input_tokens":       resp.Usage.InputTokens,
			"output_tokens":      resp.Usage.OutputTokens,
			"cache_read_tokens":  resp.Usage.CacheRead,
			"cache_write_tokens": resp.Usage.CacheWrite,
			// Whose cache that is: another model, or for some another
			// effort, does not read it.
			"provider": agentProvider(&cfg),
			"model":    replied,
			"effort":   taskEffort(&cfg),
		}
		if r := resp.EffortRefused; r != nil && r.Used != "" {
			usage["effort_used"] = r.Used
		} else if r != nil {
			usage["effort_refused"] = true
		}
		if st.tools.onDemand != nil {
			usage["mcp_on_demand"] = true
		}
		if cfg.ContextWindow > 0 {
			usage["context_window"] = cfg.ContextWindow
		}
		e.emit(&cfg, "context.usage", usage)

		text, short := answerCutShort(&cfg, st, resp)
		// Streamed text was emitted as it arrived; finish sends what is
		// left (all of it for a provider that does not stream).
		deltas.finish(text)
		if short != nil {
			return finalize(e.endCutShort(runCtx, &cfg, st, short, text, replied, now()))
		}

		assistant := TranscriptEntry{
			Role:      model.RoleAssistant,
			Content:   text,
			ToolCalls: resp.Message.ToolCalls,
			Reasoning: resp.Message.Reasoning,
			Notice:    st.notice,
			Timestamp: now(),
			Model:     replied,
		}
		st.notice = ""
		tr.Append(assistant)

		if len(resp.Message.ToolCalls) == 0 && cfg.Shells != nil && cfg.Session != nil {
			// Something ended during this last call: tell the model and go
			// on rather than finish without it.
			if n := cfg.Shells.takeNotices(cfg.Session.ID, taskID, permissionMode(&cfg), false); len(n.texts) > 0 {
				tr.Append(n.entry(now()))
				e.showChannels(&cfg, n.rows)
				st.answered(text)
				if n.wrote {
					st.keepForParent(&cfg, text)
				}
				continue
			}
		}
		if len(resp.Message.ToolCalls) == 0 && awaitsAgents(&cfg) && e.heardOfAgents(runCtx, &cfg, st, text) {
			// A run nobody wakes later (print mode, a subagent answering
			// its parent) does not end while its background agents work:
			// it waits for the next one to finish and goes on with its
			// answer.
			st.answered(text)
			continue
		}
		if len(resp.Message.ToolCalls) == 0 && cfg.next != nil {
			more, err := e.goOn(runCtx, &cfg, st)
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
			if err != nil {
				e.failRun(st, err, "failed")
				return finalize(err)
			}
			if more {
				st.answered(text)
				continue
			}
		}
		if len(resp.Message.ToolCalls) == 0 && taskSchema(&cfg) != nil {
			// --json-schema: only structured_output delivers the result.
			if err := st.wrongForm("the model answered in plain text"); err != nil {
				e.failRun(st, err, "failed")
				return finalize(err)
			}
			tr.Append(TranscriptEntry{Role: model.RoleUser, Timestamp: now(),
				Content: "Deliver the result by calling the " + structuredToolName + " tool with it as the parameters; a plain-text answer is not accepted."})
			continue
		}
		if len(resp.Message.ToolCalls) == 0 {
			more, err := e.notDone(runCtx, &cfg, st, text)
			if err != nil {
				e.failRun(st, err, "failed")
				return finalize(err)
			}
			if more != "" {
				tr.Append(TranscriptEntry{Role: model.RoleUser, Content: more, Timestamp: now()})
				continue
			}
			if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr) // cancelled while a hook ran
			}
		}
		if len(resp.Message.ToolCalls) == 0 && cfg.Shells != nil && cfg.Session != nil {
			// The user wrote while this last call ran: answer that before
			// finishing, rather than leave it for another turn.
			delivered := false
			for !delivered {
				msgs := cfg.Shells.CloseInbox(cfg.Session.ID, taskID)
				if len(msgs) == 0 {
					break
				}
				delivered = e.deliverUserMessages(runCtx, &cfg, st, msgs)
			}
			if delivered {
				st.repeat.reset()
				st.keepForParent(&cfg, text)
				continue
			}
		}
		if len(resp.Message.ToolCalls) == 0 {
			text = st.withDue(text)
			result.Output = text
			if err := tr.Save(); err != nil {
				return finalize(errs.Errorf("runtime: save transcript: %w", err))
			}
			_ = e.checkpoint(runCtx, st, "completed")
			e.transitionTask(&cfg, core.TaskCompleted, text, "")
			e.reportEnded(&cfg, st)
			e.emit(&cfg, "task.completed", completionPayload(st, text))
			return finalize(nil)
		}

		st.reply = st.readReply(resp)
		toolErrored := false
		finished := false
		stopTurn, hookStop := false, ""
		var stopErr, formErr error
		// Several subagent calls in one turn run at once, as Claude Code
		// runs parallel Agent calls; everything else runs in order. Results
		// are recorded in call order either way.
		parallel := e.startParallel(runCtx, &cfg, st, untilQuestion(resp.Message.ToolCalls))
		if parallel == nil {
			parallel = map[string]*pendingCall{}
		}
		var batch []map[string]any // for the PostToolBatch hooks
		batched := cfg.Hooks != nil && len(resp.Message.ToolCalls) > 0 && cfg.Hooks.Matches(hooks.PostToolBatch, "", nil)
		endedAt, doneAt := -1, -1 // the call that ended the turn, or gave the result
		asked := false            // a person heard a question of this reply
		for i, call := range resp.Message.ToolCalls {
			var out toolResult
			var payload string
			if asked && call.Name != askTool {
				tr.Append(TranscriptEntry{Role: model.RoleTool, Content: afterQuestionResult(), ToolCallID: call.ID, Name: call.Name, Timestamp: now()})
				continue
			}
			if parallel[call.ID] == nil {
				// Read-only calls next to each other run together (PRD-047).
				if berr := e.interruption(runCtx, st); berr != nil {
					stopErr = berr
					break
				}
				e.startGroup(runCtx, &cfg, st, resp.Message.ToolCalls, i, parallel)
			}
			if p := parallel[call.ID]; p != nil {
				<-p.done
				out, payload = p.out, p.payload
				delete(parallel, call.ID)
			} else {
				if berr := e.interruption(runCtx, st); berr != nil {
					stopErr = berr
					break
				}
				out, payload = e.runToolCall(runCtx, &cfg, st, call)
			}
			asked = asked || out.asked
			if out.IsError {
				toolErrored = true
			}
			if out.stop {
				stopTurn, hookStop = true, cmp.Or(hookStop, out.hookStop)
			}
			// The result is recorded even when the run is stopping, so the
			// transcript keeps one tool result per tool call.
			tr.Append(TranscriptEntry{
				Role:       model.RoleTool,
				Content:    payload,
				ToolCallID: call.ID,
				Name:       call.Name,
				Images:     out.images,
				Timestamp:  now(),

				Instructions: out.instructions,
				Changes:      shownChanges(&cfg, out.changes),
			})
			if batched {
				batch = append(batch, hooks.BatchCall(call.Name, call.ID, callInput(call), payload))
			}
			if call.Name == structuredToolName && out.IsError && !out.refused {
				why, _ := out.Data["error"].(string)
				why, _, _ = strings.Cut(why, ". Call "+structuredToolName) // that is for the model
				formErr = st.wrongForm(why)
			}
			if call.Name == structuredToolName && !out.IsError {
				finished, doneAt = true, i
				st.structured, _ = out.Data["structured"].(string)
				result.Output = st.structured
				break
			}
			if call.Name == "finish" && !out.IsError {
				finished, doneAt = true, i
				if answer, ok := out.Data["answer"].(string); ok {
					result.Output = answer
				}
				break
			}
			if tt := turnTool(&cfg, call.Name); tt != nil && !out.IsError && tt.ends(out.Data) {
				finished = true
				st.endedByTool = call.Name
				result.Output, _ = out.Data["message"].(string)
				endedAt = i
				break
			}
		}
		// A turn tool ended the turn: every later call gets a result saying
		// it was not run, so the transcript keeps one result per call.
		if endedAt >= 0 {
			for _, call := range resp.Message.ToolCalls[endedAt+1:] {
				if parallel[call.ID] == nil {
					tr.Append(TranscriptEntry{Role: model.RoleTool, Content: notRunResult(st.endedByTool), ToolCallID: call.ID, Name: call.Name, Timestamp: now()})
				}
			}
		}

		// Stopped early: subagents already started still finish, and their
		// results are recorded so each tool call keeps its result.
		for _, call := range resp.Message.ToolCalls {
			if p := parallel[call.ID]; p != nil {
				<-p.done
				tr.Append(TranscriptEntry{Role: model.RoleTool, Content: p.payload, ToolCallID: call.ID, Name: call.Name, Images: p.out.images, Timestamp: now(), Instructions: p.out.instructions, Changes: shownChanges(&cfg, p.out.changes)})
			}
		}
		if st.deferred != nil && stopErr == nil {
			result.Output = ""
			return finalize(e.endDeferred(runCtx, st))
		}
		if batched && stopErr == nil && !finished && !stopTurn {
			result.Output = e.batchHook(runCtx, &cfg, st, batch)
			finished = result.Output != ""
			stopErr = e.interruption(runCtx, st)
		}
		// Background shells or agents that ended while this run worked are
		// reported before the next model call, not only next run. A run that was
		// stopped makes none: what waits stays for the turn that answers it.
		stopped := e.cancel.Load() || runCtx.Err() != nil
		if stopErr == nil && !stopped && !finished && hookStop != planMoved && cfg.Shells != nil && cfg.Session != nil {
			if n := cfg.Shells.nextNotices(cfg.Session.ID, taskID, permissionMode(&cfg), tr.Entries); len(n.texts) > 0 {
				tr.Append(n.entry(now()))
				e.showChannels(&cfg, n.rows)
			}
			// Messages the user typed meanwhile: at the tool boundary, as
			// Claude Code. A turn that a "no" ends leaves them for the next
			// one: here nobody would answer them.
			if !stopTurn {
				if msgs := cfg.Shells.TakeUserMessages(cfg.Session.ID, taskID); len(msgs) > 0 && e.deliverUserMessages(runCtx, &cfg, st, msgs) {
					st.repeat.reset()
				}
			}
		}
		tr.SaveAsync()
		if stopErr != nil {
			return finalize(stopErr)
		}
		if formErr != nil && !finished {
			e.failRun(st, formErr, "failed")
			return finalize(formErr)
		}

		if stopTurn && !finished {
			// The user said no to a permission prompt: stop and let them
			// say what to do instead, as Claude Code does.
			finished = true
			result.Output = DeclinedOutput
			source := "user"
			if hookStop != "" {
				source, result.Output = "system", hookStop
			}
			if hookStop != planMoved {
				e.interruptHook(runCtx, &cfg, source)
			}
		}
		if doneAt != 0 {
			st.stopRow, st.goal.idle = 0, 0 // it worked before it said it was done
		}
		if doneAt >= 0 && !stopTurn {
			// The model says it is done; a Stop hook or its goal may disagree.
			more, err := e.notDone(runCtx, &cfg, st, result.Output)
			if err != nil {
				e.failRun(st, err, "failed")
				return finalize(err)
			}
			if more != "" {
				for _, call := range resp.Message.ToolCalls[doneAt+1:] {
					if parallel[call.ID] == nil {
						tr.Append(TranscriptEntry{Role: model.RoleTool, Content: notRunResult(resp.Message.ToolCalls[doneAt].Name), ToolCallID: call.ID, Name: call.Name, Timestamp: now()})
					}
				}
				tr.Append(TranscriptEntry{Role: model.RoleUser, Content: more, Timestamp: now()})
				tr.SaveAsync()
				finished, st.structured, result.Output = false, "", ""
			} else if berr := e.interruption(runCtx, st); berr != nil {
				return finalize(berr)
			}
		}
		if finished {
			if err := tr.Save(); err != nil {
				return finalize(errs.Errorf("runtime: save transcript: %w", err))
			}
			_ = e.checkpoint(runCtx, st, "completed")
			e.transitionTask(&cfg, core.TaskCompleted, result.Output, "")
			e.reportEnded(&cfg, st)
			e.emit(&cfg, "task.completed", completionPayload(st, result.Output))
			return finalize(nil)
		}

		if toolErrored {
			_ = e.checkpoint(runCtx, st, "tool_error")
		}
		if st.turn%checkpointEvery == 0 {
			_ = e.checkpoint(runCtx, st, "running")
		}
	}
}

// openRun validates the workspace and loads (or creates) the transcript.
func (e *EngineImpl) openRun(cfg *Config, exec core.ExecutionConfig, now time.Time) (*Workspace, *Transcript, error) {
	if cfg.Workspace == "" {
		return nil, nil, errors.New("runtime: config.Workspace is required")
	}
	abs, err := filepath.Abs(cfg.Workspace)
	if err != nil {
		return nil, nil, errs.Errorf("runtime: resolve workspace: %w", err)
	}
	sessionID := ""
	if cfg.Session != nil {
		sessionID = cfg.Session.ID
	}
	state := abs
	if cfg.StateDir != "" {
		// The workspace is the user's project: keep OnlyBash's own folders
		// out of it.
		state = cfg.StateDir
	}
	ws := &Workspace{
		Root:      abs,
		SessionID: sessionID,
		Workspace: abs,
		Artifact:  filepath.Join(state, "artifact"),
		Memory:    filepath.Join(state, "memory"),
	}
	for _, dir := range []string{ws.Artifact, ws.Memory} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, nil, errs.Errorf("runtime: create %s: %w", dir, err)
		}
	}
	transcriptPath := cfg.TranscriptPath
	if transcriptPath == "" {
		transcriptPath = ws.TranscriptPath()
		cfg.TranscriptPath = transcriptPath
	}
	tr, err := cfg.Unsaved.Open(transcriptPath)
	if err != nil {
		return nil, nil, errs.Errorf("runtime: load transcript: %w", err)
	}
	if err := ensureTranscriptFile(tr); err != nil {
		return nil, nil, errs.Errorf("runtime: create transcript: %w", err)
	}
	return ws, tr, nil
}

// ownPrompt reports a system prompt that replaces the built one
// (--system-prompt, or an agent's).
func ownPrompt(cfg *Config) bool {
	return cfg.Task != nil && strings.TrimSpace(cfg.Task.Metadata["system_prompt"]) != ""
}

// baseSystemPrompt describes the environment and remaining budget. moved is
// what goes into the first message instead, "" without the flag for it.
func (e *EngineImpl) baseSystemPrompt(cfg *Config, st *runState, now time.Time) (prompt, moved string) {
	var apart *calls.Builder
	if st.moved {
		apart = &calls.Builder{}
	}
	session, socket, transcript, artifacts := cfg.seenAs(st.ws, st.tr)
	prompt = BuildSystemPrompt(PromptContext{
		Mode:           st.exec.Mode,
		WorkspaceRoot:  st.ws.Workspace,
		SessionID:      session,
		ControlSocket:  socket,
		TranscriptPath: transcript,
		ArtifactDir:    artifacts,
		Executor:       executorName(cfg),
		OnlyPython3:    executorName(cfg) == "local" && onlyPython3(),
		Tools:          st.tools.schemas(),
		DefaultTimeout: defaultTimeout(cfg),
		MaxToolOutput:  e.toolOutputBudget(cfg),
		ApprovalPolicy: e.approvalPolicy(cfg),
		Budget:         st.meter.Snapshot(now),
		PermissionMode: effectiveMode(cfg),
		Model:          agentModel(cfg),
		GitRepo:        st.gitRepo,
		Now:            now,
		ExtraDirs:      cfg.ExtraDirs,
		Todos:          st.ws.Todos(),
		OmitVolatile:   true,
		Style:          &st.style,
		Moved:          apart,
	})
	personal := func(text string) {
		if apart != nil {
			apart.WriteString(text)
		} else {
			prompt += text
		}
	}
	if cfg.Task != nil {
		// Claude Code's --system-prompt replaces the built prompt and
		// --append-system-prompt adds to it (task metadata, set by the CLI).
		if sp := strings.TrimSpace(cfg.Task.Metadata["system_prompt"]); sp != "" {
			prompt = sp + "\n"
		}
		if taskSchema(cfg) != nil {
			prompt += "\nThe user wants the result in a set format: when the task is done, call " + structuredToolName + " with the result as its parameters. That call ends the run.\n"
		}
		if cfg.Writing != "" {
			personal("\n## Language and attribution\n" + cfg.Writing + "\n")
		}
		if ap := strings.TrimSpace(cfg.Task.Metadata["append_system_prompt"]); ap != "" {
			prompt += "\n" + ap + "\n"
		}
		// --append-subagent-system-prompt; a copy of the conversation keeps
		// the conversation's own prompt.
		if ap := strings.TrimSpace(cfg.Task.Metadata[SubagentPromptKey]); ap != "" && cfg.Fork == nil && cfg.Task.Metadata["delegated"] == "true" {
			prompt += "\n" + ap + "\n"
		}
	}
	if cfg.OwnTree != "" {
		personal("\n" + cfg.OwnTree + "\n")
	}
	if cfg.Agent != nil && cfg.Agent.SystemPrompt != "" {
		prompt = cfg.Agent.SystemPrompt + "\n\n" + prompt
	}
	if apart != nil {
		moved = apart.String()
	}
	return prompt, moved
}

// inGitRepo reports whether dir is inside a git work tree.
func inGitRepo(dir string) bool {
	for dir != "" {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
	return false
}

// minInstructionBytes is the room instructions have in any window.
const minInstructionBytes = 48 * 1024

// memoryPromptLimit bounds the instructions placed in the prompt. With no
// token budget (unlimited run) it is the memory cap, not 0: the owner removed
// default limits, and a run without a budget must still load its memory files.
// A person whose model has a smaller window has set autoCompactTokens: a
// quarter of it, at four bytes a token, is that many bytes.
//
//go:noinline
func memoryPromptLimit(cfg *Config, exec core.ExecutionConfig, prompt string) int {
	most := memory.MaxPromptBytes
	if n := cfg.AutoCompactTokens; n > 0 {
		most = min(most, max(n, minInstructionBytes))
	}
	cap := effectiveMaxInputBytes(exec)
	if cap <= 0 {
		return most
	}
	return max(0, min(most, cap/2, cap-len(prompt)))
}

// requestMessages is the transcript as model messages with the turn
// context (PRD-044) added after the cache breakpoints. A task whose system
// prompt replaces the built one (--system-prompt) gets no turn context, as
// it got no environment before, but hears of a missing MCP server.
func (e *EngineImpl) requestMessages(cfg *Config, st *runState, now time.Time) []model.Message {
	msgs := st.tr.ModelMessages()
	st.attachImages(msgs)
	if st.notes == nil {
		st.notes = loadTurnNotes(turnNotesPath(st.tr))
	}
	servers := st.notes.servers(st.tr, len(msgs)-1, cfg)
	if ownPrompt(cfg) {
		if servers != "" {
			servers = "<system-reminder>\n" + servers + "</system-reminder>"
		}
		return st.notes.apply(st.tr, msgs, servers)
	}
	ultra := ""
	if e.ultracode(cfg) {
		ultra = ultracodeOn
	} else if st.notes.has(ultracodeOn) {
		ultra = ultracodeOff // the blocks before still say it is on
	}
	mode, rules := effectiveMode(cfg), ""
	if mode == core.PermAuto {
		rules = st.notes.rulesToSay(ownRules(cfg), len(msgs)-1)
	}
	text := BuildTurnContext(PromptContext{
		OwnRules:       rules,
		Ultracode:      ultra,
		Servers:        servers,
		Todos:          st.ws.Todos(),
		Budget:         st.meter.Snapshot(now),
		SpendUnknown:   st.spendUnmeasured(cfg),
		PermissionMode: mode,
	})
	return st.notes.apply(st.tr, msgs, text)
}

func (e *EngineImpl) systemPrompt(cfg *Config, st *runState, now time.Time) string {
	prompt, moved := e.baseSystemPrompt(cfg, st, now)
	limit := memoryPromptLimit(cfg, st.exec, prompt+moved)
	instructions := truncateBytes(st.instructions, limit)
	instructions += autoMemoryPrompt(cfg.AutoMemory, limit-len(instructions))
	if st.moved {
		st.first = moved + instructions
		return prompt
	}
	return prompt + instructions
}

func executorName(cfg *Config) string {
	if cfg.Executor == nil {
		return ""
	}
	return cfg.Executor.Name()
}

func (e *EngineImpl) emitDeltas(cfg *Config, text string, turn int) {
	const chunk = 96
	for i := 0; i < len(text); {
		end := i + chunk
		if end > len(text) {
			end = len(text)
		}
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end++
		}
		e.emit(cfg, "model.delta", map[string]any{"text": text[i:end], "turn": turn})
		i = end
	}
}

func (e *EngineImpl) emit(cfg *Config, kind string, data map[string]any) {
	if cfg == nil || cfg.Events == nil {
		return
	}
	ev := core.Event{
		ID:   core.NewID(core.PrefixEvent),
		Type: kind,
		Data: data,
		At:   e.now(cfg),
		Seq:  e.seq.Add(1),
	}
	if cfg.Task != nil {
		ev.TaskID = cfg.Task.ID
	}
	if cfg.Session != nil {
		ev.SessionID = cfg.Session.ID
	}
	cfg.Events(ev)
}

// checkpoint persists operational state and emits task.checkpoint. Errors are
// returned for callers that care; the loop treats checkpointing as best-effort.
func (e *EngineImpl) checkpoint(ctx context.Context, st *runState, state string) error {
	if st.cfg.Checkpoints == nil {
		return nil
	}
	ck := &core.Checkpoint{
		ID:                core.NewID(core.PrefixCheckpoint),
		TranscriptRef:     transcriptRef(st.tr.Path()),
		WorkspaceRef:      transcriptRef(st.ws.Workspace),
		ExecutionState:    state,
		LastCompletedStep: st.lastStep,
		Turn:              st.turn,
		Resources:         st.meter.Snapshot(e.now(st.cfg)),
		CreatedAt:         e.now(st.cfg),
	}
	if st.cfg.Session != nil {
		ck.SessionID = st.cfg.Session.ID
	}
	if st.cfg.Task != nil {
		ck.TaskID = st.cfg.Task.ID
	}
	if err := st.cfg.Checkpoints.Save(ctx, ck); err != nil {
		return errs.Errorf("runtime: save checkpoint: %w", err)
	}
	e.emit(st.cfg, "task.checkpoint", map[string]any{
		"checkpoint_id": ck.ID,
		"turn":          ck.Turn,
		"state":         state,
	})
	return nil
}

// endPayload is what the last event of every turn says: key is text, and what
// the turn used, however it ended.
func endPayload(st *runState, key, text string) map[string]any {
	used := st.meter.Usage()
	data := map[string]any{
		key:                  text,
		"turn":               st.turn,
		"tokens":             used.Total(),
		"input_tokens":       used.InputTokens,
		"output_tokens":      used.OutputTokens,
		"cache_read_tokens":  used.CacheRead,
		"cache_write_tokens": used.CacheWrite,
		"cost_usd":           st.meter.Cost(),
		"api_ms":             st.spending.waited().Milliseconds(),
		"stop_reason":        st.stopReason,
	}
	if st.deferred != nil {
		data["deferred_tool_use"] = st.deferred
	}
	return data
}

// interruption classifies a stopped-run condition at a loop boundary. A
// deadline means the wall-clock budget ran out; an operator Cancel returns
// ErrCancelled and marks the result Cancelled. It returns nil while the run
// may continue, and performs the terminal bookkeeping before returning.
func (e *EngineImpl) interruption(ctx context.Context, st *runState) error {
	if !e.cancel.Load() && ctx.Err() == nil {
		return nil
	}
	if e.cancel.Load() || (st.callerCtx != nil && st.callerCtx.Err() != nil) {
		st.tr.markStopped()
		_ = e.checkpoint(context.WithoutCancel(ctx), st, "cancelled")
		e.transitionTask(st.cfg, core.TaskCancelled, "", "cancelled")
		e.emit(st.cfg, "task.cancelled", endPayload(st, "reason", "cancelled"))
		return errs.Errorf("%w: stopped after turn %d", ErrCancelled, st.turn)
	}
	// Context ended without an operator cancel: the wall clock ran out, or the
	// budget that the agent works within.
	err := context.Cause(ctx)
	if !errors.Is(err, ErrBudgetExceeded) {
		err = errs.Errorf("%w: run deadline reached after turn %d", ErrBudgetExceeded, st.turn)
	}
	e.failRun(st, err, "budget_exceeded")
	return err
}

// failRun records a terminal failure: checkpoint, task transition, event.
func (e *EngineImpl) failRun(st *runState, err error, state string) {
	if (state == "budget_exceeded" || state == "max_turns") && waitsForCommands(st.cfg) {
		st.cfg.Shells.stopCommands(st.cfg.Session.ID)
	}
	_ = e.checkpoint(context.WithoutCancel(context.Background()), st, state)
	e.transitionTask(st.cfg, core.TaskFailed, "", err.Error())
	data := endPayload(st, "error", err.Error())
	data["reason"] = failReason(st, err)
	switch data["reason"] {
	case "budget_exhausted":
		if limit := st.meter.limitOver(e.now(st.cfg)); limit != nil {
			data["limit"] = limit
		}
	case "max_turns":
		data["limit"] = map[string]any{"kind": "turns", "max": st.meter.exec.MaxTurns}
	}
	if kind := model.Failure(err); kind != "" {
		data["failure"] = kind
	}
	if st.cfg.KeptGoal != nil {
		st.cfg.KeptGoal.Broke(model.Failure(err))
	}
	if _, details := model.FailureKind(err); details != "" { // "529 …"
		status, _, _ := strings.Cut(details, " ")
		if n, bad := strconv.Atoi(status); bad == nil && n >= 400 {
			data["status"] = n
		}
	}
	if st.partial != "" {
		data["partial_output"] = st.partial
	}
	if at := model.LimitEnds(err); !at.IsZero() && rateLimited(err) {
		data["retry_at"] = at.UTC().Format(time.RFC3339)
	}
	e.emit(st.cfg, "task.failed", data)
}

// failReason is why a turn failed, in the words of Claude Code's
// terminal_reason.
func failReason(st *runState, err error) string {
	switch {
	case errors.Is(err, ErrBudgetExceeded):
		return "budget_exhausted"
	case errors.Is(err, ErrMaxTurns):
		return "max_turns"
	case errors.Is(err, errNoStructured):
		return "structured_output_retry_exhausted"
	case errors.Is(err, errPromptBlocked):
		return "hook_stopped"
	case st.turn == 0:
		return "turn_setup_failed"
	case model.IsContextOverflow(err):
		return "prompt_too_long"
	}
	return "api_error"
}

// answerAlone completes a run with an answer that needed no model.
func (e *EngineImpl) answerAlone(st *runState, text string) (*Result, error) {
	cfg, taskID := st.cfg, ""
	if cfg.Task != nil {
		taskID = cfg.Task.ID
	}
	entry := TranscriptEntry{Role: model.RoleUser, Content: cfg.Prompt + st.hookAdd, Timestamp: st.clock(), TaskID: taskID}
	if st.hookAdd != "" {
		entry.Shown = &core.Shown{Text: cfg.Prompt}
	}
	st.tr.Append(entry)
	st.tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: text, Timestamp: st.clock()})
	if err := st.tr.Save(); err != nil {
		return nil, errs.Errorf("runtime: save transcript: %w", err)
	}
	e.emitDeltas(cfg, text, 0)
	_ = e.checkpoint(context.WithoutCancel(st.callerCtx), st, "completed")
	e.transitionTask(cfg, core.TaskCompleted, text, "")
	e.emit(cfg, "task.completed", completionPayload(st, text))
	return &Result{Output: text, Elapsed: st.watch()}, nil
}

// budgetBreach reports an exhausted budget before a turn starts.
func budgetBreach(m *BudgetMeter, now time.Time) error {
	snap := m.Snapshot(now)
	tokens, _, runtime := m.Remaining(now)
	var breaches []string
	if snap.MaxTokens > 0 && tokens <= 0 {
		breaches = append(breaches, fmt.Sprintf("tokens exhausted (%d)", tokens))
	}
	if used, limit := m.budget(); limit > 0 && used >= limit {
		breaches = append(breaches, m.usedUp(used, limit))
	} else if text := m.exhausted(); text != "" {
		breaches = append(breaches, text)
	}
	if snap.MaxRuntime > 0 && runtime <= 0 {
		breaches = append(breaches, "wall time exhausted")
	}
	if len(breaches) == 0 {
		return nil
	}
	return limitReached(breaches)
}

// effectiveExecution merges the run, task and agent execution configs, with
// the run-level config winning, then fills unset fields from safe defaults.
func effectiveExecution(cfg *Config) core.ExecutionConfig {
	def := core.DefaultExecutionConfig()
	out := def
	merge := func(src core.ExecutionConfig) {
		if src.Mode.Valid() {
			out.Mode = src.Mode
		}
		if src.MaxRuntimeSec > 0 {
			out.MaxRuntimeSec = src.MaxRuntimeSec
		}
		if src.MaxBudgetUSD > 0 {
			out.MaxBudgetUSD = src.MaxBudgetUSD
		}
		if src.MaxTokens > 0 {
			out.MaxTokens = src.MaxTokens
		}
		if src.MaxTurns > 0 {
			out.MaxTurns = src.MaxTurns
		}
		if src.MaxToolOutput > 0 {
			out.MaxToolOutput = src.MaxToolOutput
		}
		if src.ApprovalPolicy != "" {
			out.ApprovalPolicy = src.ApprovalPolicy
		}
	}
	if cfg.Agent != nil {
		merge(cfg.Agent.Execution)
	}
	if cfg.Task != nil {
		merge(cfg.Task.Execution)
	}
	merge(cfg.Execution)
	// Unlimited wins over every field: it clears all limits so a delegated
	// subagent never inherits a budget. Do this after the defaults and merges
	// so nothing refills them.
	if cfg.Task != nil && cfg.Task.Execution.Unlimited {
		out.Unlimited = true
		out.MaxRuntimeSec = 0
		out.MaxBudgetUSD = 0
		out.MaxTokens = 0
		out.MaxTurns = 0
	}
	if n, ok := envvar.Int("ONLYBASH_MAX_TURNS"); ok && n > 0 && !out.Unlimited && (out.MaxTurns == 0 || n < out.MaxTurns) {
		out.MaxTurns = n // Claude Code's CLAUDE_CODE_MAX_TURNS
	}
	return out
}

// transitionTask advances the task state through the canonical state machine.
// It is best-effort: an illegal edge is ignored rather than failing the run.
func (e *EngineImpl) transitionTask(cfg *Config, next core.TaskState, output, errMsg string) {
	t := cfg.Task
	if t == nil || t.State == next {
		return
	}
	if _, err := t.State.TransitionTo(next); err != nil {
		return
	}
	t.State = next
	now := e.now(cfg)
	if next == core.TaskCompleted || next == core.TaskFailed || next == core.TaskCancelled {
		t.FinishedAt = &now
	}
	if next == core.TaskCompleted && output != "" {
		t.Result = output
	}
	if errMsg != "" && next == core.TaskFailed {
		t.Error = errMsg
	}
}

// What a "no" to a permission prompt leaves: the line under the call, and the
// output of the turn that it ended.
const (
	StoppedSummary = "Interrupted · What should OnlyBash do instead?"
	DeclinedOutput = "Stopped: you declined a permission prompt. What should OnlyBash do instead?"
)

// resultSummary renders a one-line outcome for a tool call, mirroring the
// reference's "Wrote 1 line to z.md" / "Read 1 file" result lines.
func resultSummary(tool string, out toolResult) string {
	if out.stop && out.hookStop == "" {
		// The user said no at a permission prompt, as Claude Code shows it.
		return StoppedSummary
	}
	if declinedFor(out) != "" {
		return DeclinedSummary
	}
	if out.IsError {
		if msg, ok := out.Data["error"].(string); ok && msg != "" {
			return "Error: " + firstLine(msg, 120)
		}
		return "Failed"
	}
	switch strings.ToLower(tool) {
	case "write", "write_file":
		path, _ := out.Data["path"].(string)
		if n, ok := out.Data["lines"].(int); ok {
			return fmt.Sprintf("Wrote %d %s to %s", n, pluralWord(n, "line", "lines"), path)
		}
		if b, ok := out.Data["bytes"].(int); ok {
			return fmt.Sprintf("Wrote %d bytes to %s", b, path)
		}
		return "Wrote " + path
	case "read", "read_file", "view", viewImageName:
		path, _ := out.Data["path"].(string)
		if img, ok := out.Data["image"].(string); ok {
			return fmt.Sprintf("Viewed image %s (%s)", path, img)
		}
		if part, ok := out.Data["shown"].(string); ok {
			return "Read " + path + " (" + part + ")"
		}
		if n, ok := out.Data["lines"].(int); ok {
			return fmt.Sprintf("Read %d %s from %s", n, pluralWord(n, "line", "lines"), path)
		}
		return "Read " + path
	case "edit", "str_replace":
		path, _ := out.Data["path"].(string)
		return "Updated " + path
	case "web_fetch":
		if to, _ := out.Data["redirect"].(string); to != "" {
			return "Redirected to " + to
		}
		n, _ := out.Data["bytes"].(int)
		code, _ := out.Data["status"].(int)
		return fmt.Sprintf("Received %s (%d %s)", humanBytes(n), code, http.StatusText(code))
	case "send_message":
		if to, _ := out.Data["to"].(string); to != "" {
			if st, _ := out.Data["status"].(string); st == "queued" {
				return "Message sent to " + to + " (it reads it before its next step)"
			}
			return "Message sent to " + to
		}
		n, _ := out.Data["count"].(int)
		return fmt.Sprintf("%d %s", n, pluralWord(n, "recipient", "recipients"))
	case "web_search":
		n, _ := out.Data["count"].(int)
		return fmt.Sprintf("Did 1 search · %d %s", n, pluralWord(n, "result", "results"))
	case "task_create", "task_get", "task_list", "task_update":
		return teamSummary(out.Data)
	case lspToolName:
		text, _ := out.Data["result"].(string)
		if n := strings.Count(text, "\n"); n > 0 {
			return fmt.Sprintf("%s (+%d %s)", firstLine(text, 120), n, pluralWord(n, "line", "lines"))
		}
		return firstLine(text, 200)
	case "reminder":
		if next, _ := out.Data["next"].(string); next != "" {
			return "next " + next
		}
		return "Done"
	case "spawn_session":
		return spawnSummary(out.Data)
	case "session_status":
		return sessionStatusSummary(out.Data)
	case "shell_output":
		state, _ := out.Data["state"].(string)
		return "Shell " + state
	case workflowToolName:
		return "Running in the background (/workflows to watch)"
	case "kill_shell":
		msg, _ := out.Data["message"].(string)
		return msg
	case "bash", "shell", "exec", "command", "run":
		if id, _ := out.Data["shell_id"].(string); id != "" {
			return "Running in the background (↓ to manage)"
		}
		// As Claude Code: the first line of output, "(No output)", or the
		// exit code of a failure; the rest arrives as shellPreview lines.
		code, _ := out.Data["exit_code"].(int)
		if code != 0 {
			return fmt.Sprintf("Error: Exit code %d", code)
		}
		stdout, _ := out.Data["stdout"].(string)
		if lines := outputLines(stdout); len(lines) > 0 {
			return lines[0]
		}
		if stderr, _ := out.Data["stderr"].(string); len(outputLines(stderr)) > 0 {
			return "(No output on stdout)"
		}
		return "(No output)"
	case "task", "delegate":
		// Mirrors the reference: a background spawn reports
		// "Backgrounded agent (↓ to manage …)"; a waited-on child reports Done.
		if status, _ := out.Data["status"].(string); status == "dispatched" {
			return "Backgrounded agent (↓ to manage · ctrl+x a to view)"
		}
		return "Done"
	case "ask_user_question":
		if answers, ok := out.Data["answers"].(map[string]string); ok {
			if answers[core.AwayAnswer] != "" {
				return "Nobody answered in time"
			}
			return fmt.Sprintf("User answered %d %s", len(answers), pluralWord(len(answers), "question", "questions"))
		}
	case "skill":
		if f, _ := out.Data["file"].(string); f != "" {
			return "Read " + f
		}
		return "Successfully loaded skill"
	case mcpToolName:
		if n, ok := out.Data["count"].(int); ok {
			return fmt.Sprintf("Listed %d %s", n, pluralWord(n, "tool", "tools"))
		}
		return "Read the tool's schema"
	}
	if strings.HasPrefix(tool, "mcp__") {
		// As Claude Code: the tool's own output, first line.
		if id, _ := out.Data["shell_id"].(string); id != "" {
			return "Running in the background (↓ to manage)"
		}
		content, _ := out.Data["content"].(string)
		if lines := outputLines(content); len(lines) > 0 {
			return firstLine(lines[0], 200)
		}
		return "(No content)"
	}
	return "Completed"
}

// resultPreview returns up to maxPreviewLines numbered lines of the content a
// Write/Edit call produced, matching the reference's result block. Other tools
// return nothing.
func resultPreview(tool, rawArgs string, out toolResult) []string {
	if out.IsError {
		return nil
	}
	switch strings.ToLower(tool) {
	case "write", "write_file", "edit", "str_replace":
	default:
		return nil
	}
	var args struct {
		Content   string `json:"content"`
		NewString string `json:"new_string"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return nil
	}
	body := args.Content
	if body == "" {
		body = args.NewString
	}
	if body == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) > maxPreviewLines {
		lines = lines[:maxPreviewLines]
	}
	out2 := make([]string, 0, len(lines))
	for i, l := range lines {
		out2 = append(out2, fmt.Sprintf("%d %s", i+1, l))
	}
	return out2
}

// maxPreviewLines bounds the content echoed under a tool result.
const maxPreviewLines = 8

// pluralWord picks the singular or plural form for n.
//
//go:noinline
func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// firstLine returns the first line of s, truncated to limit bytes.
func firstLine(s string, limit int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > limit {
		s = s[:limit] + "…"
	}
	return s
}

// completionPayload is the terminal event data. It carries the output and a
// resource snapshot so a client can render the result from the stream alone.
func completionPayload(st *runState, output string) map[string]any {
	data := endPayload(st, "output", output)
	data["output_bytes"] = len(output)
	if st.watch != nil {
		// Clients time the turn from this, not from when they saw it.
		data["elapsed_ms"] = st.watch().Milliseconds()
	}
	if st.firstReply > 0 {
		data["ttft_ms"] = st.firstReply.Milliseconds()
	}
	if len(st.earlier) > 0 {
		data["earlier_results"] = st.earlier
	}
	if len(st.stopped) > 0 {
		data["stopped_background_tasks"] = st.stopped
	}
	if st.endedByTool != "" {
		data["ended_by_tool"] = st.endedByTool
	}
	if st.structured != "" {
		var v any
		if json.Unmarshal([]byte(st.structured), &v) == nil {
			data["structured_output"] = v
		}
	}
	return data
}

// commandPreview extracts a short, human-readable preview of a tool call so
// progress lines can show what the model is doing.
func commandPreview(tool, rawArgs string) string {
	if rawArgs == "" {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return ""
	}
	if strings.HasPrefix(tool, "mcp__") {
		return argsPreview(args)
	}
	if tool == mcpToolName {
		server, _ := args["server"].(string)
		name, _ := args["tool"].(string)
		return firstLine(strings.TrimSpace(server+" "+name), 400)
	}
	if tool == "skill" {
		if n, _ := args["name"].(string); n != "" {
			return n
		}
	}
	if tool == workflowToolName {
		return calledName(tool, args)
	}
	if p := spawnPreview(tool, args); p != "" {
		return p
	}
	for _, key := range []string{"command", "path", "action", "agent_id", "url", "query", "to"} {
		if v, ok := args[key].(string); ok && v != "" {
			// Clients clip to their width; this only bounds the event.
			if r := []rune(v); len(r) > 400 {
				return string(r[:400]) + "…"
			}
			return v
		}
	}
	return ""
}

func resourcesMap(r core.Resources) map[string]any {
	return map[string]any{
		"max_tokens":  r.MaxTokens,
		"used_tokens": r.UsedTokens,
		"max_cost":    r.MaxCost,
		"used_cost":   r.UsedCost,
		"max_runtime": r.MaxRuntime,
		"elapsed_sec": r.ElapsedSec,
	}
}

// maxInputBytes is the emergency transcript budget: a quarter of the token
// budget, at roughly four bytes per token. Zero disables the guard.
//
//go:noinline
func effectiveMaxInputBytes(exec core.ExecutionConfig) int {
	if exec.MaxTokens <= 0 {
		return 0
	}
	budget := int(exec.MaxTokens) / 4
	if budget <= 0 {
		return 0
	}
	return budget
}

func agentProvider(cfg *Config) string {
	if cfg.Agent == nil {
		return ""
	}
	return cfg.Agent.Provider
}

// agentModel is the model the run's agent asked for, or "" for the
// provider's default.
func agentModel(cfg *Config) string {
	if cfg.Agent == nil {
		return ""
	}
	if cfg.PlanModel != "" && effectiveMode(cfg) == core.PermPlan {
		return cfg.PlanModel
	}
	return cfg.Agent.Model
}

// outputCaps are the output limits that models reported, so that later requests
// do not fail on the configured cap first. Keyed by provider and model.
var outputCaps model.Lessons[int]

// outputCap is the max_tokens for a request: the run's cap, lowered to a
// limit the model reported earlier.
func outputCap(cfg *Config, fallback int) int {
	n := cfg.MaxOutputTokens
	if n <= 0 {
		n = fallback
	}
	return OutputLimit(cfg.Provider, agentModel(cfg), n)
}

// OutputLimit is n, or the lower limit that the model reported.
func OutputLimit(p model.Provider, modelName string, n int) int {
	if v, ok := outputCaps.Of(context.Background(), model.PlaceKey(p, modelName)); ok && (n <= 0 || v < n) {
		return v
	}
	return n
}

// completeCapped sends req and, when it is refused for the length of the reply
// it asks for (max_tokens), sends it again with what the refusal allows. The
// model's own limit counts for the next requests too; what is left of the
// context or of the account's credit is for this request only.
// A provider that streams passes text to deltas as it arrives (PRD-005);
// deltas may be nil.
func completeCapped(ctx context.Context, p model.Provider, req *model.Request, deltas *deltaStream) (*model.Response, error) {
	call := func() (*model.Response, error) {
		if sp, ok := p.(model.StreamingProvider); ok && deltas != nil {
			return sp.CompleteStream(ctx, *req, deltas.handler())
		}
		return p.Complete(ctx, *req)
	}
	key := model.PlaceKey(p, req.Model)
	outputCaps.Of(ctx, key) // a summary or the judge may have met it first: tell of it
	lesson := func(limit model.OutputLimit) *model.Lesson {
		return &model.Lesson{Kind: limit.Kind, Provider: model.DisplayName(p), Model: req.Model, Limit: limit.Tokens}
	}
	own := model.OutputLimit{}
	for try := 1; ; try++ {
		resp, err := call()
		if err == nil && own.Tokens > 0 {
			outputCaps.Learn(ctx, key, own.Tokens, lesson(own)) // it is so: the model answered
		}
		if err == nil || ctx.Err() != nil || try == 4 {
			return resp, err
		}
		limit, ok := model.OutputLimitFrom(err, req.MaxTokens)
		if !ok {
			return resp, err
		}
		switch limit.Kind {
		case model.LessonOutput:
			own = limit
		case model.LessonCredit:
			model.Tell(ctx, lesson(limit))
		}
		req.MaxTokens = limit.Tokens
		if deltas != nil {
			deltas.restart()
		}
	}
}

// promptCache is the run's caching policy, keyed to the conversation.
func promptCache(cfg *Config) model.PromptCache {
	pc := cfg.PromptCache
	if pc.Key == "" {
		switch {
		case cfg.Fork != nil:
			pc.Key = cfg.Fork.SessionID
		case cfg.Session != nil:
			pc.Key = cfg.Session.ID
		case cfg.Task != nil:
			pc.Key = cfg.Task.ID
		}
	}
	return pc
}

// shellPreviewLines bounds the output lines echoed under a shell result.
const shellPreviewLines = 12

// shellPreview carries a shell command's output for the ⎿ block: the
// stdout lines after the summary's first one ("output"), stderr lines
// ("stderr", shown in red) and how many lines were left out ("more").
func shellPreview(tool string, out toolResult) map[string]any {
	switch strings.ToLower(tool) {
	case "bash", "shell", "exec", "command", "run":
	default:
		return nil
	}
	if out.IsError {
		return nil
	}
	code, _ := out.Data["exit_code"].(int)
	stdout, _ := out.Data["stdout"].(string)
	stderr, _ := out.Data["stderr"].(string)
	so, se := outputLines(stdout), outputLines(stderr)
	if code == 0 && len(so) > 0 {
		so = so[1:] // the first line is the summary
	}
	more := 0
	room := shellPreviewLines
	if len(so) > room+1 { // the row that says "+1 line" has room for the line
		more += len(so) - room
		so = so[:room]
	}
	room = max(0, room-len(so))
	if room < 2 && len(se) > 0 {
		room = 2 // always show the start of an error
	}
	if len(se) > room {
		more += len(se) - room
		se = se[:room]
	}
	return map[string]any{"output": so, "stderr": se, "more": more}
}

// outputLines splits command output into display lines, dropping the
// trailing newline and clipping very long lines.
func outputLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		if r := []rune(l); len(r) > 400 {
			l = string(r[:400]) + "…"
		}
		lines[i] = l
	}
	return lines
}

// argsPreview renders tool arguments as Claude Code shows an MCP call's:
// key: "value", key: 3 — sorted by key and bounded.
func argsPreview(args map[string]any) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v, _ := json.Marshal(args[k])
		parts = append(parts, k+": "+string(v))
	}
	s := strings.Join(parts, ", ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

// humanBytes renders a size as Claude Code does: "512B", "12.3KB", "1.2MB".
func humanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

// runToolCall runs one tool call: tool.start, the tool, tool.end. It
// returns the result and its transcript payload.
func (e *EngineImpl) runToolCall(ctx context.Context, cfg *Config, st *runState, call model.ToolCall) (toolResult, string) {
	// From here on call is the tool that runs: a call through mcp has become
	// mcp__server__tool with the inner arguments (PRD-068). The transcript
	// keeps the call as the model wrote it.
	call, via := st.tools.resolveMCP(call)
	if cfg.FilesSaved != nil { // before its hooks, which can change files too
		cfg.FilesSaved()
	}
	decider, mode := "", core.PermissionMode("")
	if cfg.Telemetry != nil {
		ctx, mode = context.WithValue(ctx, deciderKey{}, &decider), effectiveMode(cfg)
	}
	ctx, refused, notes := e.preToolUse(ctx, cfg, st, &call)
	if refused != nil && refused.deferred {
		return *refused, refused.encode()
	}
	startData := map[string]any{
		"tool_call_id": call.ID,
		"tool":         call.Name,
		"name":         call.Name,
		"command":      commandPreview(call.Name, call.Arguments),
		"arguments":    call.Arguments,
		"turn":         st.turn,
	}
	if via != "" {
		startData["via"] = via
	}
	e.emit(cfg, "tool.start", startData)
	watch := e.stopwatch(cfg)
	ctx, comments := withComments(context.WithValue(ctx, callIDKey{}, call.ID))
	byHook := refused != nil
	ctx, out := e.decidedCall(ctx, cfg, &call, refused, func(ctx context.Context) toolResult { return safeDispatch(ctx, cfg, st, call) })
	took := watch().Milliseconds()
	cfg.Telemetry.Working()
	countCall(cfg, call, out)
	most := e.toolOutputBudget(cfg)
	if call.Name == "bash" {
		most = 2*e.bashOutputBudget(cfg) + 4096 // its output is cut already; here it is JSON
	}
	payload := out.encode()
	if !out.fitted {
		payload = capToolPayload(payload, most)
	}
	own := payload // what follows it is not the tool's
	tellOfCall(cfg, st, call, out, decider, mode, len(own), time.Duration(took)*time.Millisecond)
	if n := st.reply.repeats[call.ID]; n > 0 {
		payload = withRepeatNotice(payload, n)
		e.emit(cfg, "tool.repeated", map[string]any{"tool": call.Name, "count": n, "turn": st.turn})
	}
	if cfg.SettingsProblem != nil {
		if problem := cfg.SettingsProblem(); problem != "" {
			payload = withField(payload, "settings_notice", problem)
		}
	}
	comment := declinedFor(out)
	if len(*comments) > 0 {
		comment = strings.Join(*comments, "\n")
		payload = withField(payload, CommentField, ApprovedComment+comment)
	}
	endData := map[string]any{
		"tool_call_id": call.ID,
		"tool":         call.Name,
		"name":         call.Name,
		"is_error":     out.IsError,
		"duration_ms":  took,
		"turn":         st.turn,
		// A short human-readable outcome powers the ⎿ result line in
		// clients without shipping the whole payload.
		"summary": resultSummary(call.Name, out),
		// A short, line-numbered preview powers the reference's ⎿ block
		// under Write/Edit results. Bounded so the event stays small.
		"preview": resultPreview(call.Name, call.Arguments, out),
	}
	if via != "" {
		endData["via"] = via
	}
	for k, v := range shellPreview(call.Name, out) {
		endData[k] = v
	}
	if out.refused {
		// What the model was told, whole, for a client that reports refusals.
		endData["refused"], _ = out.Data["error"].(string)
		if byHook {
			endData["refused_by_hook"] = true
		}
		if out.refusal != nil {
			endData["refusal"] = out.refusal
		}
	}
	if out.Data["unsandboxed"] == true {
		endData["unsandboxed"] = true
	}
	if out.found != "" {
		lines, _ := endData["output"].([]string)
		endData["output"] = append(lines, out.found)
	}
	if comment != "" {
		endData["comment"] = comment
	}
	if shown := shownChanges(cfg, out.changes); shown != nil {
		endData["changes"] = shown
	}
	add := e.scopedFor(ctx, cfg, st, call, out)
	if len(add.notes) > 0 {
		lines, _ := endData["output"].([]string)
		endData["output"] = append(lines, add.notes...)
	}
	if add.skills != "" {
		endData["skills"] = true // a client's list of commands changes
	}
	e.emit(cfg, "tool.end", endData)
	more, output := e.postToolUse(ctx, cfg, st, call, &out, took)
	more = append(more, e.afterFiles(ctx, cfg, st, &call, &out)...)
	if output != nil {
		after := strings.TrimPrefix(payload, strings.TrimSuffix(own, "}"))
		payload = strings.TrimSuffix(capToolPayload(replacedOutput(output), most), "}") + after
		out.images = nil // they show the output too
	}
	notes = append(notes, more...)
	if add.text != "" {
		payload = withField(payload, scopedField, add.text)
	}
	if add.skills != "" {
		payload = withField(payload, skillsField, add.skills)
	}
	out.instructions = add.files
	return out, withHookNotes(payload, notes)
}

// safeDispatch runs a tool. One that panics fails like any other tool, and
// the run and the daemon go on.
func safeDispatch(ctx context.Context, cfg *Config, st *runState, call model.ToolCall) (out toolResult) {
	defer func() {
		if v := recover(); v != nil {
			path := cfg.Crashes.Panic("the tool "+call.Name, v, debug.Stack())
			slog.Error("a tool panicked", "tool", call.Name, "reason", crash.Reason(v), "log", path)
			out = errorResult("%s", crash.Sentence("this tool call", path))
		}
	}()
	return st.tools.dispatch(ctx, call, st.reply.cutOff)
}

// pendingCall is a tool call running alongside others.
type pendingCall struct {
	out     toolResult
	payload string
	done    chan struct{}
}

// parallelTool reports whether calls to the tool may run side by side.
func parallelTool(name string) bool {
	n := strings.ToLower(name)
	return n == "task" || n == "delegate"
}

// startParallel starts a turn's subagent calls together when there are
// several; it returns them by call id (nil when there is nothing to do).
func (e *EngineImpl) startParallel(ctx context.Context, cfg *Config, st *runState, calls []model.ToolCall) map[string]*pendingCall {
	n := 0
	for _, c := range calls {
		if parallelTool(c.Name) && !hookConcerns(cfg, c) && !asksAboutCall(cfg, c) && !judgesAgents(cfg) {
			n++
		}
	}
	if n < 2 {
		return nil
	}
	out := make(map[string]*pendingCall, n)
	for _, c := range calls {
		if !parallelTool(c.Name) || hookConcerns(cfg, c) || asksAboutCall(cfg, c) {
			continue
		}
		p := &pendingCall{done: make(chan struct{})}
		out[c.ID] = p
		go func(c model.ToolCall) {
			defer close(p.done)
			p.out, p.payload = e.runToolCall(ctx, cfg, st, c)
		}(c)
	}
	return out
}

// taskEffort is the reasoning effort of the run's next request.
func taskEffort(cfg *Config) string {
	want := wantedEffort(cfg)
	if cfg.EffortCap == nil {
		return want
	}
	id := agentModel(cfg)
	return config.CappedEffort(id, want, cfg.EffortCap(id))
}

// wantedEffort is what a skill or the task (metadata effort, --effort) asks for.
func wantedEffort(cfg *Config) string {
	if cfg.effort != "" {
		return cfg.effort
	}
	if cfg.Task == nil {
		return ""
	}
	level, _ := model.ReadEffort(cfg.Task.Metadata["effort"])
	return level
}

// awaitsAgents reports whether a run waits for its background agents before
// it ends: a subagent (its parent needs the whole answer) and a task whose
// client asked for it ("await_background_agents", sent by print mode).
// Interactive clients end the turn and are woken when an agent finishes.
func awaitsAgents(cfg *Config) bool {
	if cfg.Shells == nil || cfg.Session == nil || cfg.Task == nil {
		return false
	}
	return cfg.Task.ParentTaskID != "" || cfg.Task.Metadata["await_background_agents"] == "true"
}

// waitingAfter is how long a run waits for background work before it says so.
const waitingAfter = 5 * time.Second

// waitAgents is Shells.WaitAgents, and tells a print-mode client of a wait
// that takes long.
func (e *EngineImpl) waitAgents(ctx context.Context, cfg *Config, st *runState) bool {
	if cfg.Task.ParentTaskID == "" {
		told := time.AfterFunc(waitingAfter, func() {
			if n := cfg.Shells.Awaited(cfg.Session.ID); n > 0 {
				e.emit(cfg, "run.waiting", map[string]any{"count": n})
			}
		})
		defer told.Stop()
	}
	return e.waitWithin(ctx, cfg, st)
}

// heardOfAgents waits until a background agent ends, or a message comes, and
// adds that to the transcript. false: there is nothing to wait for. text is the
// answer that the run has.
func (e *EngineImpl) heardOfAgents(ctx context.Context, cfg *Config, st *runState, text string) bool {
	id, taskID := cfg.Session.ID, cfg.Task.ID
	waits := cfg.Shells.Awaited(id) > 0
	if waits {
		st.tr.SaveAsync() // it may take hours
	}
	for e.waitAgents(ctx, cfg, st) {
		heard, wrote := false, false
		if n := cfg.Shells.takeNotices(id, taskID, permissionMode(cfg), false); len(n.texts) > 0 {
			wrote = n.wrote
			st.tr.Append(n.entry(e.now(cfg)))
			e.showChannels(cfg, n.rows)
			heard = true
		}
		if msgs := cfg.Shells.TakeUserMessages(id, taskID); len(msgs) > 0 && e.deliverUserMessages(ctx, cfg, st, msgs) {
			st.repeat.reset()
			heard, wrote = true, true
		}
		if wrote && !waits {
			st.keepForParent(cfg, text)
		}
		if heard {
			return true
		}
	}
	return false
}

// answered keeps an answer that is not the run's last.
func (st *runState) answered(text string) {
	if strings.TrimSpace(text) != "" {
		st.earlier = append(st.earlier, text)
	}
}

// deliverUserMessages adds messages typed mid-turn to the transcript and
// tells clients they were read ("user.message"), so the TUI moves them from
// its queue into the conversation at this point. One a UserPromptSubmit hook
// blocks is dropped: clients are told so, the model is not. It reports
// whether any message reached the transcript.
func (e *EngineImpl) deliverUserMessages(ctx context.Context, cfg *Config, st *runState, msgs []UserMessage) bool {
	kept := make([]UserMessage, 0, len(msgs))
	add := ""
	for _, m := range msgs {
		more, blocked := e.promptHook(ctx, cfg, st, m.Text, nil)
		if blocked != "" && ctx.Err() == nil {
			e.emit(cfg, "user.message", map[string]any{"ids": []string{m.ID}, "texts": []string{m.Text}, "blocked": true, "reason": blocked})
			continue
		}
		kept = append(kept, m)
		if m.Shell {
			e.addShellOutput(cfg, st, m.Text, more)
			continue
		}
		add += more
	}
	if len(kept) == 0 {
		return false
	}
	var mentions, named []string
	if cfg.TypedHere {
		for _, m := range kept {
			mentions, named = append(mentions, m.FileMentions...), append(named, m.NamedFiles...)
		}
	}
	files, block, pictures := e.mentionFiles(ctx, cfg, st, mentions, named)
	ids, typed := make([]string, 0, len(kept)), make([]string, 0, len(kept))
	texts := make([]string, 0, len(kept))
	for _, m := range kept {
		if !m.NotTyped {
			cfg.Modes.hear(cfg.Judge, core.PersonsWords(m.Text))
			typed = append(typed, m.ID)
		}
		ids = append(ids, m.ID)
		texts = append(texts, m.Text)
	}
	if said := slices.DeleteFunc(slices.Clone(kept), func(m UserMessage) bool { return m.Shell }); len(said) > 0 {
		shown := make([]string, len(said))
		for i, m := range said {
			shown[i] = m.Text
		}
		st.tr.Append(TranscriptEntry{Role: model.RoleUser, Content: userMessageText(said) + add + block, Images: pictures, Timestamp: e.now(cfg),
			Shown: &core.Shown{Text: strings.Join(shown, "\n\n"), Files: files}})
	}
	data := map[string]any{"ids": ids, "texts": texts, "typed_ids": typed}
	if len(files) > 0 {
		data["files"] = files
	}
	e.emit(cfg, "user.message", data)
	for _, m := range kept {
		if !m.NotTyped {
			cfg.Telemetry.Prompted(m.Text, true)
		}
	}
	return true
}
