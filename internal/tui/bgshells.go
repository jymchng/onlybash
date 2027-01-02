package tui

// Background shells, after Claude Code (research/claude-code-agent-ux/
// screenshots/cc-53..64):
//
//   - A foreground Bash row shows "(ctrl+b to run in background)"; ctrl+b
//     moves it to the background ("command moved to the background").
//   - A backgrounded call reads "⎿  Running in the background (↓ to manage)".
//   - The footer counts them: "⏵⏵ auto mode on · 1 shell · ↓ to manage";
//     ↓ focuses the count ("enter to view tasks"), Enter opens the
//     Background dialog: a list ("Background" / "2 shells" / "● command
//     running"), or, for one shell, its page (Status, Runtime, Command,
//     Output in a box). x stops a shell.
//   - The turn summary ends "· 1 shell still running".
//   - When one ends: "● Background command "…" completed (exit code 0)"
//     (green) or "● Task "…" was stopped by the user" (yellow), and, if
//     nothing is running, a turn starts so the agent can react.

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// shellsMsg carries a poll of the session's shells.
type shellsMsg struct {
	session string
	shells  []client.Shell
	err     error
	// killErr: the command the person stopped is still running.
	killErr error
}

// shellsTickMsg schedules the next poll.
type shellsTickMsg struct{}

// shellDetailMsg carries one shell with its output.
type shellDetailMsg struct {
	// appended: the shell's Output is only what came after the page's
	// offset (PRD-048).
	appended bool
	id       string
	shell    *client.Shell
	err      error
}

// bgSheet is the open Background dialog.
type bgSheet struct {
	cursor  int
	earlier bool   // what ended is listed too
	detail  string // shell id whose page is open
	single  bool   // opened straight on the only shell's page
	output  *client.Shell
	err     string // why the page or the list is not up to date
	copies  []bgOther
	other   *bgOther // whose page or question is open
	ask     bool     // the question
	yes     bool     // its marked answer
}

// shellPollEvery is how often running shells are polled.
const shellPollEvery = time.Second

// backgroundShells is the running background shells of the last poll.
//
//go:noinline
func (m *model) backgroundShells() []client.Shell {
	var out []client.Shell
	for _, s := range m.shells {
		if s.Background && s.State == "running" {
			out = append(out, s)
		}
	}
	return out
}

// shellsLabel is the footer's count: "1 shell", "2 shells", "1 workflow",
// "1 MCP call", "1 monitor", or, with different ones, "3 background tasks".
// shells counts all of them.
func shellsLabel(shells, agents, workflows, calls, monitors int) string {
	if monitors > 0 && monitors == shells && agents == 0 {
		return i18n.N(shells, "%d monitor", "%d monitors")
	}
	if calls > 0 && calls == shells && agents == 0 {
		return i18n.N(shells, "%d MCP call", "%d MCP calls")
	}
	if workflows > 0 && workflows == shells && agents == 0 {
		return i18n.N(shells, "%d workflow", "%d workflows")
	}
	if agents+workflows+calls+monitors > 0 {
		return i18n.N(shells+agents, "%d background task", "%d background tasks")
	}
	return i18n.N(shells, "%d shell", "%d shells")
}

// serverWakesMsg says whether the server starts the turn itself when an idle
// session's background work ends (capability session_wake, PRD-065).
type serverWakesMsg struct{ on bool }

// checkServerWakes asks once per connection. Until the answer is there the
// TUI wakes as with an older server, which a newer one folds into its own.
//
//go:noinline
func (m *model) checkServerWakes() tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		info, err := c.RuntimeInfo(ctx)
		if err != nil {
			return nil
		}
		for _, k := range info.Capabilities {
			if k == "session_wake" {
				return serverWakesMsg{on: true}
			}
		}
		return serverWakesMsg{}
	}
}

// pollShells fetches the session's shells.
//
//go:noinline
func (m *model) pollShells() tea.Cmd {
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		list, err := c.ListShells(ctx, sid)
		return shellsMsg{session: sid, shells: list, err: err}
	}
}

