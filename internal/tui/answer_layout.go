package tui

// A streamed answer is laid out as it grows (card #215): the lines its words
// have filled do not change when more text arrives, so each frame lays out
// the last line only. The result is RenderAssistant's, line by line.

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// answerIndent hangs an answer's lines under its first one.
const answerIndent = "  "

// answerLayout holds the finished lines of the answer being streamed.
type answerLayout struct {
	text   string // the answer so far
	width  int    // of the text, without the indent
	mark   string // what the first line starts with
	spaced bool   // blank lines before block openers, as spaceBlocks puts them
	pos    int    // text[pos:] is on no finished line
	lines  []string
}

// appendTo lays out text and appends its lines to dst.
func (a *answerLayout) appendTo(dst []string, text string, width int, mark string, spaced bool) []string {
	if a.width != width || a.mark != mark || a.spaced != spaced || !strings.HasPrefix(text, a.text) {
		*a = answerLayout{width: width, mark: mark, spaced: spaced}
	}
	a.text = text
	for {
		line, n, full := wrapLine(text[a.pos:], width)
		if full {
			a.add(line)
			a.pos += n
			continue
		}
		// The last line can still grow: it is laid out again next time.
		finished := len(a.lines)
		a.add(line)
		if spaced && len(dst) > 0 && needsGap(dst[len(dst)-1], a.lines[0]) {
			dst = append(dst, "")
		}
		dst = append(dst, a.lines...)
		a.lines = a.lines[:finished]
		return dst
	}
}

func (a *answerLayout) add(line string) {
	if len(a.lines) == 0 {
		a.lines = append(a.lines, a.mark+line)
		return
	}
	line = answerIndent + line
	if a.spaced && needsGap(a.lines[len(a.lines)-1], line) {
		a.lines = append(a.lines, "")
	}
	a.lines = append(a.lines, line)
}

// wrapLine returns the first line of s at width and where the next one
// starts, breaking as layoutText does. full is false when s ends before the
// line does.
func wrapLine(s string, width int) (line string, next int, full bool) {
	var b strings.Builder
	cells := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\n' {
			return b.String(), i + 1, true
		}
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		end := len(s)
		if n := strings.IndexFunc(s[i:], unicode.IsSpace); n >= 0 {
			end = i + n
		}
		w := cellsOf(s[i:end])
		if cells > 0 {
			if cells+1+w > width {
				return b.String(), i, true
			}
			b.WriteByte(' ')
			cells++
		} else if w > width {
			// A word longer than the line fills it.
			if n := cutWord(s[i:end], width); i+n < end {
				return s[i : i+n], i + n, true
			}
		}
		b.WriteString(s[i:end])
		cells += w
		i = end
	}
	return b.String(), len(s), false
}

// addAnswer appends a streamed piece to the answer without copying what is
// there. m.answer stays a plain string: the builder only ever writes after
// it, and a different answer starts a new builder.
func (m *model) addAnswer(text string) {
	if m.answerBuf == nil || m.answerBuf.String() != m.answer {
		m.answerBuf = &strings.Builder{}
		m.answerBuf.WriteString(m.answer)
	}
	m.answerBuf.WriteString(text)
	m.answer = m.answerBuf.String()
}
