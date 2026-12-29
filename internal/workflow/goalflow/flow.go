package goalflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/workflow"
)

// Name is the workflow's registered name.
const Name = "goal_flow"

// MaxAttempts is the default idle-attempt budget per phase visit (PRD-023,
// settings goalFlow.maxPhaseAttempts); the working budget is three times
// it, and "Keep trying" can refill it MaxContinues times.
const (
	MaxAttempts  = 5
	MaxContinues = 3
)

// AttemptState counts the phase tasks of one phase visit that ended
// without a transition (PRD-023). It is persisted with the run, so a
// restart does not refill the budget.
type AttemptState struct {
	_          [0]func()
	Phase      string `json:"phase"`
	GoalID     string `json:"goal_id,omitempty"`
	Idle       int    `json:"idle"`    // no tool ran
	Working    int    `json:"working"` // tools ran, the turn ran out
	IdleLimit  int    `json:"idle_limit"`
	Continues  int    `json:"continues"`
	LastWorked bool   `json:"last_worked"`
	LastError  string `json:"last_error,omitempty"`
}

// MetaGoal labels a goal phase's task with the active goal's position,
// "3/7" (1-based, of the goals not deleted).
const MetaGoal = "workflow_goal"

// ContextVersion is the codec version of Context (022).
const ContextVersion = 1

// Context is the run's operational state (019 §5): persisted with the run,
// never written into the transcript.
type Context struct {
	Version            int          `json:"version"`
	Intent             string       `json:"intent"`
	State              State        `json:"state"`
	PhaseIteration     int          `json:"phase_iteration"`
	Attempts           AttemptState `json:"attempts"`
	ClarificationNotes string       `json:"clarification_notes,omitempty"`
	Goals              GoalList     `json:"goals"`
	Summary            string       `json:"summary,omitempty"`
	FilesAffected      []string     `json:"files_affected,omitempty"`
	FailReason         string       `json:"fail_reason,omitempty"`
	// Models are the per-phase models the run started with (PRD-026).
	Models map[string]string `json:"models,omitempty"`
	// Limits are the goal-list limits the run started with, so a restart
	// checks it against the same bounds (zero: DefaultLimits).
	Limits *Limits `json:"limits,omitempty"`
}

// Flow is one goal_flow run's instance. Its methods run under the run
// lock the driver holds (workflow.Instance); its turn tools take that lock
// themselves (Bind). Standalone, it has a lock of its own.
type Flow struct {
	lk  sync.Locker
	c   Context
	lim Limits
	// recorded is the transition recorded since the last After.
	recorded *recorded
	clock    func() time.Time
	newID    func() string
	// save, when bound, persists the run after every change the tools or
	// person make, and the change is rolled back when it fails (022).
	save func() error
	// batching defers saves inside a transition to its end.
	batching bool
	// stopCheck ends the running check; interrupted: a pause did (064).
	stopCheck   func()
	interrupted bool
	// emit, when bound, publishes an event no saved change implies.
	emit func(eventType string, data map[string]any)
}

type recorded struct {
	tool      string
	satisfied bool
	// checkFailed: the goal's check decided against it.
	checkFailed bool
}

// workflowImpl registers goal_flow.
type workflowImpl struct{}

func init() { workflow.Register(workflowImpl{}) }

func (workflowImpl) Name() string { return Name }

func (workflowImpl) Start(intent string, opts workflow.StartOptions) (workflow.Instance, error) {
	return New(intent, opts, LimitsFrom(opts.Limits))
}

// LimitsFrom overlays settings goalFlow.limits on DefaultLimits.
func LimitsFrom(g workflow.GoalLimits) Limits {
	l := DefaultLimits
	if g.MaxGoals > 0 {
		l.MaxGoals = g.MaxGoals
	}
	if g.MaxGoalText > 0 {
		l.MaxGoalText = g.MaxGoalText
	}
	if g.MaxReason > 0 {
		l.MaxReason = g.MaxReason
	}
	if g.MaxReceipts > 0 {
		l.MaxReceipts = g.MaxReceipts
	}
	return l
}

