package tui

import "strings"

// wrapPrompt is a prompt or a note as the conversation shows it: every line
// with its own indentation and inner spaces, the ones after the first two
// columns in, under the glyph's text. Where width is a real one, a line that
// does not fit goes on under where its text starts, as layoutText does it
// for flowWidth.
func wrapPrompt(text string, width int) string {
	if width <= 4 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if l = strings.TrimRight(rawLine(l), " "); i > 0 && l != "" {
			l = answerIndent + l
		}
		lines[i] = l
	}
	if width >= flowWidth {
		return strings.Join(lines, "\n")
	}
	var rows []string
	for i, l := range lines {
		if i == 0 { // the glyph stands before it
			rows = appendFolded(rows, answerIndent+l, width)
			rows[0] = rows[0][len(answerIndent):]
			continue
		}
		rows = appendFolded(rows, l, width)
	}
	return strings.Join(rows, "\n")
}

// spacedTabs is a line for the input field, which would make one space of a
// tab: the indentation of pasted code stays to be seen.
func spacedTabs(line string) string { return strings.ReplaceAll(line, "\t", "    ") }

// composedInput returns the full prompt: the completed lines and the one in
// the input field, as they were written. The blank lines around it go, and
// the spaces around a prompt of one line or a command.
func (m *model) composedInput() string {
	text := strings.TrimRight(strings.Join(m.inputLines(), "\n"), " \t\r\n")
	bare := strings.TrimLeft(text, " \t\r\n")
	if !strings.Contains(bare, "\n") || strings.HasPrefix(bare, "/") {
		return bare
	}
	lead := text[:len(text)-len(bare)]
	return lead[strings.LastIndexByte(lead, '\n')+1:] + bare
}
