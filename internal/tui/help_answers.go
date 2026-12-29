package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
)

// helpAnswers is what somebody new asks in the first hour, with the way to
// it. It stands before the keys: those are no answer to who does not know
// what to look for (card #510).
func (m *model) helpAnswers(width int) string {
	rows := [][2]string{
		{i18n.T("Stop what runs"), "esc"},
		{i18n.T("Go back, files too"), i18n.T("esc esc or /rewind")},
		{i18n.T("See what it cost"), "/usage"},
		{i18n.T("Find an old conversation"), i18n.T("/resume or onlybash --continue")},
		{i18n.T("Be asked more, or less"), "shift+tab"},
	}
	wide := 0
	for _, r := range rows {
		wide = max(wide, lipgloss.Width(r[0]))
	}
	var b textBuilder
	for _, r := range rows {
		b.WriteString(fitWidth("  "+r[0]+strings.Repeat(" ", wide-lipgloss.Width(r[0])+2)+m.styles.bold.Render(r[1]), max(1, width)) + "\n")
	}
	return b.String()
}

// helpGeneral is the first page of /help. In a window that it does not fit in
// it scrolls, and says so: the terminal would show its end only.
func (m *model) helpGeneral(width int) (page string, scrolls bool) {
	s, st := m.info, m.styles
	text := "  " + wrapPrompt(i18n.T("OnlyBash works in your project and runs commands with your permission."), width) + "\n\n" +
		m.helpAnswers(width) + "\n  " + st.bold.Render(i18n.T("Shortcuts")) + "\n" + m.shortcutGuide(width)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	room := max(4, m.height-9) // the title, the link and the keys stand around it
	if len(lines) <= room {
		s.scroll = 0
		return text, false
	}
	room-- // for how many follow
	s.scroll = max(0, min(s.scroll, len(lines)-room))
	page = strings.Join(lines[s.scroll:s.scroll+room], "\n") + "\n"
	if more := len(lines) - s.scroll - room; more > 0 {
		page += "  " + st.dim.Render(i18n.F("↓ %d more", more)) + "\n"
	}
	return page, true
}
