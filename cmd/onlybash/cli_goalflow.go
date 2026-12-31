package main

// goal-max without the TUI (PRD-026): the --goal-max flags of the root
// command (TUI, -p print mode, --bg) and the `onlybash goal-max`
// subcommands. "goal-flow" is accepted everywhere as the PRD's name.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

// exitInterrupted is a print-mode goal-max stopped by ctrl+c.
const exitInterrupted = 130

// goalFlowFlags are the root command's goal-max flags.
type goalFlowFlags struct {
	intent      string
	goalsFile   string
	skipClarify bool
	// notice, set by start, says what a task list became; for stderr.
	notice string
}

func (g *goalFlowFlags) register(fs *flag.FlagSet) {
	for _, n := range []string{"goal-max", "goal-flow"} {
		fs.StringVar(&g.intent, n, "", "start a goal-max run with this intent (clarify, plan goals, then implement and verify each)")
	}
	for _, n := range []string{"goal-max-goals", "goal-flow-goals"} {
		fs.StringVar(&g.goalsFile, n, "", "with --goal-max: start from this goal list (one goal per line, # comments; or a Markdown task list) at implement_goal")
	}
	fs.BoolVar(&g.skipClarify, "skip-clarify", false, "with --goal-max: skip clarify and start at decide_goals (suggested with --print)")
}

func (g *goalFlowFlags) set() bool { return g.intent != "" || g.goalsFile != "" || g.skipClarify }

// start validates the flags and builds what to start; nil when none given.
func (g *goalFlowFlags) start(prompt string) (*tui.GoalFlowStart, error) {
	if !g.set() {
		return nil, nil
	}
	if strings.TrimSpace(g.intent) == "" {
		return nil, errors.New("--goal-max-goals and --skip-clarify need --goal-max \"<intent>\"")
	}
	if prompt != "" {
		return nil, errors.New("--goal-max takes its intent as the flag's value; a prompt argument as well is ambiguous")
	}
	if cfg := loadedConfig(); cfg != nil && cfg.GoalFlow.Disabled {
		return nil, errors.New("goal-max is disabled (ONLYBASH_DISABLE_GOAL_FLOW)")
	}
	s := &tui.GoalFlowStart{Intent: strings.TrimSpace(g.intent), SkipClarify: g.skipClarify}
	if g.goalsFile != "" {
		goals, err := readGoalsFile(g.goalsFile)
		if err != nil {
			return nil, err
		}
		s.Goals, s.Checks, g.notice = goals.goals, goals.checks, goals.notice()
	}
	return s, nil
}

// readGoalsFile reads a goal list: a Markdown task list (tasklist.go), or
// one goal per line with blank lines and # comments skipped.
func readGoalsFile(path string) (*goalsFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.Errorf("--goal-max-goals: %w", err)
	}
	if isTaskList(b) {
		g, err := parseTaskList(b)
		if err != nil {
			return nil, errs.Errorf("--goal-max-goals: %s: %w", path, err)
		}
		return g, nil
	}
	g := &goalsFile{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		g.goals = append(g.goals, line)
	}
	if err := sc.Err(); err != nil {
		return nil, errs.Errorf("--goal-max-goals: %w", err)
	}
	if len(g.goals) == 0 {
		return nil, errs.Errorf("--goal-max-goals: %s lists no goals", path)
	}
	return g, nil
}

// startRequest is the API request for a launch.
func startRequest(s *tui.GoalFlowStart, settings map[string]string) client.StartWorkflowRequest {
	return client.StartWorkflowRequest{Intent: s.Intent, Goals: s.Goals, Checks: s.Checks, SkipClarify: s.SkipClarify, Settings: settings}
}

