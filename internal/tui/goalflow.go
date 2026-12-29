package tui

// /goal-max (PRD-025): start a goal-max run on this session, follow it,
// and steer it.
//
//	❯ /goal-max add rate limiting to the public API
//	■  Goal-max started · clarify
//	◆ Clarify
//	● …the phase turn…
//	■  Clarification recorded
//	◆ Decide goals
//	■  4 goals
//	   1. Add the limiter middleware
//	◆ Goal 1 of 4 · Implement · Add the limiter middleware
//
// The daemon drives the run; this terminal follows it. The run's events
// (GET /v1/workflow-runs/{id}/events, long-polled) become transcript rows,
// and each phase task is streamed like a turn a message started (inbox.go).
// "◆ goal-max · implement · goal 3/7 · attempt 1/5 (12m)" sits flush right
// above the prompt while a run is active; /goal-max opens the Goals tab.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

const flowHint = "[<intent> | status | goals | pause | resume | cancel | add | edit | move | skip | postpone | delete | first | check]"

// flowState is the session's goal-max run as this terminal follows it.
type flowState struct {
	run   *core.WorkflowRun
	goals *client.GoalList
	// goalsErr: why the last read of the list failed.
	goalsErr string
	after    int64 // the last run event seen
	// here: started in this terminal (otherwise followed).
	here    bool
	polling bool
	// queue holds events whose rows wait for the turn shown before them:
	// waitTask, the phase task being followed. lastTask is the newest
	// phase task seen.
	queue              []*core.Event
	waitTask, lastTask string
	// Status-line facts, from workflow.phase events.
	phase                string
	goalIndex, goalCount int
	attempt, limit       int
	phaseAt              time.Time
	// Goals tab.
	sel    int
	detail bool
	// confirmCancel: the next line answers "Cancel the goal-max? (y/n)".
	confirmCancel bool
}

//go:noinline
func (f *flowState) active() bool { return f != nil && f.run != nil && !f.run.State.Terminal() }

type (
	flowStartedMsg struct {
		run       *core.WorkflowRun
		sessionID string
		err       error
	}
	flowFoundMsg struct {
		conv int // model.conv when it was asked for
		run  *core.WorkflowRun
		// then re-runs a /goal-max command once the run is known.
		then    *string
		resumed bool
		err     error
	}
	flowEventsMsg struct {
		runID  string
		events []*core.Event
		err    error
	}
	flowGoalsMsg struct {
		runID string
		list  *client.GoalList
		err   error
	}
	flowRunMsg struct {
		run  *core.WorkflowRun
		verb string
		err  error
	}
	flowOpMsg struct {
		text string
		list *client.GoalList
		err  error
	}
	flowRetryMsg struct{ runID string }
)

// phaseNames are the phases as rows and the status line name them.
var phaseNames = map[string][2]string{
	"clarify":        {i18n.Mark("Clarify"), i18n.Mark("clarify")},
	"decide_goals":   {i18n.Mark("Decide goals"), i18n.Mark("decide goals")},
	"implement_goal": {i18n.Mark("Implement"), i18n.Mark("implement")},
	"verify_goal":    {i18n.Mark("Verify"), i18n.Mark("checking")},
	"summarize":      {i18n.Mark("Summarize"), i18n.Mark("summarize")},
}

func phaseTitle(p string) string {
	if n, ok := phaseNames[p]; ok {
		return i18n.Look(n[0])
	}
	return p
}

func phaseShort(p string) string {
	if n, ok := phaseNames[p]; ok {
		return i18n.Look(n[1])
	}
	return strings.ReplaceAll(p, "_", " ")
}

// goalFlowCommand runs /goal-max [intent|subcommand].
func (m *model) goalFlowCommand(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	command := "/goal-max " + args
	word, rest, _ := strings.Cut(args, " ")
	rest = strings.TrimSpace(rest)
	// "status", "goals", "pause", "resume" and "cancel" are commands only
	// alone; "add", "edit", … change goals only while a run is active.
	// Anything else, "/goal-max add rate limiting to the API" included
	// when no run is active, is an intent.
	control := rest == "" && map[string]bool{"status": true, "goals": true, "pause": true, "resume": true, "cancel": true}[word]
	goalOp := map[string]bool{"add": true, "edit": true, "move": true, "skip": true, "postpone": true, "delete": true, "first": true, "check": true}[word]
	if args != "" && !control && !goalOp {
		if goalFlowDisabled() {
			m.sessionReply(command, i18n.T("goal-max is disabled (ONLYBASH_DISABLE_GOAL_FLOW); existing runs stay readable"), true)
			return nil
		}
		return m.startFlowCommand(command, args)
	}
	if m.flow == nil || m.flow.run == nil {
		// Maybe a run another terminal started: look before answering.
		return m.findFlow(&args, false)
	}
	f := m.flow
	if goalOp && !f.active() {
		return m.startFlowCommand(command, args)
	}
	switch word {
	case "":
		m.openInfo("Goals")
		return m.fetchFlowGoals()
	case "status":
		m.sessionReply(command, m.flowStatusText(), false)
		return nil
	case "goals":
		m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt(command, flowWidth)), "\n"))
		return m.fetchFlowGoalsThen(func(l *client.GoalList) string { return m.renderGoalsBlock(l) })
	case "pause", "resume", "cancel":
		if f.run.State.Terminal() {
			m.sessionReply(command, i18n.F("The goal-max has %s; /goal-max <intent> starts a new one", stateWord(string(f.run.State))), true)
			return nil
		}
		if word == "cancel" {
			m.sessionReply(command, i18n.T("Cancel the goal-max? Goals stay listed. (y/n)"), false)
			f.confirmCancel = true
			return nil
		}
		m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt(command, flowWidth)), "\n"))
		return m.flowRunAction(word)
	}
	// Goal changes.
	if f.run.State.Terminal() {
		m.sessionReply(command, i18n.F("The goal-max has %s; its goals can no longer change", stateWord(string(f.run.State))), true)
		return nil
	}
	m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt(command, flowWidth)), "\n"))
	return m.flowGoalCommand(word, rest)
}

// goalFlowDisabled reports ONLYBASH_DISABLE_GOAL_FLOW (PRD-026).
func goalFlowDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ONLYBASH_DISABLE_GOAL_FLOW"))) {
	case "", "0", "false", "no":
		return false
	}
	return true
}

// GoalFlowStart is what onlybash --goal-max starts (PRD-026).
type GoalFlowStart struct {
	Intent      string
	Goals       []string
	Checks      map[int]client.WorkflowCheck // by goal index (PRD-064)
	SkipClarify bool
}