// scheduleShellPoll arms the next poll unless one is pending.
func (m *model) scheduleShellPoll() tea.Cmd {
	if m.shellPollArmed {
		return nil
	}
	m.shellPollArmed = true
	return tea.Tick(shellPollEvery, func(time.Time) tea.Msg { return shellsTickMsg{} })
}

// applyShells folds a poll in: announces ended shells, starts the turn
// that tells the agent, and keeps polling while any run.
func (m *model) applyShells(msg shellsMsg) tea.Cmd {
	if msg.session != "" && msg.session != m.sessionID {
		return nil // /clear or /resume left that conversation
	}
	if msg.killErr != nil {
		m.history = append(m.history, m.errorLine(i18n.T("Could not stop the command. ")+m.errText(msg.killErr, "")))
	}
	if msg.err != nil {
		if m.bg != nil {
			m.bg.err = m.errText(msg.err, "")
		}
		// Ask again: one missed answer must not end the watch over
		// commands that still run.
		if m.runs != nil {
			m.runs.err = m.errText(msg.err, "")
		}
		if len(m.backgroundShells()) > 0 || m.bg != nil || m.runs != nil {
			return m.scheduleShellPoll()
		}
		return nil
	}
	if m.bg != nil && m.bg.detail == "" {
		m.bg.err = ""
	}
	if m.runs != nil && m.runs.run == "" {
		m.runs.err = ""
	}
	m.noteLostShells(msg.shells)
	m.shells = msg.shells
	if m.shellSeen == nil {
		m.shellSeen = map[string]bool{}
	}
	wake := false
	// The server starts a turn only after one of the person's: a "!" command can
	// be all there is so far.
	first := m.shellAid.made != "" && m.shellAid.made == m.sessionID && len(m.rootTasks) == 0
	for _, s := range msg.shells {
		if !s.Background || s.State == "running" || m.shellSeen[s.ID] {
			continue
		}
		m.shellSeen[s.ID] = true
		if s.Workflow != nil { // the server tells the agent
			m.addNotice(noticeRow(&m.opts, runNotice(&s)) + "\n")
			continue
		}
		notice := core.ShellNotice
		if s.MCP {
			notice = core.CallNotice
		} else if s.Monitor != "" {
			notice = core.MonitorNotice
		}
		row := noticeRow(&m.opts, notice(s.Title(), s.State == "killed", s.ExitCode))
		if s.WakeHeld && !first {
			row = strings.TrimSuffix(row, "\n") + m.styles.dim.Render(i18n.T(" · the agent will hear of it with your next message")) + "\n"
		}
		m.history = append(m.history, row)
		if !s.Notified && s.Monitor == "" {
			wake = true
		}
	}
	var cmds []tea.Cmd
	if m.bg != nil && m.bg.detail != "" {
		cmds = append(cmds, m.loadShellDetail(m.bg.detail))
	}
	if m.runs != nil && m.runs.run != "" {
		cmds = append(cmds, m.loadRun(m.runs.run), m.loadCalls())
	}
	if wake && (!m.serverWakes || first) && !m.running && m.question == nil {
		// Nothing is running: start a turn so the agent hears of it, as
		// Claude Code does. The server adds the notice to the prompt.
		m.startTurn()
		m.autoTurn = true
		cmds = append(cmds, m.submit(wakeShellInput))
	}
	if len(m.backgroundShells()) > 0 || m.bg != nil || m.runs != nil {
		cmds = append(cmds, m.scheduleShellPoll())
	}
	return tea.Batch(cmds...)
}

// backgroundNow moves the turn's foreground shell to the background.
func (m *model) backgroundNow() tea.Cmd {
	c, taskID := m.opts.Client, m.taskID
	m.fgShell = ""
	m.toast, m.toastUntil = i18n.T("command moved to the background"), time.Now().Add(3*time.Second)
	if c == nil || taskID == "" {
		return nil
	}
	return tea.Batch(func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = c.BackgroundTask(ctx, taskID)
		return nil
	}, m.pollShells(), m.scheduleShellPoll())
}

