package goalflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow"
)

// Bounds of a goal's check (PRD-064). Out of range is rejected.
const (
	MaxCheckCommand     = 4096 // characters
	DefaultCheckTimeout = 300  // seconds
	MaxCheckTimeout     = 1800
	// maxCheckNotRun consecutive checks that could not run ask the give-up
	// question; failed ones use the phase's attempt limit.
	maxCheckNotRun = 3
	checkTailBytes = 4096
)

// Outcomes of a check.
const (
	CheckPassed = "passed"
	CheckFailed = "failed"
	CheckNotRun = "not_run"
)

// Check is a goal's shell command: while a goal has one, it is verified
// only when the command exits 0. Source is person or model, set by the code
// path that made it and never read from input.
type Check struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Source         string `json:"source"`
}

// CheckResult is the last recorded result of a goal's check. Failed and
// NotRun count consecutive results; a pass, a changed check or "Keep
// trying" resets them.
type CheckResult struct {
	_          [0]func()
	Outcome    string    `json:"outcome"`
	ExitCode   int       `json:"exit_code"`
	OutputTail string    `json:"output_tail,omitempty"`
	Reason     string    `json:"reason,omitempty"` // why it did not run
	DurationMS int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
	Failed     int       `json:"failed"`
	NotRun     int       `json:"not_run"`
}

func newCheck(command string, timeout *int, source string) (*Check, *MutationError) {
	c := &Check{Command: command, TimeoutSeconds: DefaultCheckTimeout, Source: source}
	if timeout != nil {
		c.TimeoutSeconds = *timeout
	}
	if err := c.validate(); err != nil {
		return nil, reject("check_invalid", err.Error(), fmt.Sprintf("Pass one shell command of 1 to %d characters and, optionally, a timeout of 1 to %d seconds.", MaxCheckCommand, MaxCheckTimeout))
	}
	return c, nil
}

func (c *Check) validate() error {
	if strings.TrimSpace(c.Command) == "" {
		return errs.Errorf("the check command is empty")
	}
	if n := utf8.RuneCountInString(c.Command); n > MaxCheckCommand {
		return errs.Errorf("the check command is %d characters; the limit is %d", n, MaxCheckCommand)
	}
	for _, r := range c.Command {
		// A terminal shows this command to the person who trusts it.
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return errs.Errorf("the check command contains a control character (%U)", r)
		}
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > MaxCheckTimeout {
		return errs.Errorf("the check timeout is %d seconds; it must be 1 to %d", c.TimeoutSeconds, MaxCheckTimeout)
	}
	if c.Source != "person" && c.Source != "model" {
		return errs.Errorf("unknown check source %q", c.Source)
	}
	return nil
}

// modelCheck is a check the model gives a goal it is creating.
//
//go:noinline
func modelCheck(command *string) (*Check, *MutationError) {
	if command == nil {
		return nil, nil
	}
	return newCheck(*command, nil, "model")
}

// personChecks are the checks of a start's goal list, by goal index.
func personChecks(in map[int]workflow.Check, goals int) (map[int]*Check, *MutationError) {
	out := map[int]*Check{}
	for i, c := range in {
		if i < 0 || i >= goals {
			return nil, reject("check_invalid", fmt.Sprintf("a check names goal %d of %d", i+1, goals), "Give each check with its goal.")
		}
		ck, merr := newCheck(c.Command, c.TimeoutSeconds, "person")
		if merr != nil {
			merr.Msg = fmt.Sprintf("goal %d: %s", i+1, merr.Msg)
			return nil, merr
		}
		out[i] = ck
	}
	return out, nil
}

func (g *Goal) personCheck() bool { return g.Check != nil && g.Check.Source == "person" }

// checkLine is what the goal phases' opening message adds for a check.
func checkLine(g *Goal) string {
	if g.Check == nil {
		return ""
	}
	return fmt.Sprintf("\nCheck (%s): %s", g.Check.Source, g.Check.Command)
}

// SetCheck is the person's: it sets or replaces the check of an unfinished
// goal, the active one included. A check already running is then stale. No
// tool reaches it.
func (f *Flow) SetCheck(id, command string, timeout *int, ifMatch *int64) (*MutationReceipt, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	c, merr := newCheck(command, timeout, "person")
	if merr != nil {
		return nil, merr
	}
	return f.changeCheck(id, c, "check_set")
}

// ClearCheck removes a goal's check; with none it changes nothing and
// returns no receipt.
func (f *Flow) ClearCheck(id string, ifMatch *int64) (*MutationReceipt, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	if i := f.c.Goals.Index(id); i >= 0 && f.c.Goals.Goals[i].Check == nil {
		return nil, nil
	}
	return f.changeCheck(id, nil, "check_cleared")
}