// startFlowAtLaunch is sent by Init when Options.GoalFlow is set.
type startFlowAtLaunch struct{}

// startFlowCommand starts a run with intent.
//
//go:noinline
func (m *model) startFlowCommand(command, intent string) tea.Cmd {
	return m.startFlow(command, client.StartWorkflowRequest{Intent: intent})
}

// startFlow starts a run from a full request (goals, skip clarify).
func (m *model) startFlow(command string, req client.StartWorkflowRequest) tea.Cmd {
	switch {
	case m.viewKey != "":
		m.sessionReply(command, i18n.T("Open your own conversation to start a goal-max (esc leaves the agent's view)"), true)
		return nil
	case m.flow.active():
		m.sessionReply(command, i18n.F("A goal-max is already running on this session (%s). /goal-max cancel first.", m.flowWhere()), true)
		return nil
	case m.goal != nil || m.mainRemote != nil:
		m.sessionReply(command, i18n.T("A /goal is set on this session; /goal clear first, then /goal-max"), true)
		return nil
	case m.running:
		m.sessionReply(command, i18n.T("Wait for this turn to finish (or esc it), then /goal-max"), true)
		return nil
	}
	m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt(command, flowWidth)), "\n"))
	c, sid, agent, permission, modelFrom := m.opts.Client, m.sessionID, m.opts.AgentID, m.opts.Permission, m.modelFrom
	settings, ending := startMetadata(taskMetadata(&m.opts), m.startSource), m.ending
	return func() tea.Msg {
		if c == nil {
			return flowStartedMsg{err: errs.Errorf("no API client configured")}
		}
		wctx, stop := context.WithTimeout(context.Background(), endWait)
		waitEnded(wctx, ending)
		stop()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if sid == "" {
			sess, err := c.CreateSession(ctx, agent)
			if err != nil {
				return flowStartedMsg{err: err}
			}
			sid = sess.ID
			carryModel(ctx, c, modelFrom, sid)
		}
		if permission != "" {
			if err := c.SetPermissionMode(ctx, sid, string(permission)); err != nil {
				return flowStartedMsg{err: errs.Errorf("set goal-max permission mode: %w", err)}
			}
		}
		req.Settings = settings
		run, err := c.StartWorkflow(ctx, sid, req)
		return flowStartedMsg{run: run, sessionID: sid, err: err}
	}
}