// commandRuns reports a command that the turn waits on, which ctrl+b can move
// to the background: not one that still waits for the person's yes.
func (m *model) commandRuns() bool {
	return m.running && m.fgShell != "" && (m.question == nil || m.question.agent != "")
}

// ctrlBHint is the hint under a running foreground Bash row; inside tmux,
// whose prefix is ctrl+b, the key must be pressed twice.
func ctrlBHint() string {
	if os.Getenv("TMUX") != "" {
		return i18n.T("(ctrl+b twice to run in background)")
	}
	return i18n.T("(ctrl+b to run in background)")
}

// openBackground opens the dialog: the page of the only shell, else the list.
func (m *model) openBackground() tea.Cmd {
	m.bgFocus = false
	m.bg = &bgSheet{}
	running := m.backgroundShells()
	if _, all, ended := m.bgRows(); len(running) == 1 && all == 1 && ended == 0 {
		if running[0].Workflow != nil {
			m.bg = nil
			return m.openRuns(running[0].ID)
		}
		m.bg.detail, m.bg.single = running[0].ID, true
		return tea.Batch(m.loadShellDetail(running[0].ID), m.scheduleShellPoll(), m.loadOthers())
	}
	return tea.Batch(m.scheduleShellPoll(), m.loadOthers())
}

// loadShellDetail fetches the open shell page. Once the page holds output
// read from an offset, later polls ask only for what came after it
// (PRD-048), instead of the whole log every second.
//
//go:noinline
func (m *model) loadShellDetail(id string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	var from *int64
	if m.bg != nil && m.bg.output != nil && m.bg.output.ID == id && m.bg.output.NextOffset != nil {
		off := *m.bg.output.NextOffset
		from = &off
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if from == nil {
			s, err := c.GetShellFrom(ctx, id, 0)
			return shellDetailMsg{id: id, shell: s, err: err}
		}
		s, err := c.GetShellFrom(ctx, id, *from)
		return shellDetailMsg{id: id, shell: s, err: err, appended: true}
	}
}

// shellPageLimit bounds the output a shell page keeps in memory.
const shellPageLimit = 1 << 20

// mergeShellOutput folds a read from an offset into the page's copy: new
// bytes are appended (or, after a gap, replace it with a marker), keeping at
// most shellPageLimit bytes.
func mergeShellOutput(prev, next *client.Shell) *client.Shell {
	if prev == nil || next.NextOffset == nil {
		return next
	}
	merged := *next
	switch {
	case next.Gap:
		merged.Output = "… earlier output dropped …\n" + next.Output
	default:
		merged.Output = prev.Output + next.Output
	}
	if over := len(merged.Output) - shellPageLimit; over > 0 {
		merged.Output = merged.Output[over:]
	}
	return &merged
}

func (m *model) killShell(id string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	session := m.sessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		killErr := c.KillShell(ctx, id)
		if client.IsNotFound(killErr) || client.IsConflict(killErr) {
			killErr = nil // it ended by itself
		}
		list, err := c.ListShells(ctx, session)
		return shellsMsg{shells: list, err: err, killErr: killErr}
	}
}

// bgRow is a row of the list; one with none of them is "Earlier in this session".
type bgRow struct {
	shell *client.Shell
	agent *subagentEntry
	other *bgOther
}

