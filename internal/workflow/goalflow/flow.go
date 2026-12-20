package goalflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/workflow"
)

// Name is the workflow's registered name.
const Name = "goal_flow"

// MaxAttempts is how many phase tasks may end without a transition before
// the run fails (resumably). PRD-023 replaces this with reminders and a
// give-up question.
const MaxAttempts = 5

// ContextVersion is the codec version of Context (022).
const ContextVersion = 1

// Context is the run's operational state (019 §5): persisted with the run,
// never written into the transcript.
type Context struct {
	Version            int      `json:"version"`
	Intent             string   `json:"intent"`
	State              State    `json:"state"`
	PhaseIteration     int      `json:"phase_iteration"`
	PhaseAttempt       int      `json:"phase_attempt"`
	ClarificationNotes string   `json:"clarification_notes,omitempty"`
	Goals              GoalList `json:"goals"`
	Summary            string   `json:"summary,omitempty"`
	FilesAffected      []string `json:"files_affected,omitempty"`
	FailReason         string   `json:"fail_reason,omitempty"`
}

// Flow is one goal_flow run's instance. Safe for concurrent use.
type Flow struct {
	mu  sync.Mutex
	c   Context
	lim Limits
	// recorded is the transition recorded since the last After.
	recorded *recorded
	clock    func() time.Time
	newID    func() string
	// persist, when set, stores the context after each goal mutation and
	// rejects the mutation when it fails (022).
	persist func(json.RawMessage) error
}

type recorded struct {
	tool      string
	satisfied bool
}

// workflowImpl registers goal_flow.
type workflowImpl struct{}

func init() { workflow.Register(workflowImpl{}) }

func (workflowImpl) Name() string { return Name }

func (workflowImpl) Start(intent string, opts workflow.StartOptions) (workflow.Instance, error) {
	return New(intent, opts, DefaultLimits)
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
	f := &Flow{lim: lim, clock: core.Now, newID: newID}
	f.c = Context{Version: ContextVersion, Intent: intent, State: Clarify, PhaseIteration: 1, PhaseAttempt: 1}
	switch {
	case len(opts.Goals) > 0:
		items := make([]any, len(opts.Goals))
		for i, g := range opts.Goals {
			items[i] = g
		}
		if terr := f.initGoals(items, "person"); terr != nil {
			return nil, errors.New(terr.Msg)
		}
		f.c.State = ImplementGoal
	case opts.SkipClarify:
		f.c.State = DecideGoals
	}
	return f, nil
}

// Restore decodes a Snapshot and validates it.
func Restore(raw json.RawMessage, lim Limits) (*Flow, error) {
	var c Context
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("goal_flow: decode context: %w", err)
	}
	if c.Version != ContextVersion {
		return nil, fmt.Errorf("goal_flow: context version %d not supported", c.Version)
	}
	if !c.State.Valid() {
		return nil, fmt.Errorf("goal_flow: unknown state %q", c.State)
	}
	if err := c.Goals.Validate(lim); err != nil {
		return nil, fmt.Errorf("goal_flow: %w", err)
	}
	return &Flow{c: c, lim: lim, clock: core.Now, newID: func() string { return core.NewID(core.PrefixGoal) }}, nil
}

// SetPersist installs the persistence hook goal mutations go through.
func (f *Flow) SetPersist(fn func(json.RawMessage) error) {
	f.mu.Lock()
	f.persist = fn
	f.mu.Unlock()
}

// Context returns a deep copy of the run's context.
func (f *Flow) Context() Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.c
	c.Goals = f.c.Goals.clone()
	c.FilesAffected = append([]string(nil), f.c.FilesAffected...)
	return c
}

func (f *Flow) Phase() string  { f.mu.Lock(); defer f.mu.Unlock(); return string(f.c.State) }
func (f *Flow) Iteration() int { f.mu.Lock(); defer f.mu.Unlock(); return f.c.PhaseIteration }
func (f *Flow) Attempt() int   { f.mu.Lock(); defer f.mu.Unlock(); return f.c.PhaseAttempt }