func (f *Flow) changeCheck(id string, c *Check, op string) (*MutationReceipt, error) {
	r, merr := f.mutate("person", func(l *GoalList) (*MutationReceipt, *MutationError) {
		i := l.Index(id)
		if i < 0 {
			return nil, reject("goal_id_invalid", "no goal "+id, "Use a goal_id from the list.")
		}
		g := &l.Goals[i]
		if g.Status.Terminal() {
			return nil, reject("terminal", "goal "+id+" is "+string(g.Status), "Only unfinished goals can have their check changed.")
		}
		g.Check, g.CheckResult = c, nil
		return &MutationReceipt{Operation: op, GoalID: id, Index: l.position(id) - 1}, nil
	})
	if merr != nil {
		return nil, merr
	}
	return r, nil
}

// BindEvents gives the flow a sink for events no saved change implies
// (goal.check_started). It is called with the run lock held.
func (f *Flow) BindEvents(emit func(eventType string, data map[string]any)) { f.emit = emit }

// Interrupt stops a running check because the run was paused or cancelled; its result
// is discarded and the turn ends without counting an attempt.
func (f *Flow) Interrupt() {
	if f.stopCheck != nil {
		f.interrupted = true
		f.stopCheck()
	}
}

// verdictArgs are verify_goal's arguments, validated.
type verdictArgs struct {
	satisfied bool
	evidence  string
}

func (f *Flow) verdictArgs(raw json.RawMessage) (verdictArgs, *MutationError) {
	var a struct {
		Satisfied *bool  `json:"satisfied"`
		Evidence  string `json:"evidence"`
	}
	if e := decode(raw, &a); e != nil {
		return verdictArgs{}, e
	}
	if a.Satisfied == nil {
		return verdictArgs{}, reject("satisfied_missing", "satisfied is required", "Pass satisfied as true or false.")
	}
	ev := strings.TrimSpace(a.Evidence)
	if ev == "" {
		return verdictArgs{}, reject("evidence_empty", "evidence is empty", "Say what you checked and what it showed.")
	}
	if n := len([]rune(ev)); n > f.lim.MaxSummary {
		return verdictArgs{}, reject("evidence_too_long", fmt.Sprintf("evidence is %d characters; the limit is %d", n, f.lim.MaxSummary), "Shorten the evidence.")
	}
	if f.c.Goals.Active() == nil {
		return verdictArgs{}, reject("no_active_goal", "there is no active goal", "Stop; the run moves on by itself.")
	}
	return verdictArgs{*a.Satisfied, ev}, nil
}

// verify is verify_goal. A goal with a check is verified in two steps: the
// command runs with the run lock released, so the run can be paused and the
// list edited meanwhile, and its result counts only if nothing it depends
// on has changed.
func (f *Flow) verify(ctx context.Context, g *guard, raw json.RawMessage, run runtime.CommandRunner) (map[string]any, bool) {
	f.lk.Lock()
	defer f.lk.Unlock()
	if g.checking {
		return fail(reject("check_running", "this goal's check is already running", "Stop; its result decides the verdict."))
	}
	if e := f.ready(g, "verify_goal"); e != nil {
		return fail(e)
	}
	a, e := f.verdictArgs(raw)
	if e != nil {
		return fail(e)
	}
	act := f.c.Goals.Active()
	if act.Check == nil || !a.satisfied {
		return f.commit(g, func() (map[string]any, *MutationError) { return f.verdict(a, nil) })
	}
	id, check, visit := act.ID, *act.Check, f.c.PhaseIteration
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	g.checking, f.stopCheck, f.interrupted = true, cancel, false
	if f.emit != nil {
		f.emit("goal.check_started", map[string]any{"goal_id": id, "index": f.c.Goals.position(id) - 1,
			"source": check.Source, "command": bound(check.Command), "timeout_seconds": check.TimeoutSeconds})
	}
	started := time.Now()
	res := func() (res runtime.CommandResult) {
		f.lk.Unlock()
		defer func() {
			f.lk.Lock()
			g.checking, f.stopCheck = false, nil
		}()
		if run == nil {
			return runtime.CommandResult{NotRun: "no command runner is available for this turn"}
		}
		return run(runCtx, check.Command, time.Duration(check.TimeoutSeconds)*time.Second)
	}()
	if res.Duration <= 0 {
		res.Duration = time.Since(started)
	}

	if f.interrupted {
		// Not an error, so that it ends the turn: the run goes no further.
		return map[string]any{"ok": false, "error_code": "check_interrupted",
			"message": "The run was paused or cancelled while the check ran. Nothing was recorded; the check runs again if the run resumes."}, false
	}
	if ctx.Err() != nil {
		return fail(reject("check_interrupted", "the turn was stopped while the check ran; nothing was recorded", "Stop."))
	}
	act = f.c.Goals.Active()
	if f.ready(g, "verify_goal") != nil || f.c.PhaseIteration != visit || act == nil || act.ID != id || act.Check == nil || *act.Check != check {
		return fail(reject("check_stale", "the goal, its check or the phase changed while the check ran; its result was discarded", "Call list_goals to see the list, then continue the current phase."))
	}
	cr := &CheckResult{ExitCode: res.ExitCode, OutputTail: tailText(res.Output, checkTailBytes), DurationMS: res.Duration.Milliseconds(), At: f.clock()}
	if p := act.CheckResult; p != nil {
		cr.Failed, cr.NotRun = p.Failed, p.NotRun
	}
	switch {
	case res.NotRun != "":
		cr.Outcome, cr.Reason, cr.ExitCode = CheckNotRun, res.NotRun, -1
	case res.ExitCode == 126:
		cr.Outcome, cr.Reason = CheckNotRun, "the command could not be executed (exit 126)"
	case res.ExitCode == 127:
		cr.Outcome, cr.Reason = CheckNotRun, "command not found (exit 127)"
	case res.ExitCode == 0:
		cr.Outcome, cr.Failed, cr.NotRun = CheckPassed, 0, 0
	default:
		cr.Outcome = CheckFailed
		cr.Failed++
	}
	if cr.Outcome == CheckNotRun {
		return f.checkNotRun(act, cr)
	}
	return f.commit(g, func() (map[string]any, *MutationError) { return f.verdict(a, cr) })
}

