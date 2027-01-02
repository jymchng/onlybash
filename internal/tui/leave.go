package tui

// Leaving a conversation: ctrl+c or ctrl+d twice, /exit. The daemon goes on
// with the turn, its background commands and agents. What ends with the
// terminal (workflow scripts, reminders, a goal's checks, messages that still wait here)
// is named first. Monitors end too, but are not asked about, as in Claude Code.

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// ctrlDWindow is how long a first ctrl+d stays armed, as in Claude Code.
const ctrlDWindow = 800 * time.Millisecond

// leaveSheet is the question before work ends.
type leaveSheet struct {
	sel   int
	stops []string
	rows  []string
}

// confirmExit arms the exit, and leaves when the same key armed it just before.
func (m *model) confirmExit(ctrlD bool) tea.Cmd {
	window := exitWindow
	if ctrlD {
		window = ctrlDWindow
	}
	if ctrlD == m.exitByD && !m.exitArmed.IsZero() && time.Since(m.exitArmed) < window {
		m.exitArmed = time.Time{}
		return m.leave()
	}
	m.exitByD, m.exitArmed = ctrlD, time.Now()
	armed := m.exitArmed
	return tea.Tick(window, func(time.Time) tea.Msg { return exitDisarmMsg{at: armed} })
}

func (m *model) exitHint() string {
	if m.exitByD {
		return i18n.T("ctrl+d again to exit")
	}
	return i18n.T("ctrl+c again to exit")
}

// leave quits, or asks first when work would end.
func (m *model) leave() tea.Cmd {
	s := &leaveSheet{rows: []string{i18n.T("Stay"), i18n.T("Leave")}}
	if !m.opts.Attached { // one in the background keeps these
		var kept []string
		for _, w := range m.backgroundShells() {
			if w.Workflow != nil {
				s.stops, kept = append(s.stops, i18n.F("workflow %s", cleanTitle(w.Workflow.Name))), []string{i18n.T("workflows")}
			}
		}
		if next := m.nextReminder(); next != "" {
			s.stops, kept = append(s.stops, i18n.F("%s waits until the conversation is open again", next)), append(kept, i18n.T("reminders"))
		}
		if m.goal != nil && !m.goal.paused {
			kept = append(kept, i18n.T("turns for the goal"))
		}
		if len(kept) > 0 && m.sessionID != "" {
			s.rows = append(s.rows, i18n.F("Move to the background and leave · %s go on", strings.Join(kept, i18n.T(" and "))))
		}
	}
	if m.goal != nil && !m.goal.paused && !m.opts.Attached {
		s.stops = append(s.stops, i18n.T("the goal pauses until you send a message here again"))
	}
	if n := len(m.queued); n > 0 {
		s.stops = append(s.stops, i18n.N(n, "%d queued message will not be sent", "%d queued messages will not be sent"))
	}
	s.stops = append(s.stops, m.waitsElsewhere()...)
	if len(s.stops) == 0 {
		return m.quit()
	}
	if m.overlay != nil {
		m.hubPreferences, m.overlay = m.overlay.hubPreferences, nil
	}
	m.leaving, m.panelFocus = s, false
	return nil
}

func (m *model) quit() tea.Cmd {
	if m.opts.Attached {
		m.closeStream() // its turn goes on in the daemon
	}
	return tea.Quit
}

// goesOn says what the daemon still does after the terminal has left, "" for
// nothing.
func (m *model) goesOn() string {
	var parts []string
	if m.running {
		parts = append(parts, i18n.T("the turn"))
	}
	runs := m.runningRuns()
	if n := m.stillRunning() - runs; n > 0 {
		parts = append(parts, shellsLabel(n, 0, 0, m.runningCalls(), 0))
	}
	if runs > 0 && m.opts.Attached {
		parts = append(parts, i18n.N(runs, "%d workflow", "%d workflows"))
	}
	agents := 0
	for _, e := range m.subagents {
		if e.Background && e.TaskID != "" && !e.Script && e.live() { // a workflow's agents end with it
			agents++
		}
	}
	if agents > 0 {
		parts = append(parts, i18n.N(agents, "%d agent", "%d agents"))
	}
	return strings.Join(parts, ", ")
}

func (m *model) handleLeaveKey(msg tea.KeyMsg) tea.Cmd {
	s, key := m.leaving, msg.String()
	switch {
	case key == "up" || key == "shift+tab":
		s.sel = max(0, s.sel-1)
		return nil
	case key == "down" || key == "tab":
		s.sel = min(len(s.rows)-1, s.sel+1)
		return nil
	case key == "esc" || key == "ctrl+c" || key == "ctrl+d":
		s.sel = 0
	case !msg.Paste && len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(s.rows):
		s.sel = int(key[0] - '1')
	case key != "enter":
		return nil
	}
	m.leaving = nil
	switch s.sel {
	case 1:
		return m.quit()
	case 2:
		return m.backgroundCommand("")
	}
	if m.canDrainQueue() { // the turn ended meanwhile
		return m.dispatchQueued()
	}
	return nil
}

func (m *model) renderLeaveSheet(width int) string {
	s, st := m.leaving, m.styles
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	line := cutLines(&b, "  ", max(10, width-4))
	line(st.bold.Render(i18n.T("Leave the conversation?")))
	line(i18n.T("This stops:"))
	for _, what := range s.stops {
		line("● " + termtext.Printable(what))
	}
	if on := m.goesOn(); on != "" {
		line(st.dim.Render(i18n.F("This goes on in the background: %s", on)))
	}
	b.WriteString("\n")
	for i, r := range s.rows {
		mark, text := "  ", fmt.Sprintf("%d. %s", i+1, r)
		if i == s.sel {
			mark, text = "❯ ", st.bold.Render(text)
		}
		line(st.hit(hitEnter, i, i == s.sel) + mark + text)
	}
	b.WriteString("\n")
	line(st.dim.Render(i18n.T("↑/↓ or a number · enter to choose · esc to stay")))
	return b.String()
}
