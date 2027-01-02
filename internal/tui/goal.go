package tui

// /goal, after Claude Code's (research/claude-code-agent-ux/screenshots/
// cc-69..71):
//
//	❯ /goal a file named done.txt exists
//	  ⎿  Goal set: a file named done.txt exists
//	● …the agent works…
//	✔ Goal achieved (5s · 1 turn · 280 tokens)
//
// While a goal is set, "◎ /goal active (5s)" sits flush right above the
// prompt. When a turn ends, the server checks the condition against the
// conversation (POST /v1/sessions/{id}/goal/check); if it is not met yet,
// the reason goes back to the agent and the next turn starts. Esc pauses
// the loop; /goal clear ends it; /goal alone shows it.

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

type goalState struct {
	_              [0]func()
	cond           string
	set            time.Time
	turns          int
	tokens         int64
	checking       bool
	rateLimited    bool
	quotaExhausted bool
	paused         bool // paused: no automatic next turn
	// acked: the session holds this goal (PUT succeeded), so finding it
	// gone there means another terminal cleared it.
	acked bool
	// stored is the session the goal was first stored on (PUT); later
	// changes are progress updates (PATCH).
	stored string
	// session and checkedTask: a goal driven on a viewed session (the
	// agents hub) and the last of its turns already checked.
	session     string
	checkedTask string
	// failures of the provider in a row, and when the next try starts.
	failures int
	retryAt  time.Time
}

type goalCheckedMsg struct {
	goal *goalState
	turn int
	res  *client.GoalCheck
	err  error
	// cleared: another terminal cleared or replaced the goal.
	cleared bool
}

// goalPrompt is the first turn's prompt; goalContinue the next ones'.
func goalPrompt(cond string) string {
	return "Work toward this goal and stop when it is met: " + cond
}

func goalContinue(cond, reason string) string { return core.GoalTurn(cond, reason) }

// goalClears reports a word that ends the goal, as in Claude Code.
func goalClears(args string) bool {
	switch args {
	case "clear", "off", "stop", "reset", "none", "cancel":
		return true
	}
	return false
}

// goalCommand runs /goal [condition|clear].
func (m *model) goalCommand(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	reply := func(text string) string {
		const indent = "     "
		wrapped := ansi.Wrap(text, flowWidth, "")
		return m.styles.dim.Render("  ⎿  ") + strings.ReplaceAll(wrapped, "\n", "\n"+indent) + "\n\n"
	}
	command := strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt("/goal "+args, flowWidth)), "\n")
	switch {
	case args == "":
		// The sheet shows the goal stored on the session too, which
		// another terminal may have set or cleared.
		m.openInfo("Goal")
		if m.viewKey != "" {
			return m.fetchGoal(m.viewedSessionID())
		}
		return m.fetchGoal(m.sessionID)
	case m.viewKey != "":
		return m.viewGoalCommand(args, reply)
	case goalClears(args):
		m.history = append(m.history, command)
		if m.goal == nil && m.mainRemote != nil {
			// Set by another terminal: clearing it here stops that one's
			// loop at its next check.
			m.history = append(m.history, reply(i18n.T("Goal cleared: ")+m.mainRemote.Condition))
			return m.clearRemoteGoal()
		}
		if m.goal == nil {
			m.history = append(m.history, reply(i18n.T("No goal set")))
			return nil
		}
		m.history = append(m.history, reply(i18n.T("Goal cleared: ")+m.goal.cond))
		m.goal = nil
		return nil
	}
	if m.flow.active() {
		m.history = append(m.history, command, reply(i18n.F("A goal-max is running on this session (%s); /goal-max cancel first, then /goal", m.flowWhere())))
		return nil
	}
	m.mainRemote = nil // replaced: its driver stops at its next check
	m.history = append(m.history, command, reply(i18n.T("Goal set: ")+args))
	if m.opts.Attached && m.sessionID != "" && m.opts.Client != nil {
		m.goal = nil
		return m.keepGoal(args)
	}
	m.goal = &goalState{cond: args, set: time.Now()}
	if m.running {
		// The running turn goes on; the check follows it.
		return nil
	}
	m.startTurn()
	return m.submit(goalPrompt(args))
}

// afterTurnGoal starts the check when a turn ends with a goal set.
func (m *model) afterTurnGoal(err error) tea.Cmd {
	g := m.goal
	if g == nil || g.paused {
		return nil
	}
	g.turns++
	g.tokens += m.tokens
	if err != nil {
		g.paused = true
		return nil
	}
	g.failures = 0
	return m.checkGoal()
}

