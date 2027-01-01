package tui

// A /goal belongs to its session, not to the terminal that set it: the goal
// is stored on the session (PUT /v1/sessions/{id}/goal), so every terminal
// showing the session (onlybash attach, the agents hub, --resume) sees it in
// /goal and the "◎ /goal" indicator and can clear it. The terminal that set
// it (Driver) runs the check-and-continue loop; it re-reads the session
// before each check and stops when another terminal cleared or replaced it.
//
// A terminal viewing a session opened from the agents hub drives a goal set
// there itself: when the session's latest turn ends it checks the goal and
// sends the next "Goal check: …" turn to that session.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// newClientID names this terminal as a goal's driver.
func newClientID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "tui_" + hex.EncodeToString(b[:])
}

// goalSyncedMsg reports a stored goal; acked lets the driver trust a later
// read that finds it gone.
type goalSyncedMsg struct {
	goal *goalState
	err  error
	// cleared: the update found the goal cleared or replaced elsewhere.
	cleared bool
}

// goalRemoteMsg carries a session's stored goal (nil: none).
type goalRemoteMsg struct {
	session string
	goal    *core.SessionGoal
}

// goalFingerprint is what a stored copy of g on sid must match.
func goalFingerprint(g *goalState, sid string) string {
	return fmt.Sprintf("%s|%s|%s|%d|%d|%d", sid, g.cond, g.status(), g.turns, g.tokens, g.set.UnixNano())
}

// syncGoals stores the goals this terminal drives whenever they change, and
// removes a stored goal it set once it ends here. It never removes a goal it
// did not store, so attaching to a session leaves another terminal's goal.
func (m *model) syncGoals() tea.Cmd {
	vsid := ""
	if m.viewDrive != nil {
		vsid = m.viewDrive.session
	}
	return tea.Batch(
		m.syncGoal(m.goal, m.sessionID, &m.goalSynced, &m.goalSyncedSID),
		m.syncGoal(m.viewDrive, vsid, &m.viewGoalSynced, &m.viewGoalSyncedSID))
}

func (m *model) syncGoal(g *goalState, sid string, synced, syncedSID *string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	if g == nil {
		if *synced == "" {
			return nil
		}
		prev := *syncedSID
		*synced, *syncedSID = "", ""
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_ = c.ClearSessionGoal(ctx, prev)
			return nil
		}
	}
	if sid == "" {
		return nil // a new conversation: stored once its session exists
	}
	fp := goalFingerprint(g, sid)
	if fp == *synced {
		return nil
	}
	sg := g.asStored(m.clientID)
	if g.stored != sid {
		// First store (PUT): creates or replaces the session's goal.
		g.stored = sid
		*synced, *syncedSID = fp, sid
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			return goalSyncedMsg{goal: g, err: c.SetSessionGoal(ctx, sid, sg)}
		}
	}
	if !g.acked {
		return nil // progress waits for the store, so it cannot overtake it
	}
	// Progress (PATCH) never recreates a goal another terminal cleared.
	*synced, *syncedSID = fp, sid
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		err := c.UpdateSessionGoal(ctx, sid, sg)
		return goalSyncedMsg{goal: g, err: err, cleared: client.IsConflict(err)}
	}
}

// applyGoalSynced records a store and stops a goal found cleared elsewhere.
func (m *model) applyGoalSynced(msg goalSyncedMsg) {
	g := msg.goal
	if g == nil {
		return
	}
	if msg.err == nil {
		g.acked = true
		return
	}
	if !msg.cleared {
		return
	}
	note := m.styles.dim.Render(wrapPrompt("◎ "+i18n.T("Goal cleared from another terminal: ")+g.cond, flowWidth)) + "\n\n"
	switch g {
	case m.goal:
		m.history = append(m.history, note)
		m.forgetGoal(false)
	case m.viewDrive:
		m.goalViewNote(note)
		m.forgetGoal(true)
	}
}

// forgetGoal drops a goal another terminal cleared or replaced, without
// removing what is stored now.
func (m *model) forgetGoal(view bool) {
	if view {
		m.viewDrive, m.viewGoalSynced, m.viewGoalSyncedSID = nil, "", ""
		return
	}
	m.goal, m.goalSynced, m.goalSyncedSID = nil, "", ""
}

