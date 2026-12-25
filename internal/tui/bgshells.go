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
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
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
	cursor int
	detail string // shell id whose page is open
	single bool   // opened straight on the only shell's page
	output *client.Shell
	err    string // why the page or the list is not up to date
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

// earlierShells is the ended background shells.
func (m *model) earlierShells() []client.Shell {
	var out []client.Shell
	for _, s := range m.shells {
		if s.Background && s.State != "running" {
			out = append(out, s)
		}
	}
	return out
}

// shellsLabel is the footer's count: "1 shell", "2 shells", "1 workflow",
// "1 MCP call", or, with different ones, "3 background tasks". shells counts
// workflows and calls too.
func shellsLabel(shells, agents, workflows, calls int) string {
	if calls > 0 && calls == shells && agents == 0 {
		return plural(shells, "MCP call", "MCP calls")
	}
	if workflows > 0 && workflows == shells && agents == 0 {
		return plural(shells, "workflow", "workflows")
	}
	if agents > 0 || workflows > 0 || calls > 0 {
		return plural(shells+agents, "background task", "background tasks")
	}
	return plural(shells, "shell", "shells")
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
		m.history = append(m.history, m.errorLine("Could not stop the command. "+m.errText(msg.killErr, "")))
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
	m.shells = msg.shells
	if m.shellSeen == nil {
		m.shellSeen = map[string]bool{}
	}
	wake := false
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
		}
		row := noticeRow(&m.opts, notice(s.Title(), s.State == "killed", s.ExitCode))
		if s.WakeHeld {
			row = strings.TrimSuffix(row, "\n") + m.styles.dim.Render(" · the agent will hear of it with your next message") + "\n"
		}
		m.history = append(m.history, row)
		if !s.Notified {
			wake = true
		}
	}
	var cmds []tea.Cmd
	if m.bg != nil && m.bg.detail != "" {
		cmds = append(cmds, m.loadShellDetail(m.bg.detail))
	}
	if m.runs != nil && m.runs.run != "" {
		cmds = append(cmds, m.loadRun(m.runs.run))
	}
	if wake && !m.serverWakes && !m.running && m.question == nil {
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
	m.toast, m.toastUntil = "command moved to the background", time.Now().Add(3*time.Second)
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
		return "(ctrl+b twice to run in background)"
	}
	return "(ctrl+b to run in background)"
}