// checkGoal asks the server whether the goal is met.
func (m *model) checkGoal() tea.Cmd {
	g := m.goal
	g.retryAt = time.Time{}
	if m.backgroundAgentsWorking() {
		// Subagents still work on it: judging now would only make the
		// model start more of them. When one finishes the main agent is
		// woken, and that turn's end brings the check back here.
		return nil
	}
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" {
		m.pauseGoal()
		m.history = append(m.history, m.errorLine(i18n.T("Goal check unavailable: the conversation has no active session")))
		return nil
	}
	g.checking = true
	cond, ask, turn, me, acked := g.cond, g.asked(), m.turn, m.clientID, g.acked
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if !stillOurs(ctx, c, sid, me, cond, acked) {
			return goalCheckedMsg{goal: g, turn: turn, cleared: true}
		}
		res, err := c.CheckGoal(ctx, sid, ask)
		return goalCheckedMsg{goal: g, turn: turn, res: res, err: err}
	}
}

// spent is the time and the turns that went into the goal.
//
// spent is read by the model, so it stays English.
//
//go:noinline
func (g *goalState) spent() string {
	return shortDuration(time.Since(g.set).Round(time.Second)) + " · " + plural(g.turns, "turn", "turns")
}

// asked is the goal for the check, with what a limit in it is measured by.
func (g *goalState) asked() string {
	return g.cond + "\n(Spent on it so far: " + g.spent() + ")"
}

// goalEnded says that the check ended the goal, and how.
func (m *model) goalEnded(g *goalState, res *client.GoalCheck) string {
	st, mark, how, why := m.styles.green, "✔", i18n.T(" Goal achieved "), ""
	if res.Limit {
		st, mark, how = m.styles.yellow, "◎", i18n.T(" Goal ended by its own stop rule ")
		why = "\n" + wrapPrompt(res.Reason, flowWidth)
	}
	if res.Impossible && !res.Met {
		st, mark, how = m.styles.red, "✘", i18n.T(" Goal cannot be met ")
		why = "\n" + wrapPrompt(res.Reason, flowWidth)
	}
	return st.Render(mark) + how + m.styles.dim.Render("("+shortDuration(time.Since(g.set).Round(time.Second))+" · "+i18n.N(g.turns, "%d turn", "%d turns")+" · "+i18n.F("%s tokens", humanTokens(g.tokens))+")"+why) + "\n\n"
}

// applyGoalCheck ends the goal or starts the next turn.
func (m *model) applyGoalCheck(msg goalCheckedMsg) tea.Cmd {
	if msg.goal != nil && msg.goal == m.viewDrive {
		return m.applyViewGoalCheck(msg)
	}
	if msg.res != nil {
		m.addSessionCost(msg.res.CostUSD) // spent even if the goal is gone
	}
	g := m.goal
	if g == nil || g.paused || msg.goal != nil && (msg.goal != g || msg.turn != m.turn) {
		return nil // cleared, paused, replaced, or another turn started
	}
	g.checking = false
	if msg.cleared {
		m.history = append(m.history, m.styles.dim.Render(wrapPrompt("◎ "+i18n.T("Goal cleared from another terminal: ")+g.cond, flowWidth))+"\n\n")
		m.forgetGoal(false)
		return nil
	}
	if msg.err != nil {
		if cmd, waits := m.retryGoal(checkFailure(msg.err), true); waits {
			return cmd
		}
		g.paused = true
		m.history = append(m.history, m.errorLine(i18n.T("The goal is paused: it could not be checked. ")+m.errText(msg.err, i18n.T("send a message."))))
		return nil
	}
	g.failures = 0
	g.tokens += msg.res.Tokens
	if msg.res.Met || msg.res.Impossible {
		m.history = append(m.history, m.goalEnded(g, msg.res))
		m.goal = nil
		return nil
	}
	m.history = append(m.history, m.styles.dim.Render("◎ "+i18n.T("Goal not met yet: ")+msg.res.Reason)+"\n\n")
	if m.running || m.question != nil {
		return nil
	}
	m.startTurn()
	return m.submit(goalContinue(g.cond, msg.res.Reason))
}

// goalIndicator is "◎ /goal active (5s)", or nil text with no goal.
func (m *model) goalIndicator() string {
	if f := m.flowIndicator(); f != "" {
		return f
	}
	g, remote := m.shownGoal()
	if g == nil && remote == nil {
		return ""
	}
	state, set := "", time.Time{}
	if g != nil {
		state, set = g.status(), g.set
	} else {
		state, set = remote.Status, remote.SetAt
	}
	if g != nil && m.goalRetries() {
		return "◎ /goal " + i18n.F("waits · tries again at %s", m.opts.clock(g.retryAt))
	}
	if state == core.GoalPaused {
		return "◎ /goal " + i18n.Look(state)
	}
	return fmt.Sprintf("◎ /goal %s (%s)", i18n.Look(state), shortDuration(time.Since(set).Round(time.Second)))
}