// findFlow looks up the session's active run (another terminal's, or one
// this terminal resumed); then re-runs a /goal-max command.
//
//go:noinline
func (m *model) findFlow(then *string, resumed bool) tea.Cmd {
	c, sid, conv := m.opts.Client, m.sessionID, m.conv
	return func() tea.Msg {
		if c == nil || sid == "" {
			return flowFoundMsg{conv: conv, then: then}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		runs, err := c.ListSessionWorkflows(ctx, sid, "running,paused,failed")
		if err != nil || len(runs) == 0 {
			return flowFoundMsg{conv: conv, then: then, resumed: resumed, err: err}
		}
		return flowFoundMsg{conv: conv, run: runs[0], then: then, resumed: resumed}
	}
}

// updateFlow folds a goal-max message into the model.
func (m *model) updateFlow(msg tea.Msg) (*model, tea.Cmd) {
	switch msg := msg.(type) {
	case startFlowAtLaunch:
		g := m.opts.GoalFlow
		if g == nil {
			return m, nil
		}
		return m, m.startFlow("/goal-max "+g.Intent, client.StartWorkflowRequest{Intent: g.Intent, Goals: g.Goals, Checks: g.Checks, SkipClarify: g.SkipClarify})
	case flowStartedMsg:
		if msg.err != nil {
			text := i18n.T("Goal-max did not start. ") + m.errText(msg.err, "/goal-max <intent>")
			if client.IsWorkflowRunActive(msg.err) {
				text = i18n.T("A goal-max is already running on this session. /goal-max cancel first.")
			}
			m.history = append(m.history, m.flowReply(text, true))
			return m, nil
		}
		m.startSource, m.used = "", true
		if m.sessionID == "" {
			m.sessionID = msg.sessionID
		}
		var name tea.Cmd
		if t := m.pendingTitle; t != "" && m.opts.Client != nil {
			m.pendingTitle, name = "", m.saveTitle(m.sessionID, t)
		}
		m.flow = &flowState{run: msg.run, here: true, phase: msg.run.Phase, phaseAt: time.Now()}
		m.history = append(m.history, m.flowReply(i18n.T("Goal-max started · ")+phaseShort(msg.run.Phase), false))
		return m, tea.Batch(name, m.pollFlow())
	case flowFoundMsg:
		if msg.conv != m.conv {
			return m, nil
		}
		if msg.err != nil && msg.then != nil {
			// Not knowing is not the same as having none: "add …" would
			// start a second run.
			command := strings.TrimSpace("/goal-max " + *msg.then)
			m.sessionReply(command, m.errText(msg.err, command), true)
			return m, nil
		}
		if msg.run != nil && (m.flow == nil || m.flow.run == nil || m.flow.run.ID != msg.run.ID) {
			m.flow = &flowState{run: msg.run, phase: msg.run.Phase, attempt: msg.run.Attempt, phaseAt: msg.run.UpdatedAt}
			m.flow.applyContext(msg.run)
			// Follow from now: what happened before is in the transcript.
			if evs, err := m.lastFlowEvents(msg.run.ID); err == nil && len(evs) > 0 {
				m.flow.after = evs[len(evs)-1].Seq
			}
		}
		if msg.resumed && m.flow.active() && m.flow.run.State != core.WorkflowRunning {
			m.history = append(m.history, m.styles.goal.Render("◆ "+i18n.F("This session has a %s goal-max (%s). /goal-max resume to continue.",
				m.flow.run.State, m.flowWhere()))+"\n\n")
		}
		cmds := []tea.Cmd{m.pollFlow()}
		if msg.then != nil {
			if m.flow == nil || m.flow.run == nil {
				command := strings.TrimSpace("/goal-max " + *msg.then)
				if w, rest, _ := strings.Cut(*msg.then, " "); strings.TrimSpace(rest) != "" && w != "" {
					// "add …" with no run: an intent.
					return m, m.startFlowCommand(command, *msg.then)
				}
				m.sessionReply(command, i18n.T("No goal-max on this session. /goal-max <intent> starts one."), true)
				return m, nil
			}
			cmds = append(cmds, m.goalFlowCommand(*msg.then))
		}
		return m, tea.Batch(cmds...)
	case flowEventsMsg:
		f := m.flow
		if f == nil || f.run == nil || f.run.ID != msg.runID {
			return m, nil
		}
		f.polling = false
		if msg.err != nil {
			return m, tea.Tick(2*time.Second, func(time.Time) tea.Msg { return flowRetryMsg{runID: msg.runID} })
		}
		var cmds []tea.Cmd
		refresh := false
		for _, ev := range msg.events {
			f.after = max(f.after, ev.Seq)
			if cmd := m.applyFlowEvent(ev); cmd != nil {
				cmds = append(cmds, cmd)
			}
			if strings.HasPrefix(ev.Type, "goal.") || ev.Type == "workflow.transition" {
				refresh = true
			}
		}
		if refresh && m.info != nil && len(m.info.tabs) == 1 && m.info.tabs[0] == "Goals" {
			cmds = append(cmds, m.fetchFlowGoals())
		}
		if f.active() {
			cmds = append(cmds, m.pollFlow())
		}
		return m, tea.Batch(cmds...)
	case flowWaitMsg:
		f := m.flow
		if f != nil && f.run != nil && f.run.ID == msg.runID && f.waitTask == msg.taskID && !(m.running && m.taskID == msg.taskID) {
			if m.running {
				// Another turn shows; check again after it.
				return m, flowWaitTimeout(msg.runID, msg.taskID)
			}
			f.waitTask = ""
			return m, m.drainFlow()
		}
	case flowRetryMsg:
		if m.flow != nil && m.flow.run != nil && m.flow.run.ID == msg.runID {
			return m, m.pollFlow()
		}
	case flowGoalsMsg:
		if m.flow == nil || m.flow.run == nil || m.flow.run.ID != msg.runID {
			return m, nil
		}
		m.flow.goalsErr = ""
		if msg.err != nil {
			m.flow.goalsErr = m.errText(msg.err, "/goal-max")
		} else {
			m.flow.goals = msg.list
			if n := len(msg.list.Visible()); m.flow.sel >= n {
				m.flow.sel = max(0, n-1)
			}
		}
	case flowRunMsg:
		if msg.err != nil {
			m.history = append(m.history, m.flowReply(m.errText(msg.err, ""), true))
			return m, nil
		}
		if m.flow != nil && msg.run != nil {
			m.flow.run = msg.run
		}
		switch msg.verb {
		case "pause":
			m.history = append(m.history, m.flowReply(i18n.T("Pausing · the phase turn finishes first; /goal-max resume continues"), false))
		case "resume":
			m.history = append(m.history, m.flowReply(i18n.T("Resumed · ")+phaseShort(msg.run.Phase), false))
		case "cancel":
			m.history = append(m.history, m.flowReply(i18n.T("Goal-max cancelled · goals stay listed (/goal-max goals)"), false))
		}
		if msg.run != nil && msg.run.Unsaved != "" {
			m.history = append(m.history, m.noticeLine(stripANSI(msg.run.Unsaved)))
		}
		return m, m.pollFlow()
	case flowOpMsg:
		if msg.err != nil {
			if client.IsRevisionConflict(msg.err) {
				said := i18n.T("The goal list changed. Showing it again.")
				if m.flow != nil && m.flow.goals != nil {
					said = i18n.F("The goal list changed (revision %d). Showing it again.", m.flow.goals.Revision)
				}
				m.history = append(m.history, m.flowReply(said, true))
				m.openInfo("Goals")
				return m, m.fetchFlowGoals()
			}
			m.history = append(m.history, m.flowReply(m.errText(msg.err, ""), true))
			return m, nil
		}
		if m.flow != nil && msg.list != nil {
			m.flow.goals = msg.list
		}
		m.history = append(m.history, m.flowReply(msg.text, false))
	}
	return m, nil
}

// applyContext reads the status-line facts from a run record.
func (f *flowState) applyContext(run *core.WorkflowRun) {
	f.phase, f.attempt = run.Phase, run.Attempt
	var c struct {
		Goals struct {
			ActiveID string `json:"active_goal_id"`
			Goals    []struct {
				ID     string `json:"goal_id"`
				Status string `json:"status"`
			} `json:"goals"`
		} `json:"goals"`
	}
	if json.Unmarshal(run.Context, &c) != nil {
		return
	}
	n, idx := 0, 0
	for _, g := range c.Goals.Goals {
		if g.Status == "deleted" {
			continue
		}
		n++
		if g.ID == c.Goals.ActiveID {
			idx = n
		}
	}
	f.goalCount, f.goalIndex = n, idx
}

func (m *model) lastFlowEvents(runID string) ([]*core.Event, error) {
	c := m.opts.Client
	if c == nil {
		return nil, errs.Errorf("no client")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return c.WorkflowRunEvents(ctx, runID, 0, 0)
}

// pollFlow long-polls the run's next events.
//
//go:noinline
func (m *model) pollFlow() tea.Cmd {
	f := m.flow
	if f == nil || f.run == nil || f.polling || m.opts.Client == nil {
		return nil
	}
	f.polling = true
	c, id, after := m.opts.Client, f.run.ID, f.after
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		evs, err := c.WorkflowRunEvents(ctx, id, after, 20)
		return flowEventsMsg{runID: id, events: evs, err: err}
	}
}

// applyFlowEvent takes one run event: its facts update the status line at
// once; its row waits, in order, until the terminal has shown the phase
// turn before it (a terminal that follows behind fast phases would
// otherwise print a phase's rows before that phase's own turn).
func (m *model) applyFlowEvent(ev *core.Event) tea.Cmd {
	f := m.flow
	if st, _ := ev.Data["state"].(string); st != "" {
		f.run.State = core.WorkflowRunState(st)
	}
	m.flowPaused(ev)
	switch ev.Type {
	case "workflow.phase":
		f.phase, _ = ev.Data["phase"].(string)
		f.run.Phase = f.phase
		f.attempt, f.limit = intOf(ev.Data["attempt"]), intOf(ev.Data["attempt_limit"])
		f.goalCount = intOf(ev.Data["goal_count"])
		f.goalIndex = 0
		if _, ok := ev.Data["goal_index"]; ok {
			f.goalIndex = intOf(ev.Data["goal_index"]) + 1
		}
		f.phaseAt = ev.At
		if id, _ := ev.Data["task_id"].(string); id != "" {
			f.lastTask = id
		}
	case "goal.list_initialized", "goal.list_mutated", "goal.plan_mutated", "goal.verified":
		if _, ok := ev.Data["goal_count"]; ok {
			f.goalCount = intOf(ev.Data["goal_count"])
		}
		if _, ok := ev.Data["active_goal_index"]; ok && f.goalIndex > 0 {
			f.goalIndex = intOf(ev.Data["active_goal_index"]) + 1
		}
	case "question.asked":
		// The give-up question (023 §4) is asked after its phase task ended.
		if m.question == nil {
			m.openQuestions(ev)
		}
		return nil
	}
	f.queue = append(f.queue, ev)
	return m.drainFlow()
}

// drainFlow renders queued events while nothing is shown ahead of them;
// a phase event starts following its task and the rest wait for its turn.
func (m *model) drainFlow() tea.Cmd {
	f := m.flow
	var cmds []tea.Cmd
	for len(f.queue) > 0 && !m.running && f.waitTask == "" {
		ev := f.queue[0]
		f.queue = f.queue[1:]
		if row := m.flowRow(ev); row != "" {
			m.history = append(m.history, row)
		}
		if id, _ := ev.Data["task_id"].(string); ev.Type == "workflow.phase" && id != "" {
			f.waitTask = id
			cmds = append(cmds, m.followPhaseTask(id), flowWaitTimeout(f.run.ID, id))
		}
	}
	return tea.Batch(cmds...)
}

// flowRow is an event's transcript row ("" for none).
func (m *model) flowRow(ev *core.Event) string {
	row := flowEventRow(m.styles, ev, flowWidth, m.flow.run)
	if row != "" && ev.Type == "workflow.completed" {
		if s, _ := ev.Data["summary"].(string); s != "" {
			row += RenderAssistant(&m.opts, s, flowWidth)
		}
		if files := strList(ev.Data["files_affected"]); len(files) > 0 {
			row += m.styles.dim.Render("  "+i18n.T("Files: ")+strings.Join(files, ", ")) + "\n\n"
		}
	}
	return row
}

// flowWaitMsg gives up waiting for a phase turn that never showed (a task
// this terminal could not follow), so the rows behind it are not stuck.
type flowWaitMsg struct{ runID, taskID string }

func flowWaitTimeout(runID, taskID string) tea.Cmd {
	return tea.Tick(8*time.Second, func(time.Time) tea.Msg { return flowWaitMsg{runID: runID, taskID: taskID} })
}

// flowTurnEnded releases the rows waiting for the turn that just ended.
func (m *model) flowTurnEnded(taskID string) tea.Cmd {
	f := m.flow
	if f == nil {
		return nil
	}
	if f.waitTask == taskID {
		f.waitTask = ""
	}
	return m.drainFlow()
}

// followPhaseTask streams a phase task like a turn a message started.
func (m *model) followPhaseTask(taskID string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		t, err := c.GetTask(ctx, taskID)
		if err != nil {
			// Submitted a moment after its event: the inbox check finds it.
			return nil
		}
		return inboxMsg{task: t}
	}
}

