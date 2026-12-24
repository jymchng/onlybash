package tui

import "strings"

// liveTailRows is how many of a running command's newest lines are drawn.
const liveTailRows = 5

// liveTailBlock draws the running foreground command's newest output lines
// under its row, dimmed and hung on a ⎿ connector like a result, replaced in
// place as tool.output events arrive (PRD-048). It is empty until the
// command prints something; the finished row replaces it.
func (m *model) liveTailBlock() string {
	tail := m.liveTails[m.fgShell]
	if strings.TrimSpace(tail) == "" {
		return ""
	}
	lines := strings.Split(tail, "\n")
	if len(lines) > liveTailRows {
		lines = lines[len(lines)-liveTailRows:]
	}
	width := max(1, m.contentWidth()-6)
	var b strings.Builder
	for i, l := range lines {
		l = fitWidth(stripANSI(l), width)
		prefix := "     "
		if i == 0 {
			prefix = "  ⎿  "
		}
		b.WriteString(m.styles.dim.Render(prefix+l) + "\n")
	}
	return b.String()
}