// fetchGoal reads the stored goal of session sid.
//
//go:noinline
func (m *model) fetchGoal(sid string) tea.Cmd {
	c := m.opts.Client
	if c == nil || sid == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		s, err := c.GetSession(ctx, sid)
		if err != nil {
			return nil
		}
		return goalRemoteMsg{session: sid, goal: s.Goal}
	}
}

// applyRemoteGoal records a stored goal this terminal does not drive.
func (m *model) applyRemoteGoal(msg goalRemoteMsg) {
	if msg.goal != nil && msg.goal.Driver == m.clientID {
		msg.goal = nil // our own, shown from local state
	}
	if msg.session == m.sessionID {
		m.mainRemote = msg.goal
	}
	if msg.session != "" && msg.session == m.viewedSessionID() {
		m.viewRemote = msg.goal
	}
}

// viewedSessionID is the session of the agent on screen, if any.
//
//go:noinline
func (m *model) viewedSessionID() string {
	if e := m.viewedEntry(); e != nil {
		return e.SessionID
	}
	return ""
}

// shownGoal is the goal of the conversation on screen: one this terminal
// drives (local), or one stored by another terminal (remote).
func (m *model) shownGoal() (*goalState, *core.SessionGoal) {
	if m.viewKey != "" {
		if g := m.viewDrive; g != nil && g.session != "" && g.session == m.viewedSessionID() {
			return g, nil
		}
		return nil, m.viewRemote
	}
	if m.goal != nil {
		return m.goal, nil
	}
	return nil, m.mainRemote
}

// stillOurs reads the session before a check: false when another terminal
// cleared or replaced the goal. Before the goal was ever stored (an older
// daemon), it cannot tell and says true.
func stillOurs(ctx context.Context, c *client.Client, sid, me, cond string, acked bool) bool {
	if !acked {
		return true
	}
	s, err := c.GetSession(ctx, sid)
	if err != nil {
		return true
	}
	return s.Goal != nil && s.Goal.Driver == me && s.Goal.Condition == cond
}

// goalViewNote adds a line under the viewed session's transcript.
//
//go:noinline
func (m *model) goalViewNote(line string) {
	m.viewNotes = append(m.viewNotes, line)
}

// viewNoteText is those lines as drawn, errors written out.
func (m *model) viewNoteText() string {
	s, _ := m.expandErrors(strings.Join(m.viewNotes, ""))
	return s
}

// viewGoalCommand runs /goal clear or /goal <condition> while a session is
// viewed: the goal is that session's, not main's.
func (m *model) viewGoalCommand(args string, reply func(string) string) tea.Cmd {
	e := m.viewedEntry()
	sid := m.viewedSessionID()
	command := strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt("/goal "+args, flowWidth)), "\n")
	if goalClears(args) {
		m.goalViewNote(command)
		local, remote := m.shownGoal()
		switch {
		case local != nil:
			m.goalViewNote(reply(i18n.T("Goal cleared: ") + local.cond))
			m.viewDrive = nil // syncGoals removes the stored copy
		case remote != nil:
			m.goalViewNote(reply(i18n.T("Goal cleared: ") + remote.Condition))
			m.viewRemote = nil
			c := m.opts.Client
			if c == nil {
				return nil
			}
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				if err := c.ClearSessionGoal(ctx, sid); err != nil {
					return agentActionMsg{key: m.viewKey, what: "clear goal", err: err}
				}
				return nil
			}
		default:
			m.goalViewNote(reply(i18n.T("No goal set")))
		}
		return nil
	}
	if e == nil || sid == "" || m.findEntry(e.TaskID) >= 0 {
		m.goalViewNote(reply(i18n.T("A goal runs on a conversation: set it in main, or open this session from the agents hub (←).")))
		return nil
	}
	if m.viewDrive != nil && m.viewDrive.session != sid {
		m.viewDrive = nil
	}
	m.viewRemote = nil
	// A new goal starts its own transcript notes: the previous goal's
	// "✔ Goal achieved" / "not met" lines do not carry over.
	m.viewNotes = nil
	m.goalViewNote(command)
	m.goalViewNote(reply(i18n.T("Goal set: ") + args))
	g := &goalState{cond: args, set: time.Now(), session: sid}
	m.viewDrive = g
	if e.live() {
		// The running turn goes on; the check follows when it ends.
		return nil
	}
	return m.sendToAgent(*e, goalPrompt(args))
}