func (m *model) flowReply(text string, failed bool) string {
	style := m.styles.dim
	if failed {
		style = m.styles.red
	}
	const indent = "   "
	wrapped := ansi.Wrap(text, flowWidth, "")
	return m.styles.dim.Render("■  ") + style.Render(strings.ReplaceAll(wrapped, "\n", "\n"+indent)) + "\n\n"
}

// flowWhere is "implement · goal 3 of 7".
func (m *model) flowWhere() string {
	f := m.flow
	if f == nil || f.run == nil {
		return ""
	}
	s := phaseShort(f.phase)
	if f.run.State == core.WorkflowPaused {
		s = i18n.T("paused · ") + s
	}
	if f.goalIndex > 0 && f.goalCount > 0 {
		s += i18n.F(" · goal %d of %d", f.goalIndex, f.goalCount)
	}
	return s
}

func (m *model) flowStatusText() string {
	f := m.flow
	if f == nil || f.run == nil {
		return i18n.T("No goal-max on this session")
	}
	s := i18n.F("Goal-max %s · %s", stateWord(string(f.run.State)), m.flowWhere())
	if f.attempt > 1 && f.limit > 0 {
		s += i18n.F(" · attempt %d/%d", f.attempt, f.limit)
	}
	if f.run.PauseReason != "" {
		s += " · " + pauseWords(f.run.PauseReason)
	}
	if at := f.run.ResumeAt; at != nil {
		s += i18n.F(" · goes on by itself at %s", core.ClockTime(*at, time.Now()))
	}
	if f.run.PauseDetail != "" {
		s += " · " + truncate(f.run.PauseDetail, 200)
	}
	return s + " · " + truncate(f.run.Intent, 60)
}

// flowIndicator is the status-line segment, "" with no active run.
func (m *model) flowIndicator() string {
	f := m.flow
	if !f.active() {
		return ""
	}
	parts := []string{"◆ goal-max"}
	switch {
	case f.run.State == core.WorkflowPaused && f.run.ResumeAt != nil:
		parts = append(parts, i18n.F("waits until %s", core.ClockTime(*f.run.ResumeAt, time.Now())))
	case f.run.State == core.WorkflowPaused:
		parts = append(parts, i18n.T("paused"))
	case f.run.State == core.WorkflowFailed:
		parts = append(parts, i18n.T("stopped"))
	}
	parts = append(parts, phaseShort(f.phase))
	if f.goalIndex > 0 && f.goalCount > 0 {
		parts = append(parts, i18n.F("goal %d/%d", f.goalIndex, f.goalCount))
	}
	if f.attempt > 1 && f.limit > 0 {
		parts = append(parts, i18n.F("attempt %d/%d", f.attempt, f.limit))
	}
	if !f.here {
		parts = append(parts, i18n.T("driven by the daemon"))
	}
	s := strings.Join(parts, " · ")
	if f.run.State == core.WorkflowRunning && !f.run.CreatedAt.IsZero() {
		s += " (" + flowDuration(time.Since(f.run.CreatedAt).Round(time.Second)) + ")"
	}
	return s
}

// flowRunAction pauses, resumes or cancels the run.
func (m *model) flowRunAction(verb string) tea.Cmd {
	c, id := m.opts.Client, m.flow.run.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var (
			run *core.WorkflowRun
			err error
		)
		switch verb {
		case "pause":
			run, err = c.PauseWorkflowRun(ctx, id, "")
		case "resume":
			run, err = c.ResumeWorkflowRun(ctx, id)
		case "cancel":
			run, err = c.CancelWorkflowRun(ctx, id)
		}
		return flowRunMsg{run: run, verb: verb, err: err}
	}
}

