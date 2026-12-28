package tui

// What keeps the screen whole whatever stands on it (card #480): text is
// cleaned before it is measured, and what is too tall for the window is cut
// where the cursor stays in view.

import (
	"strings"

	"github.com/jymchng/onlybash/internal/termtext"
)

// ownMarks are the control characters and the end of the sequences (clicks.go)
// that mean something to what draws.
const ownMarks = "\x00" + clipMark + sideMark + joinMarks + "z"

// settled is a text with what the terminal does not draw taken out, and with
// spaces for its tabs, whose width depends on where they stand.
// An answer's Markdown keeps them: they mean something there.
func settled(text string) string {
	text = termtext.Settle(text, ownMarks)
	if strings.Contains(text, mdMark+"\n") {
		return text
	}
	return spacedTabs(text)
}

// flatRow is a text for a place with one row.
func flatRow(s string) string {
	if strings.ContainsAny(s, "\n\r") {
		s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
	}
	return settled(s)
}

// fitRows cuts a screen to the window's height: the last rows stay, or those
// from the one above the cursor on. The spans move with their rows.
func fitRows(text string, height int, spans []footerSpan) (string, []footerSpan) {
	rows := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	from := len(rows) - height
	if height <= 0 || from < 0 {
		return text, spans
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if row := strings.TrimLeft(stripANSI(rows[i]), " │"); strings.HasPrefix(row, "❯") || strings.HasPrefix(row, "! ") {
			from = min(from, max(0, i-1))
			break
		}
	}
	var kept []footerSpan
	for _, s := range spans {
		if s.Line -= from; s.Line >= 0 && s.Line < height {
			kept = append(kept, s)
		}
	}
	return strings.Join(rows[from:from+height], "\n"), kept
}
