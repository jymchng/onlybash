package tui

// /clear [name], also /reset and /new, after Claude Code's documentation: a
// new conversation with an empty context. The one before is kept for /resume,
// labelled with the name when one is given; without one, a name the person
// gave stays for the new conversation too. Costs start at zero and a /goal is
// removed. The new session is made with its first prompt, so clearing twice
// leaves no empty ones.
//
// Background commands, agents and a goal-max belong to the conversation that
// started them: they go on there, and the reply says so.

import (
	"context"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

// parkedAgents is what the agent panel had of a conversation left.
type parkedAgents struct {
	roots  []string
	agents []subagentEntry
}

// clearedMsg adds to /clear's reply what only the server knows.
type clearedMsg struct {
	conv int
	text string
}

// isClear reports whether a queued line starts a new conversation.
func (m *model) isClear(text string) bool {
	name, _, ok := m.slashLine(text)
	return ok && name == "/clear" && !hasCommand(m.skillCmds, name) // the person may have their own
}

func (m *model) clearCommand(args string) tea.Cmd {
	command, name := strings.TrimSpace("/clear "+args), cleanTitle(args)
	if m.viewKey != "" {
		m.goalViewNote(m.styles.red.Render(wrapPrompt(i18n.T("/clear starts a new main conversation. Go back to it first (esc), then type /clear."), flowWidth)) + "\n\n")
		return nil
	}
	if m.running || m.compacting || m.shellRunning {
		m.enqueue(command)
		return nil
	}
	old := m.sessionID
	if old == "" && len(m.rootTasks) == 0 {
		m.history, m.scroll = []string{headerMarker}, 0
		m.resetErrors()
		m.sessionReply(command, i18n.T("Nothing was said yet: this is a new conversation already."), false)
		return nil
	}

	text := i18n.T("New conversation, with an empty context. The earlier one is kept; to go back to it:") + "\n"
	if old == "" {
		text += "/resume"
	} else {
		text += "/resume " + old
	}
	var on []string
	runs := m.runningRuns()
	if n := m.stillRunning() - runs; n > 0 {
		on = append(on, i18n.N(n, "%d background command", "%d background commands"))
	}
	agents := 0
	for _, e := range m.subagents {
		if e.live() && !e.Script {
			agents++
		}
	}
	if agents > 0 {
		on = append(on, i18n.N(agents, "%d agent", "%d agents"))
	}
	if m.flow.active() {
		on = append(on, i18n.F("a goal-max (%s)", m.flowWhere()))
	}
	if len(on) > 0 {
		text += "\n" + i18n.F("Still going there, and reporting there: %s.", strings.Join(on, ", "))
	}
	if runs > 0 { // nobody would see what it costs
		text += "\n" + i18n.N(runs, "Stopped with it: %d workflow.", "Stopped with it: %d workflows.")
	}
	if m.goal != nil {
		text += "\n" + i18n.T("Goal removed: ") + m.goal.cond
		m.goal = nil // syncGoals removes the stored one
	}

	cmds := []tea.Cmd{m.endConversation("clear")}
	if r := m.keptGoal(); r != nil {
		text += "\n" + i18n.T("Goal removed: ") + r.Condition
		cmds = append(cmds, m.clearRemoteGoal())
	}
	m.startSource = "clear"
	if name != "" && old != "" && m.opts.Client != nil {
		text += "\n" + i18n.F("It is now named %q.", name)
		cmds = append(cmds, m.saveTitle(old, name))
	}
	m.leaveConversation()
	if old != "" {
		m.previous, m.modelFrom = old, old
	}
	m.sessionID, m.pendingTitle = "", ""
	if name != "" || m.titleAuto {
		m.opts.SessionTitle, m.titleAuto = "", false
	}
	m.pendingTitle = m.opts.SessionTitle // the new session gets it when it is made
	m.opts.Attached = false              // no background session any more
	m.launched = time.Now()
	m.sessCost, m.sessTokens, m.sessAPI, m.sessTurns, m.sessTools = 0, 0, 0, 0, nil
	m.promptIn, m.promptCacheRead, m.promptCacheWrite = 0, 0, 0
	m.status.cache, m.statusRequests = cacheCount{}, 0
	m.sessionReply(command, text, false)
	return tea.Batch(append(cmds, m.schedulesIn(old), m.statusLineSoon())...)
}

// leaveConversation forgets what is shown and followed of the current
// conversation. Nothing of it stops.
func (m *model) leaveConversation() {
	if m.sessionID != "" && len(m.rootTasks) > 0 {
		if m.parked == nil {
			m.parked = map[string]parkedAgents{}
		}
		m.parked[m.sessionID] = parkedAgents{roots: m.rootTasks, agents: m.subagents}
	}
	m.conv++
	m.convSince, m.opts.InWorktree = time.Now(), nil
	m.history, m.scroll = []string{headerMarker}, 0
	m.resetErrors()
	m.earlierAt, m.earlier = 0, nil
	m.taskID, m.lastTaskID, m.rootTasks, m.subagents, m.agentWake = "", "", nil, nil, false
	m.panelFocus, m.panelSel, m.panelSelKey = false, 0, ""
	m.shells, m.bgFocus, m.fgShell = nil, false, ""
	m.flow, m.mainRemote = nil, nil
	m.answers, m.todos, m.teamList, m.lastPlan = nil, nil, false, ""
	m.side.plan = nil
	m.ctxUsed, m.ctxPercent, m.ctxParts, m.imports = 0, 0, nil, nil
	m.answered, m.switchAsk = nil, nil
	m.toolGroups, m.toolActsByCall, m.toolRun, m.liveTails = nil, nil, toolRun{}, nil
	m.rewound, m.restoredIn = rewindTarget{}, ""
	m.shellAid.leave(m.sessionID)
	m.aside.links.found, m.aside.idle = nil, idleCompact{}
}

// enterConversation follows again what goes on in the session switched to.
func (m *model) enterConversation() tea.Cmd {
	if p, ok := m.parked[m.sessionID]; ok {
		m.rootTasks, m.subagents = p.roots, p.agents
		delete(m.parked, m.sessionID)
	}
	return tea.Batch(m.tellOpened(), m.loadTeamTasks(), m.pollShells(), m.fetchGoal(m.sessionID), m.findFlow(nil, true), m.loadSubagents(), m.ensurePolling())
}

// tellOpened tells the server the flags of this terminal when they take
// something away: until the person sends a prompt with them, a schedule, a
// message or a browser could start a turn there that does not know them. An
// older server has no use for them.
func (m *model) tellOpened() tea.Cmd {
	c, id, o := m.opts.Client, m.sessionID, &m.opts
	if c == nil || id == "" || !m.hasLimits() || o.kept().limits[core.MetaNarrowed] != "" {
		return nil // or they hold for the prompts of this terminal only
	}
	flags := taskMetadata(o)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = c.Opened(ctx, id, flags)
		return nil
	}
}