// confirmFlowCancel answers "Cancel the goal-max? (y/n)".
func (m *model) confirmFlowCancel(text string) tea.Cmd {
	m.flow.confirmCancel = false
	m.addPrompt(text)
	if a := strings.ToLower(strings.TrimSpace(text)); a == "y" || a == "yes" || i18n.Current() == "de" && (a == "j" || a == "ja") {
		return m.flowRunAction("cancel")
	}
	m.history = append(m.history, m.flowReply(i18n.T("Kept the goal-max running"), false))
	return nil
}

//go:noinline
func (m *model) fetchFlowGoals() tea.Cmd {
	return m.fetchFlowGoalsThen(nil)
}

// fetchFlowGoalsThen reads the goal list; then, when set, renders a reply
// from it into the transcript.
//
//go:noinline
func (m *model) fetchFlowGoalsThen(then func(*client.GoalList) string) tea.Cmd {
	f := m.flow
	if f == nil || f.run == nil || m.opts.Client == nil {
		return nil
	}
	c, id := m.opts.Client, f.run.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		l, err := c.Goals(ctx, id)
		if then != nil {
			if err != nil {
				return flowOpMsg{err: err}
			}
			return flowOpMsg{text: then(l), list: l}
		}
		return flowGoalsMsg{runID: id, list: l, err: err}
	}
}