// openBackground opens the dialog: the page of the only shell, else the list.
func (m *model) openBackground() tea.Cmd {
	m.bgFocus = false
	m.bg = &bgSheet{}
	running := m.backgroundShells()
	if len(running) == 1 && len(m.earlierShells()) == 0 {
		if running[0].Workflow != nil {
			m.bg = nil
			return m.openRuns(running[0].ID)
		}
		m.bg.detail, m.bg.single = running[0].ID, true
		return tea.Batch(m.loadShellDetail(running[0].ID), m.scheduleShellPoll())
	}
	return m.scheduleShellPoll()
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

// bgRows is the list's rows: running shells, then the "Earlier" row.
func (m *model) bgRows() []client.Shell { return m.backgroundShells() }

func (m *model) handleBackgroundKey(msg tea.KeyMsg) tea.Cmd {
	b := m.bg
	key := msg.String()
	if b.detail != "" {
		switch key {
		case "left":
			if b.single {
				b.single = false
			}
			b.detail, b.output, b.err = "", nil, ""
		case "x":
			id := b.detail
			b.detail, b.output, b.err = "", nil, ""
			if len(m.backgroundShells()) <= 1 {
				m.bg = nil
			}
			return m.killShell(id)
		case "esc", "enter", " ", "ctrl+c":
			m.bg = nil
		}
		return nil
	}
	rows := m.bgRows()
	switch key {
	case "up":
		if b.cursor > 0 {
			b.cursor--
		}
	case "down":
		if b.cursor < len(rows) {
			b.cursor++
		}
	case "enter", " ", "right":
		if b.cursor < len(rows) {
			if rows[b.cursor].Workflow != nil {
				m.bg = nil
				return m.openRuns(rows[b.cursor].ID)
			}
			b.detail, b.err = rows[b.cursor].ID, ""
			return m.loadShellDetail(b.detail)
		}
	case "x":
		if b.cursor < len(rows) {
			return m.killShell(rows[b.cursor].ID)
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
	return before + "outside sandbox"
}

func (m *model) renderBackgroundSheet(width int) string {
	b, st := m.bg, m.styles
	var out textBuilder
	out.WriteString(st.dim.Render(strings.Repeat("─", max(1, width))) + "\n")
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
				out.WriteString("  " + st.dim.Render("Loading…") + "\n")
			}
			out.WriteString("\n  " + st.dim.Render("← to go back · esc to close") + "\n")
			return out.String()
		}
		out.WriteString("  " + st.bold.Render(s.Title()) + "\n")
		kind := "shell"
		if s.MCP {
			kind = "MCP call"
		}
		out.WriteString("  " + st.dim.Render(kind+outsideNote(s.Unsandboxed, " · ")) + "\n\n")
		end := time.Now()
		if s.EndedAt != nil {
			end = *s.EndedAt
		}
		status := s.State
		if s.ExitCode != nil && s.State != "running" && !s.MCP {
			status += fmt.Sprintf(" (exit code %d)", *s.ExitCode)
		}
		out.WriteString("  " + st.bold.Render("Status:") + "   " + status + "\n")
		out.WriteString("  " + st.bold.Render("Runtime:") + "  " + shortDuration(end.Sub(s.StartedAt).Round(time.Second)) + "\n")
		out.WriteString("  " + st.bold.Render("Command:") + "  " + truncate(s.Command, max(10, width-14)) + "\n\n")
		out.WriteString("  " + st.bold.Render("Output") + "\n")
		lines := strings.Split(strings.TrimRight(s.Output, "\n"), "\n")
		if strings.TrimSpace(s.Output) == "" {
			switch {
			case b.err != "": // said below
			case b.output == nil:
				out.WriteString("  " + st.dim.Render("Loading…") + "\n")
			case s.State != "running":
				out.WriteString("  " + st.dim.Render("No output") + "\n")
			default:
				out.WriteString("  " + st.dim.Render("No output yet") + "\n")
			}
		} else {
			if len(lines) > 10 {
				lines = lines[len(lines)-10:]
			}
			inner := max(10, width-6)
			out.WriteString("  " + st.dim.Render("╭"+strings.Repeat("─", inner+2)+"╮") + "\n")
			for _, l := range lines {
				l = truncate(strings.ReplaceAll(l, "\t", "    "), inner)
				out.WriteString("  " + st.dim.Render("│") + " " + l + strings.Repeat(" ", max(0, inner-lipgloss.Width(l))) + " " + st.dim.Render("│") + "\n")
			}
			out.WriteString("  " + st.dim.Render("╰"+strings.Repeat("─", inner+2)+"╯") + "\n")
			out.WriteString("  " + st.dim.Render(fmt.Sprintf("Showing %s", plural(len(lines), "line", "lines"))) + "\n")
		}
		if b.err != "" {
			out.WriteString(errorRows(st, b.err, width))
		}
		hint := "← to go back · x to stop · enter/space to close · esc to close"
		if s.State != "running" {
			hint = "← to go back · enter/space to close · esc to close"
		}
		out.WriteString("\n  " + st.dim.Render(hint) + "\n")
		return out.String()
	}
	rows := m.bgRows()
	out.WriteString("  " + st.bold.Render("Background") + "\n")
	out.WriteString("  " + st.dim.Render(shellsLabel(len(rows), 0, m.runningRuns(), m.runningCalls())) + "\n\n")
	if b.err != "" {
		out.WriteString(errorRows(st, b.err, width) + "\n")
	} else if len(rows) == 0 {
		out.WriteString("  " + st.dim.Render("Nothing is running. ctrl+b moves a running command here.") + "\n\n")
	}
	cmdW := min(50, max(10, width-20))
	for i, s := range rows {
		on := i == b.cursor
		prefix := "    "
		name := truncate(s.Command, cmdW)
		if s.Workflow != nil {
			name = truncate(shownText(runLine(&s, time.Now())), cmdW)
		}
		pad := strings.Repeat(" ", max(0, cmdW-lipgloss.Width(name)))
		if on {
			prefix = "  " + st.cyan.Render("❯") + " "
			name = st.cyan.Render(name)
		}
		out.WriteString(prefix + st.dim.Render("●") + " " + name + pad + "   " + st.dim.Render("running"+outsideNote(s.Unsandboxed, " · ")) + "\n")
	}
	earlier := fmt.Sprintf("Earlier in this session (%d)", len(m.earlierShells()))
	if b.cursor == len(rows) {
		out.WriteString("  " + st.cyan.Render("❯") + "   " + earlier + "\n")
	} else {
		out.WriteString("      " + earlier + "\n")
	}
	hint := "↑/↓ to navigate · x to stop · enter to view · esc to close"
	if b.cursor == len(rows) {
		hint = "↑/↓ to navigate · esc to close"
	}
	out.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return out.String()
}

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