// bgRows is the list: what runs, the "Earlier" row and, when that is open,
// what ended, the last first. running is where the "Earlier" row is.
func (m *model) bgRows() (rows []bgRow, running, ended int) {
	var earlier []bgRow
	for i := range m.shells {
		s := &m.shells[i]
		switch {
		case !s.Background:
		case s.State == "running":
			rows = append(rows, bgRow{shell: s})
		default:
			earlier = append(earlier, bgRow{shell: s})
		}
	}
	for i := range m.subagents {
		a := &m.subagents[i]
		switch {
		case a.Script: // on its workflow's page
		case a.live():
			rows = append(rows, bgRow{agent: a})
		default:
			earlier = append(earlier, bgRow{agent: a})
		}
	}
	for _, o := range m.otherRows() {
		if o.ended {
			earlier = append(earlier, bgRow{other: &o})
		} else {
			rows = append(rows, bgRow{other: &o})
		}
	}
	running, ended = len(rows), len(earlier)
	rows = append(rows, bgRow{})
	if m.bg != nil && m.bg.earlier {
		slices.Reverse(earlier)
		rows = append(rows, earlier...)
	}
	return rows, running, ended
}

// openRow shows a row's output, run or conversation.
func (m *model) openRow(r bgRow) tea.Cmd {
	switch {
	case r.agent != nil:
		m.bg = nil
		return m.viewAgent(*r.agent)
	case r.other != nil:
		return m.openOther(r.other)
	case r.shell == nil:
		m.bg.earlier = !m.bg.earlier
		return nil
	case r.shell.Workflow != nil:
		m.bg = nil
		return m.openRuns(r.shell.ID)
	}
	m.bg.detail, m.bg.err = r.shell.ID, ""
	return m.loadShellDetail(m.bg.detail)
}

// bgRowText is a row's words and what stands behind them.
func bgRowText(r bgRow, now time.Time) (name, about string) {
	if a := r.agent; a != nil {
		about = stateWord(string(a.State))
		if a.live() && !a.Started.IsZero() {
			about += " · " + shortDuration(now.Sub(a.Started))
		}
		if a.Model != "" {
			about += " · " + a.Model
		}
		if usd := a.cost(); usd > 0 {
			about += " · " + Dollars(usd)
		}
		return firstNonEmptyStr(a.Name, a.AgentID) + ": " + oneLine(a.Brief), i18n.T("agent · ") + about
	}
	if o := r.other; o != nil {
		return oneLine(o.name), stateWord(o.kind) + " · " + o.about
	}
	s := r.shell
	about = stateWord(s.State)
	if s.State == "running" && !s.StartedAt.IsZero() {
		about += " · " + shortDuration(s.Ran(now))
	} else if s.ExitCode != nil && *s.ExitCode != 0 && !s.MCP {
		about += i18n.F(" (exit code %d)", *s.ExitCode)
	}
	about += outsideNote(s.Unsandboxed, " · ")
	switch {
	case s.Workflow != nil:
		return shownText(runLine(s, now)), i18n.T("workflow · ") + stateWord(s.State)
	case s.MCP:
		return oneLine(s.Title()), i18n.T("MCP call · ") + about
	case s.Monitor != "":
		return oneLine(s.Title()), i18n.F("monitor of %s · %s", s.Monitor, about)
	}
	return oneLine(firstNonEmptyStr(s.Description, s.Command)), "shell · " + about
}

func (m *model) handleBackgroundKey(msg tea.KeyMsg) tea.Cmd {
	b := m.bg
	key := msg.String()
	if b.other != nil {
		return m.otherKey(key)
	}
	if b.detail != "" {
		switch key {
		case "left":
			if b.single {
				b.single = false
			}
			b.detail, b.output, b.err = "", nil, ""
		case "x":
			id := b.detail
			for i := range m.shells {
				if m.shells[i].ID == id && m.shells[i].State != "running" {
					return nil
				}
			}
			b.detail, b.output, b.err = "", nil, ""
			if _, running, _ := m.bgRows(); running <= 1 {
				m.bg = nil
			}
			return m.killShell(id)
		case "esc", "enter", " ", "ctrl+c":
			m.bg = nil
		}
		return nil
	}
	rows, _, _ := m.bgRows()
	b.cursor = min(b.cursor, len(rows)-1)
	page := m.bgRoom() - 1
	switch key {
	case "up":
		if b.cursor > 0 {
			b.cursor--
		}
	case "down":
		b.cursor = min(len(rows)-1, b.cursor+1)
	case "pgup":
		b.cursor = max(0, b.cursor-page)
	case "pgdown":
		b.cursor = min(len(rows)-1, b.cursor+page)
	case "home":
		b.cursor = 0
	case "end":
		b.cursor = len(rows) - 1
	case "enter", " ", "right":
		return m.openRow(rows[b.cursor])
	case "x":
		switch r := rows[b.cursor]; {
		case r.shell != nil && r.shell.State == "running":
			return m.killShell(r.shell.ID)
		case r.agent != nil && r.agent.live():
			return m.stopAgent(*r.agent)
		case r.other != nil && !r.other.ended:
			b.other, b.ask, b.yes = r.other, true, false
		}
	case "esc", "ctrl+c":
		m.bg = nil
	}
	return nil
}