// flowGoalCommand runs add, edit, move, skip, postpone, delete and first.
// N is the 1-based position the person saw; it resolves to a goal id with
// the revision it was rendered at, sent as If-Match.
func (m *model) flowGoalCommand(word, rest string) tea.Cmd {
	f := m.flow
	c, id := m.opts.Client, f.run.ID
	shown := f.goals
	usage := map[string]string{
		"add": "/goal-max add [@N] <text>", "edit": "/goal-max edit <N> <text>", "move": "/goal-max move <N> <M>",
		"skip": "/goal-max skip <N> [reason]", "postpone": "/goal-max postpone <N> [reason]",
		"delete": "/goal-max delete <N> [reason]", "first": "/goal-max first <N> [reason]",
		"check": "/goal-max check <N> <command> · /goal-max check <N> clear",
	}[word]
	bad := func() tea.Cmd {
		return func() tea.Msg { return flowOpMsg{err: errors.New(i18n.F("usage: %s", usage))} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		l := shown
		if l == nil {
			var err error
			if l, err = c.Goals(ctx, id); err != nil {
				return flowOpMsg{err: err}
			}
		}
		vis := l.Visible()
		pos := func(s string) (int, bool) {
			n, err := strconv.Atoi(strings.TrimPrefix(s, "#"))
			return n - 1, err == nil && n >= 1 && n <= len(vis)
		}
		arg, tail, _ := strings.Cut(rest, " ")
		tail = strings.TrimSpace(tail)
		switch word {
		case "add":
			var at *int
			text := rest
			if strings.HasPrefix(arg, "@") {
				n, err := strconv.Atoi(arg[1:])
				if err != nil || n < 1 || n > len(vis)+1 {
					return bad()()
				}
				i := n - 1
				at, text = &i, tail
			}
			if strings.TrimSpace(text) == "" {
				return bad()()
			}
			nl, err := c.AddGoal(ctx, id, l.Revision, text, at)
			if err != nil {
				return flowOpMsg{err: err}
			}
			n := len(nl.Visible())
			if at != nil {
				n = *at + 1
			}
			return flowOpMsg{text: i18n.F("Goal %d added · %s", n, truncate(text, 60)), list: nl}
		case "edit":
			i, ok := pos(arg)
			if !ok || tail == "" {
				return bad()()
			}
			nl, err := c.EditGoal(ctx, id, l.Revision, vis[i].ID, tail)
			if err != nil {
				return flowOpMsg{err: err}
			}
			return flowOpMsg{text: i18n.F("Goal %d edited", i+1), list: nl}
		case "check":
			i, ok := pos(arg)
			if !ok || tail == "" {
				return bad()()
			}
			if tail == "clear" {
				nl, err := c.ClearGoalCheck(ctx, id, l.Revision, vis[i].ID)
				if err != nil {
					return flowOpMsg{err: err}
				}
				return flowOpMsg{text: i18n.F("Goal %d has no check now", i+1), list: nl}
			}
			nl, err := c.SetGoalCheck(ctx, id, l.Revision, vis[i].ID, client.WorkflowCheck{Command: tail})
			if err != nil {
				return flowOpMsg{err: err}
			}
			return flowOpMsg{text: i18n.F("Goal %d is verified only if this exits 0 · %s", i+1, truncate(tail, 60)), list: nl}
		case "move":
			i, ok := pos(arg)
			j, ok2 := pos(tail)
			if !ok || !ok2 {
				return bad()()
			}
			nl, err := c.MoveGoal(ctx, id, l.Revision, vis[i].ID, j)
			if err != nil {
				return flowOpMsg{err: err}
			}
			return flowOpMsg{text: i18n.F("Goal %d moved to %d", i+1, j+1), list: nl}
		default:
			i, ok := pos(arg)
			if !ok {
				return bad()()
			}
			op := word
			if op == "first" {
				op = "bring_forward"
			}
			reason := tail
			if reason == "" {
				reason = "by the person"
			}
			nl, err := c.ControlGoal(ctx, id, l.Revision, vis[i].ID, op, reason)
			if err != nil {
				return flowOpMsg{err: err}
			}
			if nl.Requested {
				return flowOpMsg{text: goalRequested(op, i+1) + i18n.T(" · the current turn stops and it applies"), list: nl}
			}
			return flowOpMsg{text: goalDone(op, i+1), list: nl}
		}
	}
}

// goalGlyph marks a goal's status, as todo_rows.go does where they meet.
func goalGlyph(st *styles, status string) string {
	switch status {
	case "verified":
		return st.green.Render("✔")
	case "active":
		return st.goal.Render("●")
	case "postponed":
		return st.dim.Render("◌")
	case "skipped":
		return st.dim.Render("⊘")
	case "deleted":
		return st.dim.Render("✕")
	}
	return "○"
}

// goalCheckLine is a goal's check: its outcome, who set it, the command.
func goalCheckLine(st *styles, g client.WorkflowGoal, width int) string {
	outcome := g.CheckOutcome()
	style := st.dim
	switch {
	case g.CheckResult == nil:
	case g.CheckResult.Outcome == "passed":
		style = st.green
	default:
		style = st.red
	}
	return style.Render(i18n.T("check ")+goalOutcome(&g)) + st.dim.Render(truncate(i18n.F(" · set by %s · ", i18n.Look(g.Check.Source))+strings.Join(strings.Fields(g.Check.Command), " "), max(10, width-len(outcome)-6)))
}

func goalNote(g client.WorkflowGoal, phase string) string {
	switch g.Status {
	case "verified":
		return i18n.N(g.Attempts, "%d attempt", "%d attempts")
	case "active":
		if g.ControlRequest != nil {
			return i18n.F("%s requested", i18n.Look(opWord(g.ControlRequest.Operation)))
		}
		if phase == "verify_goal" {
			return i18n.T("checking")
		}
		return i18n.T("implementing")
	case "postponed":
		return i18n.T("postponed")
	case "skipped", "deleted":
		if g.Reason != "" && g.Reason != "by the person" {
			return i18n.Look(g.Status) + " · " + g.Reason
		}
		return i18n.Look(g.Status)
	}
	return ""
}

// goalsTab is the info sheet's Goals page.
func (m *model) goalsTab(width int) []string {
	st, f := m.styles, m.flow
	if f == nil || f.run == nil {
		return []string{st.dim.Render(i18n.T("No goal-max on this session. /goal-max <intent> starts one."))}
	}
	head := fmt.Sprintf("Goal-max · %s · %s", stateWord(string(f.run.State)), phaseShort(f.phase))
	if f.goals != nil {
		head += i18n.F(" · revision %d", f.goals.Revision)
	}
	if !f.run.CreatedAt.IsZero() {
		head += " · " + flowDuration(time.Since(f.run.CreatedAt).Round(time.Second))
	}
	lines := []string{head, st.dim.Render(i18n.T("Intent: ") + truncate(f.run.Intent, max(10, width-14))), ""}
	if f.goalsErr != "" {
		lines = append(lines, strings.Split(strings.TrimRight(ansi.Wrap(i18n.T("Could not read the goal list. ")+f.goalsErr, max(20, width-4), ""), "\n"), "\n")...)
		for i := 3; i < len(lines); i++ {
			lines[i] = st.red.Render(lines[i])
		}
		if f.goals == nil {
			return lines
		}
		lines = append(lines, "")
	}
	if f.goals == nil {
		return append(lines, st.dim.Render(i18n.T("Loading the goal list…")))
	}
	vis := f.goals.Visible()
	if len(vis) == 0 {
		lines = append(lines, st.dim.Render(i18n.T("No goals yet · they are decided after clarify")))
	}
	// Room for the cursor, glyph and number (9), a gap and the note (~26),
	// inside the sheet's margins (4).
	textW := max(10, width-40)
	for i, g := range vis {
		cursor := "  "
		if i == f.sel {
			cursor = st.goal.Render("❯ ")
		}
		text := truncate(g.Text, textW)
		row := fmt.Sprintf("%s%s %-3d %s", st.hit(hitEnter, i, i == f.sel)+cursor, goalGlyph(st, g.Status), i+1, text)
		if note := goalNote(g, f.goals.Phase); note != "" {
			row += strings.Repeat(" ", max(2, textW-len([]rune(text))+2)) + st.dim.Render(note)
		}
		lines = append(lines, row)
		if g.Check != nil {
			lines = append(lines, "       "+goalCheckLine(st, g, max(10, width-12)))
		}
		if f.detail && i == f.sel {
			lines = append(lines, m.goalDetail(g, width)...)
		}
	}
	for _, g := range f.goals.Goals {
		if g.Status == "deleted" {
			lines = append(lines, fmt.Sprintf("  %s     %s  %s", goalGlyph(st, g.Status), st.dim.Render(truncate(g.Text, textW)), st.dim.Render(goalNote(g, ""))))
		}
	}
	return lines
}

func (m *model) goalDetail(g client.WorkflowGoal, width int) []string {
	st := m.styles
	rows := [][2]string{{"Id", g.ID}, {i18n.T("Text"), g.Text}, {i18n.T("Created"), i18n.F("by %s at revision %d", i18n.Look(g.CreatedBy), g.CreatedRevision)},
		{i18n.T("Attempts"), strconv.Itoa(g.Attempts)}}
	if g.ImplementationSummary != "" {
		rows = append(rows, [2]string{i18n.T("Implemented"), g.ImplementationSummary})
	}
	if g.VerificationEvidence != "" {
		rows = append(rows, [2]string{i18n.T("Evidence"), g.VerificationEvidence})
	}
	if r := g.CheckResult; r != nil {
		if r.Reason != "" {
			rows = append(rows, [2]string{i18n.T("Check"), r.Reason})
		}
		if r.OutputTail != "" {
			rows = append(rows, [2]string{i18n.T("Check output"), r.OutputTail})
		}
	}
	if len(g.Files) > 0 {
		rows = append(rows, [2]string{i18n.T("Files"), strings.Join(g.Files, ", ")})
	}
	if g.Reason != "" {
		rows = append(rows, [2]string{i18n.T("Reason"), g.Reason})
	}
	var out []string
	for _, l := range m.kv(rows) {
		for _, w := range strings.Split(ansi.Wrap(l, max(10, width-12), " "), "\n") {
			out = append(out, "       "+w)
		}
	}
	return append(out, st.dim.Render(""))
}

var goalsHint = i18n.Mark("↑↓ select · enter details · a add · e edit · m move · s skip · p postpone · d delete · f first · esc close")

// handleGoalsKey runs the Goals tab's keys; handled is false for keys the
// sheet's own handler takes (esc).
func (m *model) handleGoalsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	f := m.flow
	if f == nil || f.goals == nil {
		return nil, false
	}
	vis := f.goals.Visible()
	n := strconv.Itoa(f.sel + 1)
	prefill := func(s string) (tea.Cmd, bool) {
		m.info = nil
		m.input.SetValue(s)
		m.notePaste("goal: " + s) // the model may have written it
		m.input.CursorEnd()
		return nil, true
	}
	switch msg.String() {
	case "up", "k":
		if f.sel > 0 {
			f.sel--
		}
		return nil, true
	case "down", "j":
		if f.sel < len(vis)-1 {
			f.sel++
		}
		return nil, true
	case "enter":
		f.detail = !f.detail
		return nil, true
	case "a":
		return prefill("/goal-max add ")
	case "e":
		if len(vis) > 0 {
			return prefill("/goal-max edit " + n + " " + vis[f.sel].Text)
		}
	case "m":
		if len(vis) > 0 {
			return prefill("/goal-max move " + n + " ")
		}
	case "s", "p", "d", "f":
		if len(vis) == 0 || !f.active() {
			return nil, true
		}
		word := map[string]string{"s": "skip", "p": "postpone", "d": "delete", "f": "first"}[msg.String()]
		m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt("/goal-max "+word+" "+n, flowWidth)), "\n"))
		return m.flowGoalCommand(word, n), true
	}
	return nil, false
}

