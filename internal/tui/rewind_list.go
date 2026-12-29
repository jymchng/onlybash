package tui

// The list of /rewind and Esc Esc: the prompts, oldest first, the newest
// marked. Enter opens the menu for one, Esc leaves, and nothing of it stays in
// the conversation. Text typed here closes it and goes on in the prompt.

import (
	"fmt"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

// rewindList is what the sheet shows before a prompt is chosen.
type rewindList struct {
	previous string // the conversation before /clear: the first row
	rows     []rewindPrompt
	note     string // why files cannot be restored
}

type rewindPrompt struct{ text, changes string }

func (l *rewindList) count() int {
	if l.previous != "" {
		return len(l.rows) + 1
	}
	return len(l.rows)
}

// openRewindList opens it with what the server said.
func (m *model) openRewindList(rows []rewindPrompt, note string) {
	l := &rewindList{previous: m.previous, rows: rows, note: note}
	if l.count() == 0 {
		m.sessionReply("/rewind", i18n.T("No prompts to rewind to. Send one first."), false)
		return
	}
	m.rewindPanel, m.panelFocus = &rewindSheet{command: "/rewind", list: l, sel: l.count() - 1}, false
}

// changesLabel is what a turn changed; p is nil when it is not known.
func changesLabel(p *client.RewindPrompt) string {
	switch {
	case p == nil:
		return i18n.T("code changes unknown")
	case p.Files > 0:
		return fmt.Sprintf("%s +%d -%d", countFiles(p.Files), p.Insertions, p.Deletions)
	case !p.CanRestoreFiles || p.Unfinished:
		return i18n.T("code changes unknown")
	}
	return i18n.T("no code changes")
}

// typedPastRewind closes the list when the person goes on writing. The letter
// goes to the prompt at once: sent again as a message it came after those
// typed behind it, and /diff became diff/.
func (m *model) typedPastRewind(msg tea.KeyMsg) bool {
	if m.rewindPanel == nil || m.rewindPanel.list == nil || msg.Type != tea.KeyRunes || msg.Alt {
		return false
	}
	m.rewindPanel = nil
	return true
}

func (m *model) handleRewindListKey(msg tea.KeyMsg) tea.Cmd {
	s, page := m.rewindPanel, m.rewindListRows()
	last := s.list.count() - 1
	switch msg.String() {
	case "up", "shift+tab":
		s.sel--
	case "down", "tab":
		s.sel++
	case "pgup":
		s.sel -= page
	case "pgdown":
		s.sel += page
	case "home":
		s.sel = 0
	case "end":
		s.sel = last
	case "esc", "ctrl+c":
		m.rewindPanel = nil
	case "enter":
		n := s.sel + 1
		if s.list.previous != "" {
			n--
		}
		if n == 0 {
			m.rewindPanel = nil
			return m.execCommandArgs("/resume", s.list.previous)
		}
		sel := strconv.Itoa(n)
		return m.rewindStep(m.openRewindMenu("/rewind "+sel, sel))
	}
	s.sel = min(max(0, s.sel), last)
	return nil
}

// rewindStep runs cmd; Esc in the sheet that it opens comes back to this one.
func (m *model) rewindStep(cmd tea.Cmd) tea.Cmd {
	back := m.rewindPanel
	if cmd == nil || back.list == nil && back.back == nil {
		return cmd // opened by its number
	}
	return func() tea.Msg {
		msg := cmd()
		if p, ok := msg.(rewindPreviewMsg); ok {
			p.sheet.back = back
		}
		return msg
	}
}

// leaveRewind goes back a step, or says that nothing happened.
func (m *model) leaveRewind() {
	s := m.rewindPanel
	if m.rewindPanel = s.back; s.back == nil {
		m.sessionReply(s.command, i18n.T("Nothing was changed."), false)
	}
}

// escHint ends the line of keys.
func (s *rewindSheet) escHint() string {
	if s.back != nil {
		return i18n.T("esc to go back")
	}
	return i18n.T("esc to leave")
}

// rewindListRows is how many prompts the list shows at once.
func (m *model) rewindListRows() int { return max(3, min(12, m.height-14)) }

func (m *model) renderRewindList(b *textBuilder, line func(string), width int) {
	st, s := m.styles, m.rewindPanel
	total, show := s.list.count(), m.rewindListRows()
	from := min(max(0, s.sel-show/2), max(0, total-show))
	to := min(total, from+show)
	if from > 0 {
		line(st.hit(hitMove, 0, false) + st.dim.Render(i18n.F("  ↑ %d more", from)))
	}
	rows := s.list.rows
	if s.list.previous != "" {
		rows = append([]rewindPrompt{{text: i18n.F("/resume %s (previous session)", s.list.previous)}}, rows...)
	}
	for i := from; i < to; i++ {
		r, mark, tail := rows[i], "  ", ""
		if r.changes != "" {
			tail = " · " + r.changes
		}
		text := ansi.Truncate(r.text, max(10, width-ansi.StringWidth(tail)-3), "…")
		if i == s.sel {
			mark, text = "❯ ", st.bold.Render(text)
		}
		line(st.hit(hitEnter, i, i == s.sel) + mark + text + st.dim.Render(tail))
	}
	if to < total {
		line(st.hit(hitMove, total-1, false) + st.dim.Render(i18n.F("  ↓ %d more", total-to)))
	}
	b.WriteString("\n")
	if s.list.note != "" {
		line(st.dim.Render(i18n.T("Files cannot be restored: ") + s.list.note))
	}
	line(st.dim.Render(i18n.T("↑/↓ to choose · enter to go on · esc to leave")))
}