func (workflowImpl) Restore(raw json.RawMessage) (workflow.Instance, error) {
	return Restore(raw, DefaultLimits)
}

// New starts a flow at clarify, or decide_goals (SkipClarify), or
// implement_goal (an explicit goal list).
func New(intent string, opts workflow.StartOptions, lim Limits) (*Flow, error) {
	return newFlowWith(intent, opts, lim, func() string { return core.NewID(core.PrefixGoal) })
}

func newFlowWith(intent string, opts workflow.StartOptions, lim Limits, newID func() string) (*Flow, error) {
	intent = strings.TrimSpace(intent)
	if intent == "" {
		return nil, errors.New("intent is required")
	}
	f := &Flow{lk: &sync.Mutex{}, lim: lim, clock: core.Now, newID: newID}
	f.c = Context{Version: ContextVersion, Intent: intent, State: Clarify, PhaseIteration: 1}
	if opts.MaxPhaseAttempts > 0 {
		f.c.Attempts.IdleLimit = opts.MaxPhaseAttempts
	}
	for phase, m := range opts.Models {
		if m != "" {
			if f.c.Models == nil {
				f.c.Models = map[string]string{}
			}
			f.c.Models[phase] = m
		}
	}
	if lim != DefaultLimits {
		l := lim
		f.c.Limits = &l
	}
	switch {
	case len(opts.Goals) > 0:
		items := make([]any, len(opts.Goals))
		for i, g := range opts.Goals {
			items[i] = g
		}
		checks, terr := personChecks(opts.Checks, len(items))
		if terr != nil {
			return nil, terr
		}
		if terr := f.initGoals(items, "person", checks); terr != nil {
			return nil, errors.New(terr.Msg)
		}
		f.c.State = ImplementGoal
	case opts.SkipClarify:
		f.c.State = DecideGoals
	}
	f.resetAttempts()
	return f, nil
}

// Restore decodes a Snapshot and validates it.
func Restore(raw json.RawMessage, lim Limits) (*Flow, error) {
	var c Context
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errs.Errorf("goal_flow: decode context: %w", err)
	}
	if c.Version != ContextVersion {
		return nil, errs.Errorf("goal_flow: context version %d not supported", c.Version)
	}
	if !c.State.Valid() {
		return nil, errs.Errorf("goal_flow: unknown state %q", c.State)
	}
	if c.Limits != nil {
		lim = *c.Limits // the bounds the run started with
	}
	if err := c.Goals.Validate(lim); err != nil {
		return nil, errs.Errorf("goal_flow: %w", err)
	}
	if err := c.validateRequests(); err != nil {
		return nil, errs.Errorf("goal_flow: %w", err)
	}
	if c.Attempts.IdleLimit <= 0 {
		c.Attempts.IdleLimit = MaxAttempts
	}
	return &Flow{lk: &sync.Mutex{}, c: c, lim: lim, clock: core.Now, newID: func() string { return core.NewID(core.PrefixGoal) }}, nil
}

// validateRequests checks the codec rules that depend on the phase: a
// control request only while a goal phase runs (022 §5).
func (c *Context) validateRequests() error {
	if a := c.Goals.Active(); a != nil && a.ControlRequest != nil && c.State != ImplementGoal && c.State != VerifyGoal {
		return errs.Errorf("control request on %s while in %s", a.ID, c.State)
	}
	if (c.State == Summarize || c.State == Complete) && c.Goals.Unresolved() > 0 {
		return errs.Errorf("state %s with %d unresolved goals", c.State, c.Goals.Unresolved())
	}
	return nil
}

// Bind gives the flow the driver's run lock and save function.
func (f *Flow) Bind(lock sync.Locker, save func() error) {
	f.lk, f.save = lock, save
}

// SetPersist installs a save function without changing the lock (tests).
func (f *Flow) SetPersist(fn func(json.RawMessage) error) {
	f.save = func() error {
		raw, err := json.Marshal(f.c)
		if err != nil {
			return err
		}
		return fn(raw)
	}
}