// Snapshot is the context as JSON.
func (f *Flow) Snapshot() (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return json.Marshal(f.c)
}

// Resumed starts the current phase's attempts afresh.
func (f *Flow) Resumed() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.c.PhaseAttempt = 1
	f.c.FailReason = ""
}

// Spec is the next task for the current phase.
func (f *Flow) Spec() (workflow.PhaseSpec, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.c.State
	info, ok := phases[s]
	if !ok {
		return workflow.PhaseSpec{}, fmt.Errorf("goal_flow: no phase runs in state %s", s)
	}
	if (s == ImplementGoal || s == VerifyGoal) && f.c.Goals.Active() == nil {
		// Entering a goal phase with no active goal (after a control or a
		// person's edit): pick the next one, or summarize.
		if !f.c.Goals.activateNext() {
			f.enter(Summarize)
			s, info = Summarize, phases[Summarize]
		}
	}
	spec := workflow.PhaseSpec{
		Phase:        string(s),
		SystemPrompt: systemPrompt(f.c.Intent, s),
		MaxTurns:     info.maxTurns,
		Tools:        f.tools(s),
	}
	if info.plan {
		spec.ModeCeiling = core.PermPlan
	}
	if f.c.PhaseAttempt > 1 {
		spec.Input = reminder(s, f.c.PhaseAttempt, MaxAttempts)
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
		return fmt.Sprintf("Goal %d of %d: %s\n\nPrior attempts for this goal: %d%s\n\n%s",
			l.position(g.ID), l.Live(), g.Text, g.Attempts, priorEvidence(g), l.Render(false))
	case VerifyGoal:
		g := l.Active()
		files := "(none claimed)"
		if len(g.Files) > 0 {
			files = strings.Join(g.Files, ", ")
		}
		return fmt.Sprintf("Verify goal %d of %d: %s\n\nImplementation summary:\n%s\n\nFiles claimed: %s\n\n%s",
			l.position(g.ID), l.Live(), g.Text, g.ImplementationSummary, files, l.Render(false))
	case Summarize:
		var b strings.Builder
		b.WriteString("Summarize the run.\n\n")
		for i := range l.Goals {
			g := &l.Goals[i]
			fmt.Fprintf(&b, "- [%s] [%s] %s", g.ID, g.Status, oneLine(g.Text))
			if g.Reason != "" {
				fmt.Fprintf(&b, " (reason: %s)", oneLine(g.Reason))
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

// After applies a finished task's recorded transition, or counts an
// attempt without one.
func (f *Flow) After(out workflow.PhaseOutcome) (workflow.Verdict, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.recorded
	f.recorded = nil
	if rec != nil {
		// A successful transition tool is the durable boundary, whatever
		// happened to the task after it.
		var next State
		switch f.c.State {
		case Clarify:
			next = DecideGoals
		case DecideGoals:
			next = ImplementGoal
		case ImplementGoal:
			next = VerifyGoal
		case VerifyGoal:
			next = ImplementGoal
			if rec.satisfied && f.c.Goals.ActiveID == "" {
				next = Summarize
			}
		case Summarize:
			next = Complete
		}
		if _, err := f.c.State.TransitionTo(next); err != nil {
			return workflow.Verdict{}, err
		}
		f.enter(next)
		if next == Complete {
			return workflow.Verdict{Done: true}, nil
		}
		return workflow.Verdict{}, nil
	}
	switch {
	case out.Cancelled():
		return workflow.Verdict{Pause: "cancelled"}, nil // no attempt counted
	case out.Person:
		return workflow.Verdict{}, nil // the person's own prompt is not an attempt
	case out.State == core.TaskFailed && !strings.Contains(out.Error, "max turns"):
		return workflow.Verdict{Pause: "error"}, nil
	}
	f.c.PhaseAttempt++
	if f.c.PhaseAttempt > MaxAttempts {
		f.c.PhaseAttempt = MaxAttempts
		f.c.FailReason = fmt.Sprintf("the %s phase ended %d times without %s", f.c.State, MaxAttempts, phases[f.c.State].tool)
		return workflow.Verdict{Fail: "gave_up"}, nil
	}
	return workflow.Verdict{}, nil
}

// enter moves to state s and starts its attempts (f.mu held).
func (f *Flow) enter(s State) {
	f.c.State = s
	f.c.PhaseIteration++
	f.c.PhaseAttempt = 1
}

// Errors of person-side mutations; the API maps them.
var (
	ErrStaleRevision = errors.New("goal list revision is stale")
	ErrRunFinished   = errors.New("the run has finished")
)

// MutationError is a rejected mutation with its code and fix.
type MutationError struct{ Code, Msg, Fix string }

func (e *MutationError) Error() string { return e.Code + ": " + e.Msg }

func reject(code, msg, fix string) *MutationError {
	return &MutationError{Code: code, Msg: clip(msg), Fix: clip(fix)}
}

func clip(s string) string {
	if r := []rune(s); len(r) > 512 {
		return string(r[:509]) + "..."
	}
	return s
}

// mutate is the one atomic mutation path (020 §4), f.mu held: snapshot,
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
	l.Revision++
	r.Revision, r.Source, r.Phase, r.At, r.ActiveGoalID = l.Revision, src, string(f.c.State), f.clock(), l.ActiveID
	l.Receipts = append(l.Receipts, *r)
	if n := len(l.Receipts) - f.lim.MaxReceipts; n > 0 && f.lim.MaxReceipts > 0 {
		l.Receipts = append([]MutationReceipt(nil), l.Receipts[n:]...)
	}
	if f.persist != nil {
		raw, err := json.Marshal(f.c)
		if err == nil {
			err = f.persist(raw)
		}
		if err != nil {
			f.c.Goals = snap
			code := "goal_store_unavailable"
			if strings.Contains(err.Error(), "owner") {
				code = "goal_owner_conflict"
			}
			return nil, reject(code, "the goal list could not be saved: "+err.Error(), "Try again; if it keeps failing, continue the current goal.")
		}
	}
	return r, nil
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

// insert adds a pending goal at a 0-based position (nil: the end).
func (f *Flow) insert(text string, pos *int, by, src string) (*MutationReceipt, *MutationError) {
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
		g := Goal{ID: f.newID(), Text: t, Status: GoalPending, CreatedRevision: l.Revision + 1, CreatedBy: by}
		l.Goals = append(l.Goals, Goal{})
		copy(l.Goals[at+1:], l.Goals[at:])
		l.Goals[at] = g
		return &MutationReceipt{Operation: op, GoalID: g.ID, Index: l.position(g.ID) - 1, NewStatus: string(GoalPending)}, nil
	})
}

// initGoals is finalize_goals' create: fresh ids, the first goal active.
func (f *Flow) initGoals(items []any, by string) *MutationError {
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
		for _, t := range texts {
			l.Goals = append(l.Goals, Goal{ID: f.newID(), Text: t, Status: GoalPending, CreatedRevision: l.Revision + 1, CreatedBy: by})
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
		return fmt.Errorf("%w: the list is at revision %d", ErrStaleRevision, f.c.Goals.Revision)
	}
	if f.c.State == Complete {
		return ErrRunFinished
	}
	return nil
}

// AddGoal is the person's create (020 §3): a pending goal at a 0-based
// position, or the end. ifMatch, when set, must be the current revision.
func (f *Flow) AddGoal(text string, pos *int, ifMatch *int64) (*MutationReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	r, merr := f.insert(text, pos, "person", "person")
	if merr != nil {
		return nil, merr
	}
	return r, nil
}

// EditGoal changes a pending or postponed goal's text.
func (f *Flow) EditGoal(id, text string, ifMatch *int64) (*MutationReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	f.mu.Lock()
	defer f.mu.Unlock()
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
