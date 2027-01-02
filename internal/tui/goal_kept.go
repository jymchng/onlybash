package tui

// A goal goes on without a terminal, as in Claude Code (card #544): that of a
// session in the background is driven by the server (core.GoalKept). A
// terminal hands its own over when it leaves such a session, and never drives
// one that the server has: it only shows what the checks say.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// asStored is g as the session has it.
func (g *goalState) asStored(driver string) core.SessionGoal {
	return core.SessionGoal{Condition: g.cond, Status: g.status(), Driver: driver, Turns: g.turns, Tokens: g.tokens, SetAt: g.set}
}

// giveGoal hands g to the server. false: it did not take it, and the goal is
// still this terminal's.
func giveGoal(ctx context.Context, c *client.Client, sessionID, me string, g *goalState) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	in := g.asStored(me)
	if in.Status == core.GoalChecking {
		in.Status = core.GoalActive // nobody waits for that answer any more
	}
	return c.HandGoalOver(ctx, sessionID, in, !g.acked) == nil
}

// goalKeptMsg says that the server drives the goal that was just set, or why
// it does not.
type goalKeptMsg struct {
	session string
	goal    core.SessionGoal
	err     error
}

// keepGoal is /goal CONDITION in a session of the background.
func (m *model) keepGoal(cond string) tea.Cmd {
	c, sid, g := m.opts.Client, m.sessionID, &goalState{cond: cond, set: time.Now()}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		in := g.asStored("")
		err := c.HandGoalOver(ctx, sid, in, true)
		in.Driver = core.GoalKept
		return goalKeptMsg{session: sid, goal: in, err: err}
	}
}

// applyGoalKept starts the first turn, unless one runs: its end brings the
// first check.
func (m *model) applyGoalKept(msg goalKeptMsg) tea.Cmd {
	if msg.session != m.sessionID {
		return nil
	}
	if msg.err != nil { // an older server: this terminal drives it
		m.goal = &goalState{cond: msg.goal.Condition, set: msg.goal.SetAt}
	} else {
		m.mainRemote = &msg.goal
	}
	if m.running {
		return nil
	}
	m.startTurn()
	return m.submit(goalPrompt(msg.goal.Condition))
}

// keptGoal is the goal of this conversation that the server drives.
func (m *model) keptGoal() *core.SessionGoal {
	if r := m.mainRemote; r != nil && r.Driver == core.GoalKept {
		return r
	}
	return nil
}

// clearRemoteGoal ends a goal that this terminal does not drive.
func (m *model) clearRemoteGoal() tea.Cmd {
	m.mainRemote = nil
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.ClearSessionGoal(ctx, sid); err != nil {
			return commandResultMsg{label: "goal", err: err}
		}
		return nil
	}
}

// goalCheckedEvent shows what a check said that the server made within a turn.
func (m *model) goalCheckedEvent(ev *core.Event) {
	if ev.Data["kept"] != true {
		return // of a run of print mode
	}
	goal, reason, _ := goalVerdict(ev)
	turns, _ := ev.Data["turns"].(float64)
	ms, _ := ev.Data["elapsed_ms"].(float64)
	is := func(k string) bool { return ev.Data[k] == true }
	g := &goalState{cond: goal, set: time.Now().Add(-time.Duration(ms) * time.Millisecond), turns: int(turns)}
	r := m.mainRemote
	if r != nil && r.Condition == goal {
		g.tokens = r.Tokens
		r.Turns = g.turns
	} else {
		r = nil
	}
	// The last check comes below the answer, which the end of the turn writes.
	switch {
	case is("met") || is("impossible"):
		m.aside.goalLast = m.goalEnded(g, &client.GoalCheck{Met: is("met"), Limit: is("limit"), Impossible: is("impossible"), Reason: reason})
		if r != nil {
			m.mainRemote = nil
		}
		return
	case is("idle"):
		m.aside.goalLast = m.styles.dim.Render(wrapPrompt("◎ "+i18n.T("Goal paused: the last answers used no tool · send a message to go on · ")+reason, flowWidth)) + "\n\n"
		if r != nil {
			r.Status = core.GoalPaused
		}
		return
	}
	m.flushAnswer()
	m.history = append(m.history, m.styles.dim.Render(wrapPrompt("◎ "+i18n.T("Goal not met yet: ")+reason, flowWidth))+"\n\n")
}

// showGoalLast writes what the last check of the turn that ended said.
func (m *model) showGoalLast() {
	if m.aside.goalLast != "" {
		m.history = append(m.history, m.aside.goalLast)
		m.aside.goalLast = ""
	}
}