// renderGoalsBlock is /goal-max goals: the list as a transcript block.
func (m *model) renderGoalsBlock(l *client.GoalList) string {
	st := m.styles
	vis := l.Visible()
	if len(vis) == 0 {
		return i18n.T("No goals yet · they are decided after clarify")
	}
	var b textBuilder
	b.WriteString(i18n.F("%d goals · revision %d", len(vis), l.Revision))
	for i, g := range vis {
		fmt.Fprintf(&b, "\n%s %d. %s", goalGlyph(st, g.Status), i+1, g.Text)
		if note := goalNote(g, l.Phase); note != "" && g.Status != "pending" {
			b.WriteString(" · " + note)
		}
		if g.Check != nil {
			b.WriteString("\n     " + goalCheckLine(st, g, 100))
		}
	}
	return b.String()
}

// flowEventRow renders a run event as a transcript row; "" for events
// with no row of their own.
func flowEventRow(st *styles, ev *core.Event, width int, run *core.WorkflowRun) string {
	d := ev.Data
	str := func(k string) string { s, _ := d[k].(string); return s }
	wrap := func(text string, style func(...string) string) string {
		// Line by line: a multi-line Render pads every line to one width.
		const indent = "     "
		lines := strings.Split(ansi.Wrap(text, max(1, width-len(indent)), ""), "\n")
		for i, l := range lines {
			lines[i] = style(l)
		}
		return strings.Join(lines, "\n"+indent)
	}
	// sub rows are flush left, in line with the phase's ◆ header; their
	// wrapped lines line up after the connector.
	sub := func(text string) string {
		const indent = "   "
		lines := strings.Split(ansi.Wrap(text, max(1, width-len(indent)), ""), "\n")
		for i, l := range lines {
			lines[i] = st.dim.Render(l)
		}
		return st.dim.Render("■  ") + strings.Join(lines, "\n"+indent) + "\n\n"
	}
	header := func(text string) string {
		return st.goal.Render("◆ ") + st.bold.Render(text) + "\n\n"
	}
	goalN := func(idxKey string) string {
		return i18n.F("%d of %d", intOf(d[idxKey])+1, intOf(d["goal_count"]))
	}
	switch ev.Type {
	case "workflow.phase":
		p := str("phase")
		if _, ok := d["goal_index"]; ok && (p == "implement_goal" || p == "verify_goal") {
			return header(i18n.F("Goal %s · %s · %s", goalN("goal_index"), phaseTitle(p), str("goal_text")))
		}
		return header(phaseTitle(p))
	case "workflow.transition":
		from, to := str("from"), str("to")
		switch {
		case from == "clarify":
			return sub(i18n.T("Clarification recorded"))
		case from == "implement_goal" && to == "verify_goal":
			return sub(i18n.N(len(strList(d["files"])), "Implemented · %d file", "Implemented · %d files"))
		case from == "verify_goal" && d["satisfied"] == false:
			row := st.red.Render("  ✗ ") + i18n.F("Not satisfied yet · back to implementing (attempt %d)", intOf(d["attempt"])) + "\n"
			if ev := flowFirstLine(str("evidence")); ev != "" {
				row += st.dim.Render("     "+truncate(ev, max(10, width-6))) + "\n"
			}
			return row + "\n"
		}
		return ""
	case "goal.list_initialized":
		goals, _ := d["goals"].([]any)
		var b textBuilder
		n := intOf(d["goal_count"])
		b.WriteString(i18n.N(n, "%d goal", "%d goals"))
		for i, g := range goals {
			gm, _ := g.(map[string]any)
			t, _ := gm["text"].(string)
			fmt.Fprintf(&b, "\n%d. %s", i+1, t)
		}
		if n > len(goals) {
			b.WriteString("\n" + i18n.F("… %d more (/goal-max goals)", n-len(goals)))
		}
		return sub(b.String())
	case "goal.list_mutated":
		by := i18n.T("Plan updated")
		if str("source") == "person" {
			by = i18n.T("Plan updated by you")
		}
		pos := intOf(d["index"]) + 1
		what := map[string]string{
			"append": i18n.F("goal %d of %d, added at the end", pos, intOf(d["goal_count"])),
			"insert": i18n.F("goal %d of %d, added", pos, intOf(d["goal_count"])),
			"edit":   i18n.F("goal %d edited", pos),
			"move":   i18n.F("a goal moved to position %d", pos),

			"check_set":     i18n.F("goal %d has a new check", pos),
			"check_cleared": i18n.F("goal %d has no check now", pos),
		}[str("operation")]
		row := strings.TrimSuffix(header(by+" · "+what), "\n")
		if c := str("check"); c != "" {
			row += st.dim.Render("■  "+truncate(strings.Join(strings.Fields(c), " "), max(10, width-4))) + "\n"
		} else if t := str("text"); t != "" && str("operation") != "move" {
			row += st.dim.Render("■  "+truncate(t, max(10, width-4))) + "\n"
		}
		if str("active_goal_id") != "" && str("source") == "model" {
			row += st.dim.Render("■  "+i18n.T("the current goal continues")) + "\n"
		}
		return row + "\n"
	case "goal.control_requested":
		row := st.dim.Render("■  ") + goalRequested(str("operation"), intOf(d["index"])+1) + i18n.T(" · applied when this turn ends") + "\n"
		if r := str("reason"); r != "" && r != "by the person" {
			row += st.dim.Render("   "+truncate(r, max(10, width-4))) + "\n"
		}
		return row + "\n"
	case "goal.plan_mutated":
		text := goalDone(str("operation"), intOf(d["index"])+1)
		if r := str("reason"); r != "" && r != "by the person" {
			text += " · «" + truncate(r, 80) + "»"
		}
		if d["had_person_check"] == true {
			text += i18n.T(" · your check had not passed")
		}
		return sub(text)
	case "goal.check_started":
		return sub(i18n.T("Running the check · ") + truncate(strings.Join(strings.Fields(str("command")), " "), max(10, width-28)))
	case "goal.check_finished":
		switch str("outcome") {
		case "passed":
			return st.green.Render("  ✔ ") + i18n.T("Check passed") + "\n\n"
		case "failed":
			return st.red.Render("  ✗ ") + i18n.F("Check failed (exit %d)", intOf(d["exit_code"])) + "\n\n"
		}
		row := st.yellow.Render("  ! ") + i18n.T("Check not run · the goal is not verified") + "\n"
		if r := flowFirstLine(str("reason")); r != "" {
			row += st.dim.Render("     "+truncate(r, max(10, width-6))) + "\n"
		}
		return row + "\n"
	case "goal.verified":
		att := i18n.N(intOf(d["attempts"]), "%d attempt", "%d attempts")
		return st.green.Render("  ✔ ") + i18n.F("Goal %s verified (%s)", goalN("index"), att) + "\n\n"
	case "workflow.phase_retry":
		why := i18n.F("the turn ended before %s was called", str("expected_tool"))
		label := i18n.F("retry %d of %d", intOf(d["count"]), intOf(d["limit"]))
		if str("kind") == "working" {
			label = i18n.F("continuing %d of %d", intOf(d["count"]), intOf(d["limit"]))
			why = i18n.F("the turn ran out before %s was called", str("expected_tool"))
		}
		return st.yellow.Render("⟳ ") + st.dim.Render(fmt.Sprintf("%s · %s · %s", phaseShort(str("phase")), label, why)) + "\n\n"
	case "workflow.paused":
		reason := str("reason")
		if reason == "" || reason == "person" {
			reason = i18n.T("by you")
		}
		head, then := i18n.T("Goal-max paused"), "/goal-max resume"
		if at, err := time.Parse(time.RFC3339, str("resume_at")); err == nil {
			head, then = i18n.T("Goal-max waits"), i18n.F("goes on by itself at %s, or now with /goal-max resume", core.ClockTime(at, time.Now()))
		}
		row := st.yellow.Render("∷ ") + wrap(head+" · "+pauseWords(reason)+" · "+then, func(s ...string) string { return strings.Join(s, " ") }) + "\n"
		if d := flowFirstLine(str("detail")); d != "" {
			row += st.dim.Render("     ") + wrap(d, st.dim.Render) + "\n"
		}
		return row + "\n"
	case "workflow.resumed":
		return sub(i18n.T("Goal-max resumed · ") + phaseShort(str("phase")))
	case "workflow.failed":
		reason := str("fail_reason")
		if reason == "" {
			reason = str("reason")
		}
		row := st.red.Render("✗ ") + i18n.T("Goal-max stopped · /goal-max resume tries again") + "\n"
		if r := flowFirstLine(reason); r != "" {
			row += st.dim.Render("     ") + wrap(r, st.dim.Render) + "\n"
		}
		return row + "\n"
	case "workflow.cancelled":
		return st.red.Render("✗ ") + i18n.T("Goal-max cancelled · goals stay listed (/goal-max goals)") + "\n\n"
	case "workflow.completed":
		g, _ := d["goals"].(map[string]any)
		counts := []string{i18n.F("%d verified", intOf(g["verified"]))}
		if n := intOf(g["skipped"]); n > 0 {
			counts = append(counts, i18n.F("%d skipped", n))
		}
		took := ""
		if run != nil && !run.CreatedAt.IsZero() {
			took = flowDuration(ev.At.Sub(run.CreatedAt).Round(time.Second))
			n := len(run.PhaseTasks)
			if _, ok := d["phase_tasks"]; ok {
				n = intOf(d["phase_tasks"]) // the run's own count; the local record may be stale
			}
			if n > 0 {
				took += i18n.N(n, " · %d phase turn", " · %d phase turns")
			}
			took = " (" + took + ")"
		}
		return st.green.Render("✔ ") + st.bold.Render(i18n.T("Goal-max complete")+took) + " · " + strings.Join(counts, ", ") + "\n\n"
	}
	return ""
}