// Context returns a deep copy of the run's context.
func (f *Flow) Context() Context {
	c := f.c
	c.Goals = f.c.Goals.clone()
	c.FilesAffected = append([]string(nil), f.c.FilesAffected...)
	return c
}

func (f *Flow) Phase() string  { return string(f.c.State) }
func (f *Flow) Iteration() int { return f.c.PhaseIteration }

// Attempt is the 1-based number of the next phase task in this visit.
func (f *Flow) Attempt() int { return f.c.Attempts.Idle + f.c.Attempts.Working + 1 }

// Snapshot is the context as JSON.
func (f *Flow) Snapshot() (json.RawMessage, error) {
	return json.Marshal(f.c)
}

// Resumed starts the current phase's attempts afresh (a failed run that
// is resumed gets a fresh budget, 023 §4).
func (f *Flow) Resumed() {
	if f.c.FailReason != "" {
		f.c.Attempts.Idle, f.c.Attempts.Working = 0, 0
		f.resetCheckCounts()
	}
	f.c.FailReason = ""
}

// resetAttempts starts a new phase visit's budget.
func (f *Flow) resetAttempts() {
	goal := ""
	if a := f.c.Goals.Active(); a != nil && (f.c.State == ImplementGoal || f.c.State == VerifyGoal) {
		goal = a.ID
	}
	limit := f.c.Attempts.IdleLimit
	if limit <= 0 {
		limit = MaxAttempts
	}
	if f.c.Attempts.Phase == string(f.c.State) && f.c.Attempts.GoalID == goal {
		return
	}
	f.c.Attempts = AttemptState{Phase: string(f.c.State), GoalID: goal, IdleLimit: limit}
}

// Spec is the next task for the current phase.
func (f *Flow) Spec() (workflow.PhaseSpec, error) {
	if v, err := f.finalizeActiveControl(); err != nil {
		return workflow.PhaseSpec{}, err
	} else if v.Done {
		return workflow.PhaseSpec{}, errors.New("goal_flow: the run is complete")
	}
	s := f.c.State
	info, ok := phases[s]
	if !ok {
		return workflow.PhaseSpec{}, errs.Errorf("goal_flow: no phase runs in state %s", s)
	}
	if (s == ImplementGoal || s == VerifyGoal) && f.c.Goals.Active() == nil {
		// Entering a goal phase with no active goal (after a control or a
		// person's edit): pick the next one, or summarize.
		if !f.c.Goals.activateNext() {
			f.enter(Summarize)
			s, info = Summarize, phases[Summarize]
		}
		f.resetAttempts()
	}
	spec := workflow.PhaseSpec{
		Phase:        string(s),
		SystemPrompt: systemPrompt(f.c.Intent, s),
		Tools:        f.tools(s),
		Model:        f.c.Models[string(s)],
	}
	if info.plan {
		spec.ModeCeiling = core.PermPlan
	}
	if g := f.c.Goals.Active(); g != nil && (s == ImplementGoal || s == VerifyGoal) {
		// For clients: the agents hub row's "goal 3/7".
		spec.Labels = map[string]string{MetaGoal: fmt.Sprintf("%d/%d", f.c.Goals.position(g.ID), f.c.Goals.Live())}
	}
	if a := f.c.Attempts; a.Idle+a.Working > 0 {
		spec.Input = reminder(s, a)
	} else {
		spec.Input = f.opening(s)
	}
	return spec, nil
}