// outsideNote marks a command that ran outside the sandbox (PRD-061).
func outsideNote(outside bool, before string) string {
	if !outside {
		return ""
	}
	return before + i18n.T("outside sandbox")
}

func (m *model) renderBackgroundSheet(width int) string {
	b, st := m.bg, m.styles
	var out textBuilder
	out.WriteString(st.dim.Render(strings.Repeat("─", max(1, width))) + "\n")
	if b.other != nil {
		m.renderOther(&out, width)
		return out.String()
	}
	if b.detail != "" {
		s := b.output
		if s == nil {
			for _, x := range m.shells {
				if x.ID == b.detail {
					x := x
					s = &x
				}
			}
		}
		if s == nil {
			if b.err != "" {
				out.WriteString(errorRows(st, b.err, width))
			} else {
				out.WriteString("  " + st.dim.Render(i18n.T("Loading…")) + "\n")
			}
			out.WriteString("\n  " + st.dim.Render(i18n.T("← to go back · esc to close")) + "\n")
			return out.String()
		}
		out.WriteString("  " + st.bold.Render(s.Title()) + "\n")
		kind := "shell"
		if s.MCP {
			kind = i18n.T("MCP call")
		} else if s.Monitor != "" {
			kind = i18n.F("monitor of %s", termtext.Printable(s.Monitor))
		}
		out.WriteString("  " + st.dim.Render(kind+outsideNote(s.Unsandboxed, " · ")) + "\n\n")
		status := stateWord(s.State)
		if s.ExitCode != nil && s.State != "running" && !s.MCP {
			status += i18n.F(" (exit code %d)", *s.ExitCode)
		}
		names, wide := []string{i18n.T("Status:"), i18n.T("Runtime:"), i18n.T("Command:")}, 0
		for _, name := range names {
			wide = max(wide, lipgloss.Width(name)+2)
		}
		out.WriteString("  " + st.bold.Render(padCells(names[0], wide)) + status + "\n")
		out.WriteString("  " + st.bold.Render(padCells(names[1], wide)) + shortDuration(s.Ran(time.Now()).Round(time.Second)) + "\n")
		out.WriteString("  " + st.bold.Render(padCells(names[2], wide)) + truncate(s.Command, max(10, width-4-wide)) + "\n\n")
		out.WriteString("  " + st.bold.Render(i18n.T("Output")) + "\n")
		lines := strings.Split(strings.TrimRight(s.Output, "\n"), "\n")
		if strings.TrimSpace(s.Output) == "" {
			switch {
			case b.err != "": // said below
			case b.output == nil:
				out.WriteString("  " + st.dim.Render(i18n.T("Loading…")) + "\n")
			case s.State != "running":
				out.WriteString("  " + st.dim.Render(i18n.T("No output")) + "\n")
			default:
				out.WriteString("  " + st.dim.Render(i18n.T("No output yet")) + "\n")
			}
		} else {
			if len(lines) > 10 {
				lines = lines[len(lines)-10:]
			}
			inner := max(10, width-6)
			out.WriteString("  " + st.dim.Render("╭"+strings.Repeat("─", inner+2)+"╮") + "\n")
			for _, l := range lines {
				if l = strings.ReplaceAll(l, "\t", "    "); s.Monitor != "" {
					l = termtext.Printable(ansi.Strip(l))
				}
				l = truncate(l, inner)
				out.WriteString("  " + st.dim.Render("│") + " " + l + strings.Repeat(" ", max(0, inner-lipgloss.Width(l))) + " " + st.dim.Render("│") + "\n")
			}
			out.WriteString("  " + st.dim.Render("╰"+strings.Repeat("─", inner+2)+"╯") + "\n")
			out.WriteString("  " + st.dim.Render(i18n.N(len(lines), "Showing %d line", "Showing %d lines")) + "\n")
		}
		if b.err != "" {
			out.WriteString(errorRows(st, b.err, width))
		}
		hint := i18n.T("← to go back · x to stop · enter/space to close · esc to close")
		if s.State != "running" {
			hint = i18n.T("← to go back · enter/space to close · esc to close")
		}
		out.WriteString("\n  " + st.dim.Render(hint) + "\n")
		return out.String()
	}
	rows, running, ended := m.bgRows()
	b.cursor = min(b.cursor, len(rows)-1)
	shells := len(m.backgroundShells())
	out.WriteString("  " + st.bold.Render(i18n.T("Background")) + "\n")
	if running > 0 {
		out.WriteString("  " + st.dim.Render(shellsLabel(shells, running-shells, m.runningRuns(), m.runningCalls(), shells-m.stillRunning())) + "\n")
	}
	out.WriteString("\n")
	if b.err != "" {
		out.WriteString(errorRows(st, b.err, width) + "\n")
	} else if running == 0 {
		out.WriteString("  " + st.dim.Render(i18n.T("Nothing is running. ctrl+b moves a running command here.")) + "\n\n")
	}
	line := cutLines(&out, "  ", max(10, width-4))
	from, to := window(b.cursor, len(rows), m.bgRoom())
	if from > 0 {
		line(st.hit(hitMove, 0, false) + st.dim.Render(i18n.F("  ↑ %d more", from)))
	}
	now := time.Now()
	for i := from; i < to; i++ {
		mark, name, about := "  ", i18n.F("Earlier in this session (%d)", ended), ""
		if i != running {
			name, about = bgRowText(rows[i], now)
			aboutW := lipgloss.Width(about)
			nameW := min(50, max(10, width-aboutW-12))
			name = truncate(termtext.Printable(name), nameW)
			about = strings.Repeat(" ", max(0, nameW-lipgloss.Width(name))) + "   " + st.dim.Render(termtext.Printable(about))
		} else if b.earlier {
			about = st.dim.Render(i18n.T(" · enter to hide"))
		}
		if i == b.cursor {
			mark, name = st.cyan.Render("❯")+" ", st.cyan.Render(name)
		}
		dot := st.dim.Render("●") + " "
		if i == running {
			dot = "  "
		}
		line(st.hit(hitEnter, i, i == b.cursor) + mark + dot + name + about)
	}
	if to < len(rows) {
		line(st.hit(hitMove, len(rows)-1, false) + st.dim.Render(i18n.F("  ↓ %d more", len(rows)-to)))
	}
	hint := i18n.T("↑/↓ to navigate · enter to view · esc to close")
	if b.cursor < running {
		hint = i18n.T("↑/↓ to navigate · x to stop · enter to view · esc to close")
	}
	out.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return out.String()
}

// bgRoom is how many rows of the list fit.
func (m *model) bgRoom() int { return max(3, m.height-14) }

// decodeArgsMap reads a tool call's arguments from an event: an object, or
// JSON text.
func decodeArgsMap(v any) map[string]any {
	switch a := v.(type) {
	case map[string]any:
		return a
	case string:
		var out map[string]any
		_ = json.Unmarshal([]byte(a), &out)
		return out
	}
	return nil
}