// goalFlowResult is the print-mode JSON result.
type goalFlowResult struct {
	Type          string               `json:"type"`
	Subtype       string               `json:"subtype"`
	IsError       bool                 `json:"is_error"`
	RunID         string               `json:"workflow_run_id"`
	SessionID     string               `json:"session_id"`
	State         string               `json:"state"`
	Reason        string               `json:"reason,omitempty"`
	Summary       string               `json:"summary"`
	FilesAffected []string             `json:"files_affected"`
	Goals         []goalFlowResultGoal `json:"goals"`
	Usage         map[string]any       `json:"usage"`
	DurationMS    int64                `json:"duration_ms"`
	// BackgroundShells are the shells still running, as in plain -p (PRD-062).
	BackgroundShells []tui.PrintShell `json:"background_shells,omitempty"`
}

type goalFlowResultGoal struct {
	ID       string `json:"goal_id"`
	Text     string `json:"text"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
}

// runGoalFlowPrint is -p --goal-max: start the run, follow it to an end
// with nobody to ask, print the summary. 0 completed, 1 failed or
// cancelled, 130 interrupted (the run is cancelled). With
// --no-session-persistence in the settings the session is deleted at the
// end; when the run does not start, only a fresh one (made for it) is.
// verbose with text output shows live on stderr what the commands print, as
// plain -p does (PRD-048).
func runGoalFlowPrint(ctx context.Context, c *client.Client, sessionID string, fresh bool, req client.StartWorkflowRequest, outputFormat string, verbose bool, stdout, stderr io.Writer) int {
	started := time.Now()
	forget := req.Settings["no_session_persistence"] == "true"
	run, err := c.StartWorkflow(ctx, sessionID, req)
	if err != nil {
		if forget && fresh {
			forgetGoalFlow(c, sessionID, "", stderr)
		}
		if outputFormat != "text" {
			return failJSON(stdout, stderr, errs.Errorf("start goal-max: %w", err))
		}
		return fail(stderr, errs.Errorf("start goal-max: %w", err))
	}
	if forget {
		defer forgetGoalFlow(c, sessionID, run.ID, stderr)
	}
	defer func() { tui.EndSession(ctx, c, sessionID, "", "other", 70*time.Second, stderr) }()
	shellOpts := &tui.Options{Client: c, Err: stderr, NoPersistence: forget}
	if outputFormat != "json" && outputFormat != "stream-json" {
		defer tui.ReportShells(ctx, shellOpts, sessionID)
	}
	enc := json.NewEncoder(stdout)
	if outputFormat == "stream-json" {
		_ = enc.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": sessionID, "workflow_run_id": run.ID})
	}
	say := func(line string) { fmt.Fprintln(stderr, line) }
	var live *tui.LiveTasks
	if verbose && outputFormat == "text" {
		live = tui.NewLiveTasks(ctx, c, stderr)
		say = live.Println
	}
	end, err := followGoalFlow(ctx, c, run.ID, func(ev *core.Event) {
		switch outputFormat {
		case "stream-json":
			_ = enc.Encode(map[string]any{"type": "system", "subtype": "workflow", "event": ev})
		case "text":
			if line := goalFlowEventLine(ev); line != "" {
				say(line)
			}
			if ev.Type == "workflow.phase" {
				id, _ := ev.Data["task_id"].(string)
				live.Follow(id, goalFlowLabel(ev))
			}
		}
	}, say, true)
	live.Close(2 * time.Second) // the last lines; a background subagent may still run
	if ctx.Err() != nil {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := c.CancelWorkflowRun(cctx, run.ID)
		cancel()
		if outputFormat != "text" {
			_ = tui.PrintNotStarted(stdout, "Interrupted")
		}
		if err != nil && !client.IsConflict(err) { // a conflict: it has ended
			fmt.Fprintf(stderr, "goal-max interrupted; the run was not cancelled: %v\n", err)
			return exitInterrupted
		}
		fmt.Fprintln(stderr, "goal-max interrupted; the run was cancelled")
		return exitInterrupted
	}
	if err != nil && outputFormat != "text" {
		return failJSON(stdout, stderr, err)
	} else if err != nil {
		return fail(stderr, err)
	}
	res := goalFlowSummary(context.WithoutCancel(ctx), c, end)
	res.SessionID, res.DurationMS = sessionID, max(0, time.Since(started).Milliseconds())
	switch outputFormat {
	case "json", "stream-json":
		res.BackgroundShells = tui.RunningShells(ctx, shellOpts, sessionID)
		_ = enc.Encode(res)
	default:
		if res.Summary != "" {
			fmt.Fprintln(stdout, res.Summary)
		} else {
			fmt.Fprintf(stdout, "goal-max %s", res.State)
			if res.Reason != "" {
				fmt.Fprintf(stdout, ": %s", res.Reason)
			}
			fmt.Fprintln(stdout)
		}
	}
	if res.IsError {
		return exitError
	}
	return exitOK
}

// forgetGoalFlow deletes a run's session for --no-session-persistence. The
// run is ended first and its phase waited for, so that nothing is written
// after the deletion. The person's ctrl+c does not stop it.
func forgetGoalFlow(c *client.Client, sessionID, runID string, stderr io.Writer) {
	if runID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = c.CancelWorkflowRun(ctx, runID) // refused when it has ended
		for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
			if run, err := c.GetWorkflowRun(ctx, runID); err != nil || run.PhaseTaskID == "" {
				break
			}
		}
	}
	tui.ForgetSession(c, sessionID, stderr)
}

// followGoalFlow long-polls the run's events until it completes, fails or
// is cancelled (paused too, when stopOnPause), calling onEvent for each.
// With answerGiveUp, a give-up question is answered "Stop" at once: print
// mode has nobody to ask (023 §4). A lost connection is told to say and
// retried for goalFlowRetryWindow, from the last event seen.
func followGoalFlow(ctx context.Context, c *client.Client, runID string, onEvent func(*core.Event), say func(string), answerGiveUp bool) (*core.WorkflowRun, error) {
	var seq int64
	var evs []*core.Event
	var run *core.WorkflowRun
	for {
		wait := 25
		err := goalFlowRetry(ctx, say, func() (err error) {
			evs, err = c.WorkflowRunEvents(ctx, runID, seq, wait)
			wait = 0 // a retry answers at once, so that the return is said at once
			return err
		})
		if err != nil {
			return nil, err
		}
		done := false
		for _, ev := range evs {
			if ev.Seq > seq {
				seq = ev.Seq
			}
			if onEvent != nil {
				onEvent(ev)
			}
			switch ev.Type {
			case "workflow.completed", "workflow.failed", "workflow.cancelled":
				done = true
			case "workflow.paused":
				done = answerGiveUp // print mode: nobody will resume it
			case "question.asked":
				if answerGiveUp {
					answerStop(ctx, c, ev)
				}
			}
		}
		if done || len(evs) == 0 {
			err := goalFlowRetry(ctx, say, func() (err error) {
				run, err = c.GetWorkflowRun(ctx, runID)
				return err
			})
			if err != nil {
				return nil, err
			}
			if done || run.State.Terminal() || run.State == core.WorkflowFailed || (answerGiveUp && run.State == core.WorkflowPaused) {
				return run, nil
			}
		}
	}
}

// How long a lost connection is retried, as client.FollowEvents does. A
// variable so tests can shorten it.
var goalFlowRetryWindow = 30 * time.Second

// goalFlowRetry calls f until it reaches the daemon. An answer that refuses
// the request is final.
func goalFlowRetry(ctx context.Context, say func(string), f func() error) error {
	var lost time.Time
	for wait := 250 * time.Millisecond; ; wait = min(2*wait, 2*time.Second) {
		err := f()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var refused *client.APIError
		if err == nil || errors.As(err, &refused) && (refused.Status < 502 || refused.Status > 504) {
			if !lost.IsZero() {
				say("  ✓ connected to the daemon again")
			}
			return err
		}
		if lost.IsZero() {
			lost = time.Now()
			say("  ⚠ lost the connection to the daemon; reconnecting…")
		} else if time.Since(lost) >= goalFlowRetryWindow {
			return errs.Errorf("lost the connection to the daemon: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// goalFlowLabel is whose a phase's live lines are: "implement 2/5".
func goalFlowLabel(ev *core.Event) string {
	phase, _ := ev.Data["phase"].(string)
	label := strings.TrimSuffix(strings.TrimSuffix(phase, "_goal"), "_goals")
	if i, ok := ev.Data["goal_index"].(float64); ok {
		label += fmt.Sprintf(" %v/%v", i+1, ev.Data["goal_count"])
	}
	return label
}

// answerStop answers a give-up question with "Stop".
func answerStop(ctx context.Context, c *client.Client, ev *core.Event) {
	id, _ := ev.Data["approval_id"].(string)
	if id == "" {
		return
	}
	answers := map[string]string{}
	if qs, ok := ev.Data["questions"].([]any); ok {
		for _, q := range qs {
			if m, ok := q.(map[string]any); ok {
				if text, _ := m["question"].(string); text != "" {
					answers[text] = "Stop"
				}
			}
		}
	}
	_ = c.AnswerQuestions(ctx, id, answers, "")
}

// goalFlowSummary builds the result from the finished run.
func goalFlowSummary(ctx context.Context, c *client.Client, run *core.WorkflowRun) goalFlowResult {
	res := goalFlowResult{Type: "result", Subtype: "goal_flow", RunID: run.ID, State: string(run.State),
		Reason: run.PauseReason, FilesAffected: []string{}, Goals: []goalFlowResultGoal{}}
	res.IsError = run.State != core.WorkflowCompleted
	if gc, err := goalflow.Decode(run.Context); err == nil {
		res.Summary = gc.Summary
		if gc.FilesAffected != nil {
			res.FilesAffected = gc.FilesAffected
		}
		if gc.FailReason != "" && res.Reason == "" {
			res.Reason = gc.FailReason
		}
		for _, g := range gc.Goals.Goals {
			if g.Status == goalflow.GoalDeleted {
				continue
			}
			res.Goals = append(res.Goals, goalFlowResultGoal{ID: g.ID, Text: g.Text, Status: string(g.Status), Attempts: g.Attempts})
		}
	}
	var in, out, read, wrote, cost float64
	priced := true
	for _, id := range run.PhaseTasks {
		// With the phase's subagents, whose tokens no event of it names.
		if t, err := c.GetTask(ctx, id); err == nil && t.Spent != nil {
			cost += t.Spent.OthersUSD
			priced = priced && t.Spent.UnpricedTokens == 0
		}
		evs, err := c.Events(ctx, id, 0)
		if err != nil {
			continue
		}
		for i := len(evs) - 1; i >= 0; i-- {
			if strings.HasPrefix(evs[i].Type, "task.") && evs[i].Data["input_tokens"] != nil {
				f := func(k string) float64 { v, _ := evs[i].Data[k].(float64); return v }
				in, out, cost = in+f("input_tokens"), out+f("output_tokens"), cost+f("cost_usd")
				read, wrote = read+f("cache_read_tokens"), wrote+f("cache_write_tokens")
				break
			}
		}
	}
	res.Usage = map[string]any{"input_tokens": int64(in), "output_tokens": int64(out), "cache_read_input_tokens": int64(read),
		"cache_creation_input_tokens": int64(wrote), "cost_usd": cost, "phase_tasks": len(run.PhaseTasks)}
	if !priced { // a part would look like the whole
		res.Usage["cost_usd"] = nil
	}
	return res
}

// goalFlowEventLine is one progress line for an event ("" to skip).
func goalFlowEventLine(ev *core.Event) string {
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	switch ev.Type {
	case "workflow.phase":
		line := "◆ goal-max · " + strings.ReplaceAll(str("phase"), "_", " ")
		if t := str("goal_text"); t != "" {
			line += " · " + clip(t, 80)
		}
		return line
	case "workflow.phase_retry":
		return fmt.Sprintf("  ↻ %s retry %v/%v", strings.ReplaceAll(str("phase"), "_", " "), ev.Data["count"], ev.Data["limit"])
	case "goal.check_started":
		return "  … running check: " + clip(str("command"), 100)
	case "goal.check_finished":
		switch str("outcome") {
		case "passed":
			return "  ✓ check passed: " + clip(str("command"), 100)
		case "failed":
			return fmt.Sprintf("  ✗ check failed (exit %v): %s", ev.Data["exit_code"], clip(str("command"), 100))
		}
		return "  ✗ check not run: " + clip(str("reason"), 120)
	case "goal.verified":
		return "  ✓ verified: " + clip(str("text"), 100)
	case "goal.list_initialized":
		return fmt.Sprintf("  %v goals planned", ev.Data["goal_count"])
	case "workflow.gave_up":
		return "  ✗ the phase gave up: " + clip(str("reason"), 120)
	case "workflow.paused", "workflow.cancelled", "workflow.failed", "workflow.completed":
		line := "◆ goal-max " + strings.TrimPrefix(ev.Type, "workflow.")
		if r := str("reason"); r != "" {
			line += ": " + clip(r, 120)
		}
		if d := str("detail"); d != "" {
			line += ": " + clip(d, 200)
		}
		return line
	}
	return ""
}

func clip(s string, n int) string {
	s = termtext.Printable(strings.ReplaceAll(s, "\n", " ")) // much of it is the agent's
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// goalFlowCell is the agents list's GOAL-MAX column for a session's run:
// "implement 3/7", "paused", "done" ("" without a run).
func goalFlowCell(run *core.WorkflowRun) string {
	if run == nil {
		return ""
	}
	switch run.State {
	case core.WorkflowCompleted:
		return "done"
	case core.WorkflowCancelled:
		return "cancelled"
	case core.WorkflowPaused, core.WorkflowFailed:
		if run.ResumeAt != nil {
			return "waits until " + core.ClockTime(*run.ResumeAt, time.Now())
		}
		return string(run.State)
	}
	phase := strings.TrimSuffix(strings.TrimSuffix(run.Phase, "_goal"), "_goals")
	if gc, err := goalflow.Decode(run.Context); err == nil {
		if info := goalflow.PhaseInfo(gc); info["goal_index"] != nil {
			return fmt.Sprintf("%s %d/%d", phase, info["goal_index"].(int)+1, gc.Goals.Live())
		}
	}
	return phase
}

// Subcommands.

func init() {
	subcommands["goal-max"] = runGoalFlowCmd
	subcommands["goal-flow"] = runGoalFlowCmd
}

const goalFlowUsage = `usage: onlybash goal-max <command> [args]

  list [--session ID] [--state running,paused,…] [--json]   Runs, newest first
  show RUN_ID [--json]              The run, its goal list and receipts
  goals RUN_ID [--json]             The goal list only
  pause|resume|cancel RUN_ID        Steer the run
  add RUN_ID [--at N] TEXT          Add a goal (at position N, 1-based)
  skip|postpone|delete|first RUN_ID N [--reason TEXT]
                                    Change goal N (as numbered by goals)
  check RUN_ID N [--timeout SECONDS] -- COMMAND
                                    Goal N is verified only if COMMAND exits 0
  check RUN_ID N --clear            Remove goal N's check
  logs RUN_ID [-f]                  The run's workflow and goal events

Start a run with: onlybash --goal-max "<intent>" (add -p to run it to the
end without the TUI, or --bg to run it in the background).
`

func runGoalFlowCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, goalFlowUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, goalFlowUsage)
		return exitOK
	case "list", "ls":
		return goalFlowList(rest, stdout, stderr)
	case "show", "goals":
		return goalFlowShow(sub, rest, stdout, stderr)
	case "pause", "resume", "cancel":
		return goalFlowAction(sub, rest, stdout, stderr)
	case "add":
		return goalFlowAdd(rest, stdout, stderr)
	case "skip", "postpone", "delete", "first":
		return goalFlowControl(sub, rest, stdout, stderr)
	case "check":
		return goalFlowCheck(rest, stdout, stderr)
	case "logs":
		return goalFlowLogs(rest, stdout, stderr)
	}
	fmt.Fprintf(stderr, "onlybash goal-max: unknown command %q%s\n\n%s", sub, didYouMean("goal-max", sub), goalFlowUsage)
	return exitUsage
}

// goalFlowFlagSet parses a subcommand's flags; positional arguments may
// come before or after them.
func goalFlowFlagSet(name string, args []string, stderr io.Writer, extra func(*flag.FlagSet)) (commonFlags, []string, int, bool) {
	var cf commonFlags
	fs := flag.NewFlagSet("onlybash goal-max "+name, flag.ContinueOnError)
	addCommon(fs, &cf)
	if extra != nil {
		extra(fs)
	}
	var pos []string
	for len(args) > 0 {
		code, ok, rest := parseFlags(fs, args, stderr)
		if !ok {
			return cf, nil, code, false
		}
		if len(rest) == 0 {
			break
		}
		pos, args = append(pos, rest[0]), rest[1:]
	}
	return cf, pos, 0, true
}

func goalFlowList(args []string, stdout, stderr io.Writer) int {
	var session, state string
	cf, pos, code, ok := goalFlowFlagSet("list", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&session, "session", "", "only this session's runs")
		fs.StringVar(&state, "state", "", "only runs in these states (comma separated)")
	})
	if !ok {
		return code
	}
	if len(pos) > 0 {
		return usageError(stderr, "usage: onlybash goal-max list [--session ID] [--state …] [--json]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runs, err := newAPIClient(cf).ListWorkflowRuns(ctx, session, state)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if runs == nil {
			runs = []*core.WorkflowRun{}
		}
		if err := emitJSON(stdout, map[string]any{"workflow_runs": runs}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, "no goal-max runs")
		return exitOK
	}
	fmt.Fprintf(stdout, "%-24s %-28s %-18s %s\n", "RUN", "SESSION", "STATE", "INTENT")
	for _, r := range runs {
		fmt.Fprintf(stdout, "%-24s %-28s %-18s %s\n", r.ID, r.SessionID, goalFlowCell(r), clip(r.Intent, 60))
	}
	return exitOK
}

func goalFlowShow(sub string, args []string, stdout, stderr io.Writer) int {
	cf, pos, code, ok := goalFlowFlagSet(sub, args, stderr, nil)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return usageError(stderr, "usage: onlybash goal-max %s RUN_ID [--json]", sub)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := newAPIClient(cf)
	goals, err := c.Goals(ctx, pos[0])
	if err != nil {
		return fail(stderr, err)
	}
	var run *core.WorkflowRun
	if sub == "show" {
		if run, err = c.GetWorkflowRun(ctx, pos[0]); err != nil {
			return fail(stderr, err)
		}
	}
	if cf.json {
		var v any = goals
		if run != nil {
			v = map[string]any{"workflow_run": run, "goals": goals}
		}
		if err := emitJSON(stdout, v); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if run != nil {
		fmt.Fprintf(stdout, "%s · %s · %s\n", run.ID, goalFlowCell(run), run.SessionID)
		fmt.Fprintf(stdout, "intent: %s\n", run.Intent)
		if run.PauseReason != "" {
			fmt.Fprintf(stdout, "reason: %s\n", run.PauseReason)
		}
		if run.PauseDetail != "" {
			fmt.Fprintf(stdout, "detail: %s\n", run.PauseDetail)
		}
		if run.ResumeAt != nil {
			fmt.Fprintf(stdout, "goes on by itself at %s\n", run.ResumeAt.Local().Format("2006-01-02 15:04"))
		}
		if gc, err := goalflow.Decode(run.Context); err == nil && gc.Summary != "" {
			fmt.Fprintf(stdout, "summary: %s\n", gc.Summary)
		}
		fmt.Fprintln(stdout)
	}
	visible := goals.Visible()
	if len(visible) == 0 {
		fmt.Fprintln(stdout, "no goals yet")
	}
	for i, g := range visible {
		mark := " "
		if g.ID == goals.ActiveGoalID {
			mark = "▸"
		}
		fmt.Fprintf(stdout, "%s %2d. [%s] %s", mark, i+1, g.Status, g.Text)
		if g.Attempts > 0 {
			fmt.Fprintf(stdout, " (attempts %d)", g.Attempts)
		}
		fmt.Fprintln(stdout)
		if g.Check != nil {
			fmt.Fprintf(stdout, "       check (%s): %s · %s\n", g.Check.Source, showCommand(g.Check.Command), g.CheckOutcome())
		}
	}
	if run != nil && len(goals.Receipts) > 0 {
		fmt.Fprintln(stdout, "\nreceipts:")
		for _, r := range goals.Receipts {
			fmt.Fprintf(stdout, "  r%d %s %s by %s", r.Revision, r.Operation, r.GoalID, r.Source)
			if r.Reason != "" {
				fmt.Fprintf(stdout, " — %s", r.Reason)
			}
			fmt.Fprintln(stdout)
		}
	}
	return exitOK
}

func goalFlowAction(sub string, args []string, stdout, stderr io.Writer) int {
	cf, pos, code, ok := goalFlowFlagSet(sub, args, stderr, nil)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return usageError(stderr, "usage: onlybash goal-max %s RUN_ID", sub)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := newAPIClient(cf)
	var run *core.WorkflowRun
	var err error
	switch sub {
	case "pause":
		run, err = c.PauseWorkflowRun(ctx, pos[0], "person")
	case "resume":
		run, err = c.ResumeWorkflowRun(ctx, pos[0])
	default:
		run, err = c.CancelWorkflowRun(ctx, pos[0])
	}
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, run)
		return exitOK
	}
	fmt.Fprintf(stdout, "%s: %s\n", run.ID, run.State)
	if run.Unsaved != "" {
		fmt.Fprintln(stderr, "⚠ "+run.Unsaved)
	}
	return exitOK
}

func goalFlowAdd(args []string, stdout, stderr io.Writer) int {
	at := 0
	cf, pos, code, ok := goalFlowFlagSet("add", args, stderr, func(fs *flag.FlagSet) {
		fs.IntVar(&at, "at", 0, "position for the new goal (1-based; default: the end)")
	})
	if !ok {
		return code
	}
	if len(pos) < 2 {
		return usageError(stderr, "usage: onlybash goal-max add RUN_ID [--at N] TEXT")
	}
	text := strings.TrimSpace(strings.Join(pos[1:], " "))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := newAPIClient(cf)
	l, err := c.Goals(ctx, pos[0])
	if err != nil {
		return fail(stderr, err)
	}
	var idx *int
	if at > 0 {
		// Position among the visible goals → index in the full list.
		v := l.Visible()
		i := len(l.Goals)
		if at <= len(v) {
			for j, g := range l.Goals {
				if g.ID == v[at-1].ID {
					i = j
					break
				}
			}
		}
		idx = &i
	}
	out, err := c.AddGoal(ctx, pos[0], l.Revision, text, idx)
	return goalWriteResult(out, err, cf, stdout, stderr)
}

func goalFlowControl(op string, args []string, stdout, stderr io.Writer) int {
	var reason string
	cf, pos, code, ok := goalFlowFlagSet(op, args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "why (recorded in the goal's receipt)")
	})
	if !ok {
		return code
	}
	if len(pos) != 2 {
		return usageError(stderr, "usage: onlybash goal-max %s RUN_ID N [--reason TEXT]", op)
	}
	n, err := strconv.Atoi(pos[1])
	if err != nil || n < 1 {
		return usageError(stderr, "goal-max %s: N is a goal's number in `onlybash goal-max goals %s`", op, pos[0])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := newAPIClient(cf)
	l, err := c.Goals(ctx, pos[0])
	if err != nil {
		return fail(stderr, err)
	}
	v := l.Visible()
	if n > len(v) {
		return fail(stderr, errs.Errorf("the run has %d goals; there is no goal %d", len(v), n))
	}
	apiOp := op
	if op == "first" {
		apiOp = "bring_forward"
	}
	if reason == "" {
		reason = "By the person (onlybash goal-max " + op + ")."
	}
	out, err := c.ControlGoal(ctx, pos[0], l.Revision, v[n-1].ID, apiOp, reason)
	return goalWriteResult(out, err, cf, stdout, stderr)
}

// goalFlowCheck sets or clears goal N's check.
func goalFlowCheck(args []string, stdout, stderr io.Writer) int {
	const usage = "usage: onlybash goal-max check RUN_ID N [--timeout SECONDS] -- COMMAND, or check RUN_ID N --clear"
	// What follows -- is the command, whatever it looks like.
	var words []string
	given := false
	for i, a := range args {
		if a == "--" {
			args, words, given = args[:i], args[i+1:], true
			break
		}
	}
	var (
		remove  bool
		timeout *int
	)
	cf, pos, code, ok := goalFlowFlagSet("check", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&remove, "clear", false, "remove the goal's check")
		fs.Func("timeout", "stop the command after this many `seconds` (1 to 1800, default 300)", func(v string) error {
			n, err := strconv.Atoi(v)
			timeout = &n
			return err
		})
	})
	if !ok {
		return code
	}
	command := shellJoin(words)
	if len(pos) != 2 || remove == given || (remove && timeout != nil) || (given && strings.TrimSpace(command) == "") {
		return usageError(stderr, usage)
	}
	n, err := strconv.Atoi(pos[1])
	if err != nil || n < 1 {
		return usageError(stderr, "goal-max check: N is a goal's number in `onlybash goal-max goals %s`", pos[0])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := newAPIClient(cf)
	l, err := c.Goals(ctx, pos[0])
	if err != nil {
		return fail(stderr, err)
	}
	v := l.Visible()
	if n > len(v) {
		return fail(stderr, errs.Errorf("the run has %d goals; there is no goal %d", len(v), n))
	}
	var out *client.GoalList
	if remove {
		out, err = c.ClearGoalCheck(ctx, pos[0], l.Revision, v[n-1].ID)
	} else {
		out, err = c.SetGoalCheck(ctx, pos[0], l.Revision, v[n-1].ID, client.WorkflowCheck{Command: command, TimeoutSeconds: timeout})
	}
	return goalWriteResult(out, err, cf, stdout, stderr)
}

// shellJoin makes one shell command of words: one word is the command as it
// is; several are quoted where the shell would read them otherwise.
func shellJoin(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w
		if w == "" || strings.ContainsFunc(w, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:,+@%", r))
		}) {
			out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

func goalWriteResult(out *client.GoalList, err error, cf commonFlags, stdout, stderr io.Writer) int {
	if client.IsRevisionConflict(err) {
		return fail(stderr, errors.New("the goal list changed meanwhile; check `onlybash goal-max goals` and try again"))
	}
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, out)
		return exitOK
	}
	switch {
	case out.Requested:
		fmt.Fprintln(stdout, "requested: applied when the active goal's turn ends")
	case out.Receipt != nil:
		fmt.Fprintf(stdout, "r%d %s %s\n", out.Receipt.Revision, out.Receipt.Operation, out.Receipt.GoalID)
	default:
		fmt.Fprintln(stdout, "done")
	}
	return exitOK
}

func goalFlowLogs(args []string, stdout, stderr io.Writer) int {
	var follow bool
	cf, pos, code, ok := goalFlowFlagSet("logs", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&follow, "f", false, "keep printing new events until the run ends")
		fs.BoolVar(&follow, "follow", false, "keep printing new events until the run ends")
	})
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return usageError(stderr, "usage: onlybash goal-max logs RUN_ID [-f]")
	}
	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	print := func(ev *core.Event) {
		if cf.json {
			_ = emitJSON(stdout, ev)
			return
		}
		line := goalFlowEventLine(ev)
		if line == "" {
			if ev.Type == "workflow.transition" {
				return // the next workflow.phase line says it
			}
			line = ev.Type
		}
		fmt.Fprintf(stdout, "%s  %s\n", ev.At.Local().Format("15:04:05"), line)
	}
	if follow {
		if _, err := followGoalFlow(ctx, c, pos[0], print, func(line string) { fmt.Fprintln(stderr, line) }, false); err != nil && ctx.Err() == nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	evs, err := c.WorkflowRunEvents(ctx, pos[0], 0, 0)
	if err != nil {
		return fail(stderr, err)
	}
	for _, ev := range evs {
		print(ev)
	}
	return exitOK
}