// opening is the phase's first message: its dynamic artefacts.
func (f *Flow) opening(s State) string {
	l := &f.c.Goals
	switch s {
	case Clarify:
		return "Intent:\n" + f.c.Intent
	case DecideGoals:
		notes := f.c.ClarificationNotes
		if notes == "" {
			notes = "(none: clarification was skipped)"
		}
		return "Intent:\n" + f.c.Intent + "\n\nClarification notes:\n" + notes
	case ImplementGoal:
		g := l.Active()
		return fmt.Sprintf("Goal %d of %d: %s%s\n\nPrior attempts for this goal: %d%s\n\n%s",
			l.position(g.ID), l.Live(), g.Text, checkLine(g), g.Attempts, priorEvidence(g), l.Render(false))
	case VerifyGoal:
		g := l.Active()
		files := "(none claimed)"
		if len(g.Files) > 0 {
			files = strings.Join(g.Files, ", ")
		}
		return fmt.Sprintf("Verify goal %d of %d: %s%s\n\nImplementation summary:\n%s\n\nFiles claimed: %s\n\n%s",
			l.position(g.ID), l.Live(), g.Text, checkLine(g), g.ImplementationSummary, files, l.Render(false))
	case Summarize:
		var b calls.Builder
		b.WriteString("Summarize the run.\n\n")
		for i := range l.Goals {
			g := &l.Goals[i]
			fmt.Fprintf(&b, "- [%s] [%s] %s", g.ID, g.Status, oneLine(g.Text))
			if g.Reason != "" {
				fmt.Fprintf(&b, " (reason: %s)", oneLine(g.Reason))
			}
			if g.personCheck() && (g.Status == GoalSkipped || g.Status == GoalDeleted) {
				fmt.Fprintf(&b, " (%s with the person's check not passed)", g.Status)
			}
			if len(g.Files) > 0 {
				fmt.Fprintf(&b, " files: %s", strings.Join(g.Files, ", "))
			}
			b.WriteString("\n")
		}
		b.WriteString(l.Render(false))
		return b.String()
	}
	return ""
}

func priorEvidence(g *Goal) string {
	if g.VerificationEvidence == "" {
		return ""
	}
	return "\n\nThe last verification found the goal not yet satisfied:\n" + g.VerificationEvidence
}

// After handles a finished task: a transition its tool recorded (already
// saved: the tool's save is the durable boundary), a control requested on
// the active goal, or an attempt without a transition.
func (f *Flow) After(out workflow.PhaseOutcome) (workflow.Verdict, error) {
	rec := f.recorded
	f.recorded = nil
	interrupted := f.interrupted
	f.interrupted = false
	if rec != nil {
		if f.c.State == Complete {
			return workflow.Verdict{Done: true}, nil
		}
		if a := f.c.Goals.Active(); rec.checkFailed && a != nil && a.ControlRequest == nil {
			if why := f.checkStuck(); why != "" {
				return f.askAboutCheck(why)
			}
		}
		return workflow.Verdict{}, nil
	}
	if a := f.c.Goals.Active(); a != nil && a.ControlRequest != nil {
		// A control of the active goal ends (or cancels) the turn; apply it
		// now, exactly once (021 §3).
		return f.finalizeActiveControl()
	}
	if interrupted {
		return workflow.Verdict{}, nil // paused during a check: no attempt
	}
	if f.c.State == VerifyGoal && !out.Cancelled() {
		if why := f.checkStuck(); why != "" {
			return f.askAboutCheck(why)
		}
	}
	errText := strings.ToLower(out.Error)
	switch {
	case out.Cancelled():
		return workflow.Verdict{Pause: "cancelled"}, nil // no attempt counted
	case out.Person:
		return workflow.Verdict{}, nil // the person's own prompt is not an attempt
	case out.State == core.TaskFailed && (out.Failure == "rate_limit" || out.Failure == "" && (strings.Contains(errText, "429") || strings.Contains(errText, "rate limit"))):
		return workflow.Verdict{Pause: "rate_limited", Detail: out.Error, Wait: true, After: out.RetryAt}, nil
	case out.State == core.TaskFailed && model.Passes(out.Failure):
		return workflow.Verdict{Pause: "provider_away", Detail: out.Error, Wait: true}, nil // not the phase's fault
	case out.State == core.TaskFailed && (out.Failure == "authentication_failed" || out.Failure == "billing_error" || out.Failure == "model_not_found"):
		return workflow.Verdict{Pause: "provider_refused", Detail: out.Error}, nil // until the person mends it
	case out.State == core.TaskFailed && strings.Contains(errText, "permission rules of a settings file cannot be read"):
		return workflow.Verdict{Pause: "settings_unreadable"}, nil // another attempt would fail too
	}
	a := &f.c.Attempts
	worked := out.ToolsRan > 0 && out.State != core.TaskFailed || strings.Contains(errText, "max turns")
	if out.State == core.TaskFailed && !strings.Contains(errText, "max turns") {
		a.LastError = out.Error
		worked = false
	}
	if worked {
		a.Working++
	} else {
		a.Idle++
	}
	a.LastWorked = worked
	if a.Idle >= a.IdleLimit || a.Working >= 3*a.IdleLimit {
		return f.giveUp()
	}
	return workflow.Verdict{}, f.saved()
}