// hasLimits says whether the flags in force take something away.
func (m *model) hasLimits() bool {
	o := &m.opts
	return o.Restricted || o.Bare || o.SafeMode || o.RequireHooks || o.RefusePrompts || o.StrictMCPConfig || o.DisableSlashCommands ||
		o.Tools != "" || len(o.DisallowedTools) > 0 || o.Settings != "" || o.SettingSources != ""
}

// schedulesIn says which schedules go on in session id.
func (m *model) schedulesIn(id string) tea.Cmd {
	c, conv := m.opts.Client, m.conv
	if c == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		list, err := c.ListSchedules(ctx)
		if err != nil {
			return nil // an older server has none
		}
		n := 0
		for _, s := range list {
			if s.SessionID == id && s.Reminder == "" && s.Status == core.ScheduleActive {
				n++
			}
		}
		if n == 0 {
			return nil
		}
		return clearedMsg{conv: conv, text: i18n.N(n, "%d schedule still starts prompts in the earlier conversation; onlybash schedule list shows it.", "%d schedules still start prompts in the earlier conversation; onlybash schedule list shows them.")}
	}
}

// sessionWithModel makes this project's next session when the one before had
// its own /model choice. "" leaves it to the first prompt, as ever.
func sessionWithModel(ctx context.Context, c *client.Client, agentID, from string) (string, error) {
	s, err := c.GetSession(ctx, from)
	if err != nil || s.Model == "" && s.Provider == "" {
		return "", nil // it may have been deleted
	}
	ws, _ := os.Getwd()
	made, err := c.CreateProjectSession(ctx, agentID, ws)
	if err != nil {
		return "", err
	}
	if err := c.SetSessionModel(ctx, made.ID, s.Model, s.Provider); err != nil {
		_ = c.DeleteSession(context.WithoutCancel(ctx), made.ID)
		return "", errs.Errorf("keep the model of the conversation before: %w", err)
	}
	return made.ID, nil
}
