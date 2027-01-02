package tui

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
)

// A goal works while nobody looks. When the provider fails for a while it
// tries again by itself, as Claude Code's does, and a goal whose terminal is
// gone goes on in the one that opens the conversation (card #505).

// goalWaits are the waits before each try; after them the goal pauses.
var goalWaits = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute}

const goalCutShort = "The provider failed and cut the last turn short."

type goalRetryMsg struct {
	goal *goalState
	turn int
	at   time.Time
	// check: the check failed, not the turn.
	check bool
}

// retryGoal starts the wait after a failure that ends by itself. false: the
// goal has to pause.
func (m *model) retryGoal(failure string, check bool) (tea.Cmd, bool) {
	g := m.goal
	if g == nil || g.paused || !llm.Passes(failure) || g.failures >= len(goalWaits) || m.limitWaiting() != nil {
		return nil, false
	}
	wait := goalWaits[g.failures]
	g.failures++
	g.checking = false
	g.retryAt = time.Now().Add(wait)
	m.history = append(m.history, m.styles.dim.Render(wrapPrompt("◎ "+i18n.N(len(goalWaits)-g.failures,
		"Goal still active · the provider does not answer · tries again in %[2]s (%[1]d try left) · esc to pause",
		"Goal still active · the provider does not answer · tries again in %[2]s (%[1]d tries left) · esc to pause", shortDuration(wait)), flowWidth))+"\n\n")
	msg := goalRetryMsg{goal: g, turn: m.turn, at: g.retryAt, check: check}
	return msg.tick(), true
}

// tick looks often: a timer stands still while the computer sleeps.
func (msg goalRetryMsg) tick() tea.Cmd {
	return tea.Tick(max(time.Millisecond, min(limitLook, time.Until(msg.at.Round(0)))), func(time.Time) tea.Msg { return msg })
}

// goalRetries reports whether the goal waits for its next try.
func (m *model) goalRetries() bool {
	return m.goal != nil && !m.goal.paused && !m.running && !m.goal.retryAt.IsZero()
}

func (m *model) applyGoalRetry(msg goalRetryMsg) tea.Cmd {
	g := m.goal
	if g != msg.goal || !m.goalRetries() || msg.turn != m.turn || !msg.at.Equal(g.retryAt) {
		return nil // paused, cleared, or a message went first
	}
	if time.Now().Round(0).Before(msg.at.Round(0)) || m.moving || m.compacting || m.shellRunning || m.question != nil {
		return tea.Tick(time.Second, func(time.Time) tea.Msg { return msg })
	}
	g.retryAt = time.Time{}
	if msg.check {
		return m.checkGoal()
	}
	m.startTurn()
	return m.submit(goalContinue(g.cond, goalCutShort))
}

// leaveGoalRetry is Esc during the wait: the goal pauses.
func (m *model) leaveGoalRetry() bool {
	if !m.goalRetries() || m.hasDraft() || m.viewKey != "" {
		return false
	}
	m.pauseGoal()
	m.history = append(m.history, m.styles.dim.Render("∷ "+i18n.T("Goal paused · send a message to go on"))+"\n\n")
	return true
}

// checkFailure is why a goal check got no answer.
func checkFailure(err error) string {
	var refused *client.APIError
	if errors.As(err, &refused) && refused.Code == core.CodeProviderAway {
		return "server_error"
	}
	return ""
}

// takeGoalAfter is how long the server has to say that another terminal has
// the conversation open.
const takeGoalAfter = 3 * time.Second

type takeGoalMsg struct{ session, cond string }

// offerGoal looks a little later whether anybody still drives the stored goal.
func (m *model) offerGoal() tea.Cmd {
	if m.mainRemote == nil || m.goal != nil || m.mainRemote.Driver == core.GoalKept {
		return nil
	}
	msg := takeGoalMsg{m.sessionID, m.mainRemote.Condition}
	return tea.Tick(takeGoalAfter, func(time.Time) tea.Msg { return msg })
}

// takeGoal takes over a goal whose terminal is gone, closed or killed. It
// waits for the person's next message; turns and time count anew.
func (m *model) takeGoal(msg takeGoalMsg) tea.Cmd {
	r := m.mainRemote
	if r == nil || r.Driver == core.GoalKept || r.Condition != msg.cond || m.sessionID != msg.session || m.goal != nil || m.others > 0 || m.flow.active() || m.notes == nil {
		return nil // when the others leave, the goal is read again
	}
	if m.running || m.viewKey != "" {
		return m.offerGoal()
	}
	m.mainRemote = nil
	m.goal = &goalState{cond: r.Condition, set: time.Now(), paused: true}
	m.history = append(m.history, m.styles.dim.Render(wrapPrompt("◎ "+i18n.F("This conversation has a goal: %s · send a message to go on with it, /goal clear to drop it", r.Condition), flowWidth))+"\n\n")
	return nil
}