// giveUp builds the give-up decision (023 §4): a question for the person
// while "Keep trying" answers remain, else failure.
func (f *Flow) giveUp() (workflow.Verdict, error) {
	a := f.c.Attempts
	info := phases[f.c.State]
	name := strings.TrimSuffix(strings.ReplaceAll(string(f.c.State), "_goal", ""), "_goals")
	reason := fmt.Sprintf("%s phase ended %d times without calling %s()", name, a.Idle, info.tool)
	if a.Working >= 3*a.IdleLimit {
		reason = fmt.Sprintf("%s phase kept working for %d attempts without calling %s()", name, a.Working, info.tool)
	}
	reason += " (" + progressLine(&f.c.Goals) + ")"
	f.c.FailReason = reason
	if a.Continues >= MaxContinues {
		return workflow.Verdict{Fail: "gave_up"}, f.saved()
	}
	return workflow.Verdict{Ask: f.giveUpQuestion(reason)}, f.saved()
}

// Pending is the give-up question that was open when the daemon stopped.
func (f *Flow) Pending() *core.Question {
	if f.c.FailReason == "" {
		return nil
	}
	return f.giveUpQuestion(f.c.FailReason)
}

// Answers to the give-up question.
const (
	GiveUpKeep = "Keep trying"
	GiveUpSkip = "Skip this goal"
	GiveUpStop = "Stop and save the run"
)

// Decide applies the person's answer to the give-up question; anything
// that is not Keep trying or Skip stops the run (failed, resumable).
func (f *Flow) Decide(answer string) (workflow.Verdict, error) {
	switch answer {
	case GiveUpKeep:
		if f.checkStuck() == "" {
			// A person who keeps a check going is asked again each time; the
			// limit is for phases that never call their tool.
			f.c.Attempts.Continues++
		}
		f.resetCheckCounts()
		f.c.Attempts.Idle, f.c.Attempts.Working = 0, 0
		f.c.FailReason = ""
		return workflow.Verdict{}, f.saved()
	case GiveUpSkip:
		if act := f.c.Goals.Active(); act != nil && (f.c.State == ImplementGoal || f.c.State == VerifyGoal) {
			if _, merr := f.control("skip", act.ID, "Skipped by the person after the phase gave up.", "person"); merr != nil {
				return workflow.Verdict{}, merr
			}
			f.c.FailReason = ""
			return f.finalizeActiveControl()
		}
	}
	return workflow.Verdict{Fail: "gave_up"}, f.saved()
}

func progressLine(l *GoalList) string {
	c := l.Counts()
	var parts []string
	for _, s := range []GoalStatus{GoalVerified, GoalActive, GoalPending, GoalPostponed, GoalSkipped} {
		if c[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[s], s))
		}
	}
	if len(parts) == 0 {
		return "goals: none yet"
	}
	return "goals: " + strings.Join(parts, ", ")
}

// saved persists the flow when bound.
//
//go:noinline
func (f *Flow) saved() error {
	if f.save == nil || f.batching {
		return nil
	}
	return f.save()
}

