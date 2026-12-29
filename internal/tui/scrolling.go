package tui

// Scrolling the conversation, and what the first and last row say while it is
// scrolled up: after Claude Code's documentation ("Scroll the conversation").

import (
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
)

// viewMetrics is what drawing leaves for the next keys.
type viewMetrics struct {
	avail   int
	updates int // Update calls on this model and its copies (tests, diagnostics)

	// Since the view was scrolled up: whose conversation it was, how many
	// entries that had, and whether an answer was being written.
	away    bool
	view    string
	entries int
	writing bool

	focus focusView // focus.go
}

// scrollKey takes the keys that scroll the conversation. The actions
// scroll:* of keybindings.json stand for them.
func (m *model) scrollKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	by := 0
	switch msg.Type {
	case tea.KeyPgUp:
		by = m.page()
	case tea.KeyPgDown:
		by = -m.page()
	case tea.KeyCtrlPgUp:
		by = m.fullPage()
	case tea.KeyCtrlPgDown:
		by = -m.fullPage()
	case tea.KeyCtrlHome:
		by = m.maxScroll()
	case tea.KeyCtrlEnd:
		by = -m.scroll
	case tea.KeyCtrlShiftUp:
		by = 1
	case tea.KeyCtrlShiftDown:
		by = -1
	default:
		return nil, false
	}
	m.scrollBy(by)
	if by < 0 {
		return nil, true
	}
	return m.maybeLoadEarlier(), true
}

// page is a PgUp/PgDn step: half the visible height.
func (m *model) page() int { return max(1, m.viewportHeight()/2) }

// fullPage is the visible height less two lines of overlap.
func (m *model) fullPage() int { return max(1, m.viewportHeight()-2) }

// noteAway remembers what was there when the view was scrolled up.
func (m *model) noteAway() {
	if v := m.metrics; v != nil && (m.scroll == 0 || !v.away || v.view != m.viewKey) {
		sm := m.shown()
		v.away, v.view, v.entries, v.writing = m.scroll > 0, m.viewKey, len(sm.history), sm.answer != ""
	}
}

// newMessages counts what came since: prompts, answers and tool calls.
func (m *model) newMessages() int {
	v, sm := m.metrics, m.shown()
	if v == nil || !v.away || v.view != m.viewKey || m.transcript != nil || sm.rc == nil {
		return 0
	}
	n := 0
	for i := v.entries; i < len(sm.rc.entries) && i < len(sm.history); i++ {
		for _, l := range sm.rc.entries[i].lines {
			if l = stripANSI(l); strings.HasPrefix(l, "● ") || strings.HasPrefix(l, promptMark) {
				n++
			}
		}
	}
	if sm.running && sm.answer != "" && (!v.writing || len(sm.history) > v.entries) {
		n++
	}
	return n
}

// promptAbove is the line of the newest prompt above the view, -1 for none.
func (m *model) promptAbove(lines []string, start int) int {
	if m.scroll == 0 || m.transcript != nil {
		return -1
	}
	for i := start - 1; i >= 0; i-- {
		// Only a line with the mark near its start is worth a closer look.
		if l := lines[i]; strings.Contains(l[:min(len(l), 60)], promptMark[:len(promptMark)-1]) && strings.HasPrefix(stripANSI(l), promptMark) {
			return i
		}
	}
	return -1
}

// scrolledRows puts the prompt above the view in the first row of what is
// shown, and what is below it in the last.
func (m *model) scrolledRows(lines, shown []string, start int) []string {
	end := start + len(shown)
	if m.scroll == 0 || end >= len(lines) || len(shown) < 2 {
		return shown
	}
	out := append([]string(nil), shown...)
	width := m.contentWidth()
	if i := m.promptAbove(lines, start); i >= 0 && len(out) > 2 {
		out[0] = m.styles.dim.Render(ansi.Truncate(strings.TrimRight(stripANSI(lines[i]), " "), width, "…"))
	}
	what := i18n.N(len(lines)-end, "%d more line below", "%d more lines below")
	if n := m.newMessages(); n > 0 {
		what = i18n.N(n, "%d new message", "%d new messages")
	}
	how := m.followKey()
	if _, open := m.openPanel(); open && m.transcript == nil {
		how = i18n.T("scroll down") // the panel has the keys
	} else if m.transcript != nil {
		how = i18n.T("end")
	}
	what = "  ↓ " + what
	if long := what + " · " + i18n.F("%s to follow", how); ansi.StringWidth(long) <= width {
		what = long
	}
	out[len(out)-1] = m.styles.dim.Render(ansi.Truncate(what, width, "…"))
	return out
}

// followKey is the key for the end of the conversation. A Mac does not send
// Ctrl+End.
func (m *model) followKey() string {
	for k, to := range m.keymap {
		if key, ok := strings.CutPrefix(k, "Scroll\x00"); ok && to == "ctrl+end" {
			return key
		}
	}
	if runtime.GOOS == "darwin" {
		return i18n.T("click, or fn+↓")
	}
	return "ctrl+end"
}

// clickEdge takes a click on one of those two rows.
func (m *model) clickEdge(y int) bool {
	if m.scroll == 0 {
		return false
	}
	lines, avail := m.displayLines(), m.viewportHeight()
	start, end := viewRange(len(lines), avail, m.scroll)
	if end-start < 2 || end >= len(lines) {
		return false
	}
	if y == end-start-1 {
		m.scroll = 0
		return true
	}
	at := m.promptAbove(lines, start)
	if y != 0 || at < 0 || end-start < 3 {
		return false
	}
	// Below the first row, which goes on to name the prompt before it.
	m.scroll = max(0, min(len(lines)-avail-max(0, at-1), m.maxScroll()))
	return true
}