// advanceViewGoal starts the check when the viewed session's latest turn,
// one that ended after the goal was set, has not been checked yet.
func (m *model) advanceViewGoal(tasks []replayTask) tea.Cmd {
	g := m.viewDrive
	if g == nil || g.paused || g.checking || len(tasks) == 0 || g.session != m.viewedSessionID() {
		return nil
	}
	last := tasks[len(tasks)-1]
	if !last.State.Terminal() || last.ID == g.checkedTask || last.Finished.Before(g.set) {
		return nil
	}
	g.checkedTask = last.ID
	g.turns++
	g.tokens += turnTokens(last.Events)
	if last.State != core.TaskCompleted {
		g.paused = true
		m.goalViewNote(m.styles.dim.Render("∷ "+i18n.F("Goal paused · the turn %s · send a message to resume", stateWord(string(last.State)))) + "\n\n")
		return nil
	}
	c := m.opts.Client
	if c == nil {
		return nil
	}
	g.checking = true
	sid, cond, ask, me, acked := g.session, g.cond, g.asked(), m.clientID, g.acked
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if !stillOurs(ctx, c, sid, me, cond, acked) {
			return goalCheckedMsg{goal: g, cleared: true}
		}
		res, err := c.CheckGoal(ctx, sid, ask)
		return goalCheckedMsg{goal: g, res: res, err: err}
	}
}

// applyViewGoalCheck ends the viewed session's goal or sends its next turn.
func (m *model) applyViewGoalCheck(msg goalCheckedMsg) tea.Cmd {
	g := m.viewDrive
	g.checking = false
	switch {
	case msg.cleared:
		m.goalViewNote(m.styles.dim.Render(wrapPrompt("◎ "+i18n.T("Goal cleared from another terminal: ")+g.cond, flowWidth)) + "\n\n")
		m.forgetGoal(true)
		return nil
	case msg.err != nil:
		g.paused = true
		m.goalViewNote(m.errorLine(i18n.T("The goal is paused: it could not be checked. ") + m.errText(msg.err, i18n.T("send a message."))))
		return nil
	}
	g.tokens += msg.res.Tokens
	if msg.res.Met || msg.res.Impossible {
		m.goalViewNote(m.goalEnded(g, msg.res))
		m.viewDrive = nil
		return nil
	}
	m.goalViewNote(m.styles.dim.Render("◎ "+i18n.T("Goal not met yet: ")+msg.res.Reason) + "\n\n")
	e := m.viewedEntry()
	if e == nil || e.SessionID != g.session {
		g.paused = true
		return nil
	}
	return m.sendToAgent(*e, goalContinue(g.cond, msg.res.Reason))
}

// pauseGoalsOnExit hands the goal of a session in the background to the
// server and marks the others paused, so other terminals do not show them as
// running once nothing drives them.
func pauseGoalsOnExit(ctx context.Context, fm *model) {
	c := fm.opts.Client
	if c == nil {
		return
	}
	id, stays := fm.sessionID, fm.opts.Attached || fm.moved != nil && fm.moved.Open
	if b := fm.backgrounded; b != nil {
		id, stays = b.SessionID, !b.Stopped
	}
	if g := fm.goal; g != nil && id != "" && stays && giveGoal(ctx, c, id, fm.clientID, g) {
		fm.forgetGoal(false)
	}
	for _, d := range []struct {
		g   *goalState
		sid string
	}{{fm.goal, fm.goalSyncedSID}, {fm.viewDrive, fm.viewGoalSyncedSID}} {
		if d.g == nil || d.sid == "" || !d.g.acked {
			continue
		}
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_ = c.UpdateSessionGoal(pctx, d.sid, core.SessionGoal{Condition: d.g.cond, Status: core.GoalPaused,
			Driver: fm.clientID, Turns: d.g.turns, Tokens: d.g.tokens, SetAt: d.g.set})
		cancel()
	}
}

// leaveViewGoal runs when the viewed session changes: its notes go, and a
// goal driven there pauses (nothing here checks it any more) until a
// message is sent in that session again.
func (m *model) leaveViewGoal() {
	m.viewNotes, m.viewRemote = nil, nil
	if g := m.viewDrive; g != nil {
		g.checking, g.paused = false, true
	}
}

// turnTokens is the token count a turn's events last reported, as the main
// conversation reads it (readUsage).
func turnTokens(events []*core.Event) int64 {
	var n int64
	for _, ev := range events {
		if ev == nil {
			continue
		}
		for _, k := range []string{"used_tokens", "tokens"} {
			if v, ok := ev.Data[k].(float64); ok {
				n = int64(v)
			}
		}
	}
	return n
}