// enter moves to state s and starts a new visit's attempts.
//
//go:noinline
func (f *Flow) enter(s State) {
	f.c.State = s
	f.c.PhaseIteration++
	f.c.Attempts.Phase = "" // force a reset
	f.resetAttempts()
}

// Errors of person-side mutations; the API maps them.
var (
	ErrStaleRevision = errors.New("goal list revision is stale")
	ErrRunFinished   = errors.New("the run has finished")
)

// MutationError is a rejected mutation with its code and fix.
type MutationError struct{ Code, Msg, Fix string }

func (e *MutationError) Error() string { return e.Code + ": " + e.Msg }

// reject is a refused mutation. Not inlined: a copy in each of its calls costs
// binary size, and only refusals come here.
//
//go:noinline
func reject(code, msg, fix string) *MutationError {
	return &MutationError{Code: code, Msg: clip(msg), Fix: clip(fix)}
}

func clip(s string) string {
	if r := []rune(s); len(r) > 512 {
		return string(r[:509]) + "..."
	}
	return s
}

// mutate is the one atomic mutation path (020 §4), under the run lock:
// apply, validate, revision and receipt, persist; any failure restores the
// snapshot exactly.
func (f *Flow) mutate(src string, fn func(l *GoalList) (*MutationReceipt, *MutationError)) (*MutationReceipt, *MutationError) {
	snap := f.c.Goals.clone()
	r, merr := fn(&f.c.Goals)
	if merr == nil {
		if err := f.c.Goals.Validate(f.lim); err != nil {
			merr = reject("goal_list_invalid", err.Error(), "Report this; the list was not changed.")
		}
	}
	if merr != nil {
		f.c.Goals = snap
		return nil, merr
	}
	l := &f.c.Goals
	if r.Operation == OpSkip || r.Operation == OpDelete {
		if i := l.Index(r.GoalID); i >= 0 {
			r.HadPersonCheck = l.Goals[i].personCheck()
		}
	}
	l.Revision++
	r.Revision, r.Source, r.Phase, r.At, r.ActiveGoalID = l.Revision, src, string(f.c.State), f.clock(), l.ActiveID
	l.Receipts = append(l.Receipts, *r)
	if n := len(l.Receipts) - f.lim.MaxReceipts; n > 0 && f.lim.MaxReceipts > 0 {
		l.Receipts = append([]MutationReceipt(nil), l.Receipts[n:]...)
	}
	if err := f.saved(); err != nil {
		f.c.Goals = snap
		return nil, storeErr(err)
	}
	return r, nil
}

// storeErr is a failed save as a rejection.
func storeErr(err error) *MutationError {
	code := "goal_store_unavailable"
	if strings.Contains(err.Error(), "owner") {
		code = "goal_owner_conflict"
	}
	return reject(code, "the goal list could not be saved: "+err.Error(), "Try again; if it keeps failing, continue the current goal.")
}

// cloneContext is a deep copy, for rolling a transition back.
func (c Context) clone() Context {
	d := c
	d.Goals = c.Goals.clone()
	d.FilesAffected = append([]string(nil), c.FilesAffected...)
	return d
}

// checkText validates goal text: rejected, never truncated.
func (f *Flow) checkText(text string) (string, *MutationError) {
	t := strings.TrimSpace(text)
	if t == "" {
		return "", reject("goal_text_empty", "the goal text is empty", "Pass the goal as a non-empty string.")
	}
	if n := len([]rune(t)); n > f.lim.MaxGoalText {
		return "", reject("goal_text_too_long", fmt.Sprintf("the goal text is %d characters; the limit is %d", n, f.lim.MaxGoalText), "Shorten the goal, or split it into several goals.")
	}
	return t, nil
}

// rawIndex maps a 0-based position among goals that are not deleted to an
// index into Goals (len for the end).
func (l *GoalList) rawIndex(pos int) int {
	n := 0
	for i := range l.Goals {
		if l.Goals[i].Status == GoalDeleted {
			continue
		}
		if n == pos {
			return i
		}
		n++
	}
	return len(l.Goals)
}