// goalWords are what goals and those who set them are called.
var _ = []string{i18n.Mark("skipped"), i18n.Mark("deleted"), i18n.Mark("person"), i18n.Mark("model"), i18n.Mark("skip"), i18n.Mark("postpone"),
	i18n.Mark("delete"), i18n.Mark("bring forward"), i18n.Mark("not run yet"), i18n.Mark("not run"), i18n.Mark("passed")}

// goalOutcome is what the check of a goal said.
func goalOutcome(g *client.WorkflowGoal) string {
	if g.CheckResult != nil && g.CheckResult.Outcome == "failed" {
		return i18n.F("failed (exit %d)", g.CheckResult.ExitCode)
	}
	return i18n.Look(g.CheckOutcome())
}

// goalRequested says what was asked for goal n, and goalDone what became of it.
func goalRequested(op string, n int) string {
	switch op {
	case "skip":
		return i18n.F("Skip goal %d requested", n)
	case "postpone":
		return i18n.F("Postpone goal %d requested", n)
	case "delete":
		return i18n.F("Delete goal %d requested", n)
	}
	return i18n.F("Bring forward goal %d requested", n)
}

func goalDone(op string, n int) string {
	switch op {
	case "skip":
		return i18n.F("Goal %d skipped", n)
	case "postpone":
		return i18n.F("Goal %d postponed", n)
	case "delete":
		return i18n.F("Goal %d deleted", n)
	}
	return i18n.F("Goal %d moved first", n)
}

func opWord(op string) string {
	if op == "bring_forward" {
		return "bring forward"
	}
	return op
}

func flowFirstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

//go:noinline
func intOf(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

func strList(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// phaseTaskBrief is a phase task's row in the agents hub: "goal-max ·
// implement · goal 3/7".
func phaseTaskBrief(md map[string]string) string {
	s := "goal-max · " + phaseShort(md[core.MetaWorkflowPhase])
	if g := md["workflow_goal"]; g != "" {
		s += i18n.F(" · goal %s", g)
	}
	return s
}

// resumeFlowAfterPrompt resumes a paused goal-max once the person's
// message has started (023 §5): the run waits for that turn, then goes on.
func (m *model) resumeFlowAfterPrompt() tea.Cmd {
	f := m.flow
	if !f.active() || f.run.State != core.WorkflowPaused || m.opts.Client == nil || m.viewKey != "" {
		return nil
	}
	return m.flowRunAction("resume")
}

// flowPhaseTask reports whether the turn on screen is a goal-max phase
// task (followed, not started here).
func (m *model) flowPhaseTask() bool {
	return m.running && m.autoTurn && m.taskID != "" && m.flow != nil && m.flow.run != nil && containsID(m.flow.run.PhaseTasks, m.taskID, m.flow.lastTask)
}

func containsID(ids []string, id, extra string) bool {
	if id == extra {
		return true
	}
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// flowDuration is "42m", "1h 5m" or "12s".
func flowDuration(d time.Duration) string {
	d = max(0, d)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}