// checkNotRun records a check that gave no verdict; the phase stays open
// until the third in a row ends the turn for the give-up question.
func (f *Flow) checkNotRun(act *Goal, cr *CheckResult) (map[string]any, bool) {
	cr.NotRun++
	cr.Reason = clip(cr.Reason)
	prev := act.CheckResult
	act.CheckResult = cr
	if err := f.saved(); err != nil {
		act.CheckResult = prev
		return fail(storeErr(err))
	}
	data, _ := fail(reject("check_not_run", "the check did not run, so the goal is not verified: "+cr.Reason,
		"Remove what stopped the command if that is part of the work, then call verify_goal again; the check itself is not yours to change."))
	data["check"] = checkData(act.Check, cr)
	if cr.NotRun >= maxCheckNotRun {
		data["message"] = fmt.Sprintf("The check could not be run %d times. The person is asked what to do.", cr.NotRun)
		return data, false // ends the turn
	}
	return data, true
}

// verdict applies verify_goal's outcome inside a commit. With a check
// result, that decides, whatever the model said.
func (f *Flow) verdict(a verdictArgs, cr *CheckResult) (map[string]any, *MutationError) {
	act := f.c.Goals.Active()
	id, ev, satisfied := act.ID, a.evidence, a.satisfied
	var data map[string]any
	if cr != nil {
		act.CheckResult = cr
		took := time.Duration(cr.DurationMS) * time.Millisecond
		satisfied = cr.Outcome == CheckPassed
		if satisfied {
			ev += fmt.Sprintf("\nCheck (%s) passed: `%s` exited 0 in %s at %s.", act.Check.Source, act.Check.Command, took, cr.At.UTC().Format(time.RFC3339))
		} else {
			ev = strings.TrimSpace(fmt.Sprintf("Check (%s) failed: `%s` exited %d in %s.\n%s", act.Check.Source, act.Check.Command, cr.ExitCode, took, cr.OutputTail))
		}
		data = map[string]any{"check": checkData(act.Check, cr)}
	} else {
		data = map[string]any{}
	}
	data["goal_id"], data["satisfied"] = id, satisfied
	if !satisfied {
		act.VerificationEvidence = ev
		f.recorded = &recorded{tool: "verify_goal", checkFailed: cr != nil}
		if e := f.advance(ImplementGoal); e != nil {
			return nil, e
		}
		data["message"] = "Verdict recorded. The goal goes back to implementation."
		if cr != nil {
			data["message"] = fmt.Sprintf("The check failed (exit %d), so the goal is not satisfied. It goes back to implementation.", cr.ExitCode)
		}
		return data, nil
	}
	_, e := f.mutate("model", func(l *GoalList) (*MutationReceipt, *MutationError) {
		gl := &l.Goals[l.Index(id)]
		gl.VerificationEvidence, gl.Status = ev, GoalVerified
		l.activateNext()
		return &MutationReceipt{Operation: "verify", GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(GoalActive), NewStatus: string(GoalVerified)}, nil
	})
	if e != nil {
		return nil, e
	}
	f.recorded = &recorded{tool: "verify_goal", satisfied: true}
	next := ImplementGoal
	if f.c.Goals.ActiveID == "" {
		next = Summarize
	}
	if e := f.advance(next); e != nil {
		return nil, e
	}
	data["next_goal_id"], data["message"] = f.c.Goals.ActiveID, "Verdict recorded."
	return data, nil
}