// insert adds a pending goal at a 0-based position (nil: the end), with a
// check when c is set.
func (f *Flow) insert(text string, pos *int, by, src string, c *Check) (*MutationReceipt, *MutationError) {
	t, merr := f.checkText(text)
	if merr != nil {
		return nil, merr
	}
	return f.mutate(src, func(l *GoalList) (*MutationReceipt, *MutationError) {
		if len(l.Goals) >= f.lim.MaxGoals {
			return nil, reject("goal_list_limit_reached", fmt.Sprintf("the list holds the maximum of %d goals", f.lim.MaxGoals), "Finish, skip or delete goals before adding more.")
		}
		live := l.Live()
		at, op := len(l.Goals), "append"
		if pos != nil {
			if *pos < 0 || *pos > live {
				return nil, reject("goal_index_invalid", fmt.Sprintf("index %d is outside 0..%d", *pos, live), fmt.Sprintf("Use a zero-based index from 0 to %d (%d appends).", live, live))
			}
			at, op = l.rawIndex(*pos), "insert"
		}
		g := Goal{ID: f.newID(), Text: t, Status: GoalPending, CreatedRevision: l.Revision + 1, CreatedBy: by, Check: c}
		l.Goals = append(l.Goals, Goal{})
		copy(l.Goals[at+1:], l.Goals[at:])
		l.Goals[at] = g
		return &MutationReceipt{Operation: op, GoalID: g.ID, Index: l.position(g.ID) - 1, NewStatus: string(GoalPending)}, nil
	})
}

// initGoals is finalize_goals' create: fresh ids, the first goal active.
// checks are the person's, by index; the model's come inside its items.
func (f *Flow) initGoals(items []any, by string, checks map[int]*Check) *MutationError {
	if len(items) == 0 {
		return reject("goals_empty", "the goal list is empty", "Pass at least one concrete, testable goal.")
	}
	if len(items) > f.lim.MaxGoals {
		return reject("goal_list_limit_reached", fmt.Sprintf("%d goals exceed the limit of %d", len(items), f.lim.MaxGoals), "Merge related goals into fewer, larger ones.")
	}
	var texts []string
	var bad []string
	for i, it := range items {
		var s string
		switch v := it.(type) {
		case string:
			s = v
		case map[string]any:
			if _, given := v["source"]; given {
				return reject("goal_item_invalid", fmt.Sprintf("goal at index %d has a source field", i), "Pass text and, optionally, check; the source is not yours to give.")
			}
			if raw, given := v["check"]; given {
				cmd, ok := raw.(string)
				if !ok {
					return reject("check_invalid", fmt.Sprintf("the check of the goal at index %d is not a string", i), "Pass check as one shell command, or leave it out.")
				}
				c, merr := modelCheck(&cmd)
				if merr != nil {
					return merr
				}
				if checks == nil {
					checks = map[int]*Check{}
				}
				checks[i] = c
			}
			for _, k := range []string{"text", "goal", "description"} {
				if t, ok := v[k].(string); ok {
					s = t
					break
				}
			}
		}
		if strings.TrimSpace(s) == "" {
			bad = append(bad, fmt.Sprint(i))
			continue
		}
		texts = append(texts, strings.TrimSpace(s))
	}
	if len(bad) > 0 {
		return reject("goal_item_invalid", "goals at indexes "+strings.Join(bad, ", ")+" are not non-empty strings", "Pass each goal as a non-empty string, or an object with a text field.")
	}
	for i, t := range texts {
		if n := len([]rune(t)); n > f.lim.MaxGoalText {
			return reject("goal_text_too_long", fmt.Sprintf("goal at index %d is %d characters; the limit is %d", i, n, f.lim.MaxGoalText), "Shorten it, or split it into several goals.")
		}
	}
	_, merr := f.mutate(srcOf(by), func(l *GoalList) (*MutationReceipt, *MutationError) {
		l.Goals = nil
		for i, t := range texts {
			l.Goals = append(l.Goals, Goal{ID: f.newID(), Text: t, Status: GoalPending, CreatedRevision: l.Revision + 1, CreatedBy: by, Check: checks[i]})
		}
		l.activateNext()
		return &MutationReceipt{Operation: "finalize", GoalID: l.ActiveID, NewStatus: string(GoalActive)}, nil
	})
	return merr
}

