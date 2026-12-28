package tui

import (
	"math"
	"strings"
)

// plainAnswer is an answer without colours, as the model wrote it: with the
// indentation and the inner spaces of its code and tables.
func plainAnswer(o *Options, text string, width int) string {
	lines := strings.Split(strings.Trim(mdUnsafe(text), "\r\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(rawLine(l), " ")
	}
	text = strings.TrimRight(hungAnswer(o, strings.Join(lines, "\n"), "\n"), " \n") + "\n"
	if width < flowWidth {
		text = strings.TrimRight(layoutText(text, width), "\n") + "\n"
	}
	return text
}

// rawLine is a line of text with spaces for its tabs and without control
// characters.
func rawLine(line string) string {
	clean := true
	for i := 0; i < len(line) && clean; i++ {
		clean = line[i] >= ' ' && line[i] != 0x7f && line[i] != 0xc2
	}
	if clean {
		return line
	}
	var b textBuilder
	column, from := 0, 0
	for i := 0; i < len(line); {
		n := 1
		if line[i] != '\t' {
			if n = controlLen(line, i); n == 0 {
				i++
				continue
			}
		}
		b.WriteString(line[from:i])
		column += cellsOf(line[from:i])
		if line[i] == '\t' {
			b.WriteString(blanks(4 - column%4))
			column += 4 - column%4
		}
		i += n
		from = i
	}
	b.WriteString(line[from:])
	return b.String()
}

// drawPlain draws a line as it came: all of it is code. One that is too long
// goes on under where its text starts, as appendFolded lays out the history.
func (a *mdLayout) drawPlain(line string, next int, whole bool) int {
	line = rawLine(line)
	if a.mid != nil {
		p := *a.mid
		return a.inline(&p, line, a.hang, next, whole, false)
	}
	var p mdInline
	text := strings.TrimRight(line, " ")
	if text == "" && whole && len(a.lines) == 0 { // an answer does not start with one
		return next
	}
	if a.hang = ""; cellsOf(text) <= a.width {
		p.raw = true
		return a.inline(&p, text, "", next, whole, false)
	}
	p.code, p.at = math.MaxInt, len(line)-len(strings.TrimLeft(line, " "))
	first := blanks(min(p.at, a.width/2))
	if p.at+len(answerIndent) <= (a.width+len(answerIndent))/2 {
		a.hang = first
	}
	return a.inline(&p, line, first, next, whole, false)
}