func checkData(c *Check, r *CheckResult) map[string]any {
	d := map[string]any{"command": c.Command, "source": c.Source, "outcome": r.Outcome, "exit_code": r.ExitCode, "duration_ms": r.DurationMS}
	if r.OutputTail != "" {
		d["output_tail"] = r.OutputTail
	}
	return d
}

// checkStuck is why the active goal's check should be put to the person, or
// "" while it may still be tried.
func (f *Flow) checkStuck() string {
	g := f.c.Goals.Active()
	if g == nil || g.Check == nil || g.CheckResult == nil {
		return ""
	}
	limit := f.c.Attempts.IdleLimit
	if limit <= 0 {
		limit = MaxAttempts
	}
	r, cmd := g.CheckResult, clipTo(oneLine(g.Check.Command), 200)
	switch {
	case f.c.State == ImplementGoal && r.Failed >= limit:
		return fmt.Sprintf("the check for goal %d failed %d times (`%s`, exit %d)", f.c.Goals.position(g.ID), r.Failed, cmd, r.ExitCode)
	case f.c.State == VerifyGoal && r.NotRun >= maxCheckNotRun:
		return fmt.Sprintf("the check for goal %d could not be run %d times (`%s`: %s)", f.c.Goals.position(g.ID), r.NotRun, cmd, clipTo(oneLine(r.Reason), 200))
	}
	return ""
}

// askAboutCheck asks the give-up question about a stuck check.
func (f *Flow) askAboutCheck(reason string) (workflow.Verdict, error) {
	f.c.FailReason = reason
	return workflow.Verdict{Ask: f.giveUpQuestion(reason)}, f.saved()
}

// resetCheckCounts gives the active goal's check a fresh budget.
func (f *Flow) resetCheckCounts() {
	if g := f.c.Goals.Active(); g != nil && g.CheckResult != nil {
		g.CheckResult.Failed, g.CheckResult.NotRun = 0, 0
	}
}

// checkEvents are goal.check_finished for each result next has and prev
// does not.
func checkEvents(prev, next *Context) []Event {
	var out []Event
	for i := range next.Goals.Goals {
		g := &next.Goals.Goals[i]
		r := g.CheckResult
		if g.Check == nil || r == nil {
			continue
		}
		if p := goalByID(prev, g.ID); p != nil && p.CheckResult != nil && p.CheckResult.At.Equal(r.At) && p.CheckResult.Outcome == r.Outcome &&
			r.Failed <= p.CheckResult.Failed && r.NotRun <= p.CheckResult.NotRun {
			continue
		}
		data := map[string]any{"goal_id": g.ID, "index": next.Goals.position(g.ID) - 1, "source": g.Check.Source,
			"command": bound(g.Check.Command), "outcome": r.Outcome, "exit_code": r.ExitCode, "duration_ms": r.DurationMS,
			"output_tail": tailText(r.OutputTail, EventTextLimit)}
		if r.Reason != "" {
			data["reason"] = bound(r.Reason)
		}
		out = append(out, Event{"goal.check_finished", data})
	}
	return out
}

// tailText is at most the last n bytes of s, cut at a character.
func tailText(s string, n int) string {
	s = strings.TrimRight(strings.ToValidUTF8(s, "\uFFFD"), " \t\r\n")
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

func clipTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// giveUpQuestion is the question of 023 §4 with its fixed answers.
func (f *Flow) giveUpQuestion(reason string) *core.Question {
	opts := []core.QuestionOption{{Label: GiveUpKeep, Description: "re-enter this phase with a fresh budget"}}
	if f.c.State == ImplementGoal || f.c.State == VerifyGoal {
		opts = append(opts, core.QuestionOption{Label: GiveUpSkip, Description: "mark it skipped and go on"})
	}
	opts = append(opts, core.QuestionOption{Label: GiveUpStop, Description: "pause it; resume later"})
	return &core.Question{Header: "Goal-max", Question: "goal-max: " + reason + ". What should it do?", Options: opts}
}