func srcOf(by string) string {
	if by == "person" {
		return "person"
	}
	return "model"
}

// checkRevision answers ErrStaleRevision when ifMatch is set and stale.
func (f *Flow) checkRevision(ifMatch *int64) error {
	if ifMatch != nil && *ifMatch != f.c.Goals.Revision {
		return errs.Errorf("%w: the list is at revision %d", ErrStaleRevision, f.c.Goals.Revision)
	}
	if f.c.State == Complete {
		return ErrRunFinished
	}
	return nil
}

// AddGoal is the person's create (020 §3): a pending goal at a 0-based
// position, or the end. ifMatch, when set, must be the current revision.
func (f *Flow) AddGoal(text string, pos *int, ifMatch *int64) (*MutationReceipt, error) {
	return f.AddGoalWithCheck(text, pos, nil, ifMatch)
}

// AddGoalWithCheck is AddGoal with the person's check (nil: none).
func (f *Flow) AddGoalWithCheck(text string, pos *int, check *workflow.Check, ifMatch *int64) (*MutationReceipt, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	var c *Check
	if check != nil {
		var merr *MutationError
		if c, merr = newCheck(check.Command, check.TimeoutSeconds, "person"); merr != nil {
			return nil, merr
		}
	}
	r, merr := f.insert(text, pos, "person", "person", c)
	if merr != nil {
		return nil, merr
	}
	return r, nil
}

// EditGoal changes a pending or postponed goal's text.
func (f *Flow) EditGoal(id, text string, ifMatch *int64) (*MutationReceipt, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	t, merr := f.checkText(text)
	if merr != nil {
		return nil, merr
	}
	r, merr := f.mutate("person", func(l *GoalList) (*MutationReceipt, *MutationError) {
		i := l.Index(id)
		if i < 0 {
			return nil, reject("goal_id_invalid", "no goal "+id, "Use a goal_id from the list.")
		}
		g := &l.Goals[i]
		if g.Status != GoalPending && g.Status != GoalPostponed {
			return nil, reject("goal_not_editable", "goal "+id+" is "+string(g.Status)+"; only pending and postponed goals can be edited", "Skip it and add a new goal instead.")
		}
		g.Text = t
		return &MutationReceipt{Operation: "edit", GoalID: id, Index: l.position(id) - 1}, nil
	})
	if merr != nil {
		return nil, merr
	}
	return r, nil
}

// MoveGoal moves a non-terminal goal to a 0-based position; the active goal
// stays active wherever it moves.
func (f *Flow) MoveGoal(id string, pos int, ifMatch *int64) (*MutationReceipt, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	r, merr := f.mutate("person", func(l *GoalList) (*MutationReceipt, *MutationError) {
		i := l.Index(id)
		if i < 0 {
			return nil, reject("goal_id_invalid", "no goal "+id, "Use a goal_id from the list.")
		}
		if l.Goals[i].Status.Terminal() {
			return nil, reject("terminal", "goal "+id+" is "+string(l.Goals[i].Status), "Only unresolved goals can move.")
		}
		live := l.Live()
		if pos < 0 || pos >= live {
			return nil, reject("goal_index_invalid", fmt.Sprintf("index %d is outside 0..%d", pos, live-1), "Use a zero-based position in the list.")
		}
		g := l.Goals[i]
		l.Goals = append(l.Goals[:i], l.Goals[i+1:]...)
		at := l.rawIndex(pos)
		l.Goals = append(l.Goals, Goal{})
		copy(l.Goals[at+1:], l.Goals[at:])
		l.Goals[at] = g
		return &MutationReceipt{Operation: "move", GoalID: id, Index: pos}, nil
	})
	if merr != nil {
		return nil, merr
	}
	return r, nil
}