func (g goalState) status() string {
	if g.paused {
		return i18n.Mark("paused")
	}
	if g.checking {
		return i18n.Mark("checking")
	}
	return i18n.Mark("active")
}

func (m *model) goalTab(width int) []string {
	st := m.styles
	g, remote := m.shownGoal()
	if g == nil && remote != nil {
		// Stored by another terminal, which runs its loop.
		status := i18n.F("running %s · driven by another terminal", shortDuration(time.Since(remote.SetAt).Round(time.Second)))
		switch kept := remote.Driver == core.GoalKept; {
		case kept && remote.Status == core.GoalPaused:
			status = i18n.T("Send a message to resume")
		case kept && remote.Status == core.GoalChecking:
			status = i18n.T("Checking the goal condition")
		case kept:
			status = i18n.F("running %s · it goes on without this terminal", shortDuration(time.Since(remote.SetAt).Round(time.Second)))
		case remote.Status == core.GoalPaused:
			status = i18n.T("Paused in another terminal")
		case remote.Status == core.GoalChecking:
			status = i18n.T("Checking the goal condition (another terminal)")
		}
		lines := []string{st.dim.Render(status), ""}
		lines = append(lines, strings.Split(wrap(i18n.T("Goal:  ")+remote.Condition, max(1, width-4)), "\n")...)
		return append(lines, "", st.dim.Render(i18n.T("/goal clear to stop this goal early")))
	}
	if g == nil {
		return []string{st.dim.Render(i18n.T("No goal set")), st.dim.Render(i18n.T("/goal <condition> to set one"))}
	}
	status := i18n.F("running %s", shortDuration(time.Since(g.set).Round(time.Second)))
	if g.paused {
		status = i18n.T("Send a message to resume")
		if g.quotaExhausted {
			status = i18n.T("Check provider limits, wait for reset, or use /model before resuming")
		}
	} else if g.checking {
		status = i18n.T("Checking the goal condition")
	} else if m.goalRetries() {
		status = i18n.F("The provider does not answer · tries again at %s · esc to pause", m.opts.clock(g.retryAt))
	}
	lines := []string{st.dim.Render(status), ""}
	lines = append(lines, strings.Split(wrap(i18n.T("Goal:  ")+g.cond, max(1, width-4)), "\n")...)
	return append(lines, "", st.dim.Render(i18n.T("/goal clear to stop this goal early")))
}

func (m *model) pauseGoal() {
	if m.goal != nil {
		m.goal.checking, m.goal.retryAt = false, time.Time{}
		m.goal.paused = true
	}
}

// Task failures reach the client as text. Match provider status labels,
// so a task ID or token count containing 429 cannot trigger a retry hint.
// A quota code takes precedence over HTTP 429: resending cannot fix it.
var (
	quotaLimitError = lazyregexp.New(`(?i)\b(?:usage_limit_reached|insufficient_quota)\b`)
	rateLimitError  = lazyregexp.New(`(?i)\b(?:(?:http|status)\s+429|rate_limit_exceeded)\b`)
)

func (m *model) pauseGoalAfterFailure(message string) {
	worked := m.goal != nil && !m.goal.paused
	m.pauseGoal()
	quota := quotaLimitError.MatchString(message)
	rateLimited := !quota && rateLimitError.MatchString(message)
	prefix := ""
	if m.goal != nil {
		m.goal.quotaExhausted = quota
		m.goal.rateLimited = rateLimited
		prefix = i18n.T("Goal paused · ")
	}
	if m.limitWaiting() != nil {
		return // the lines above the prompt say when it goes on
	}
	var hint string
	switch {
	case quota:
		hint = i18n.T("provider quota exhausted · check provider limits, wait for reset, or use /model")
	case rateLimited:
		hint = i18n.T("the request was rate limited · wait before retrying or use /model")
	case worked:
		hint = i18n.T("send a message to go on, or /goal clear")
	default:
		return
	}
	m.history = append(m.history, m.styles.dim.Render("∷ "+wrapPrompt(prefix+hint, flowWidth))+"\n\n")
}

// backgroundAgentsWorking reports whether one of this conversation's
// background agents is still running.
func (m *model) backgroundAgentsWorking() bool {
	for _, e := range m.subagents {
		if e.Background && e.TaskID != "" && e.live() {
			return true
		}
	}
	return false
}
