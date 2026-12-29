package tui

// Wrapping the composer: bubbles/textinput treats Width as a horizontally
// scrolling viewport — a long prompt stays on one line and scrolls sideways.
// Claude Code wraps the input onto as many rows as it needs, breaking at word
// boundaries (a long word still hard-breaks), with the continuation rows
// aligned under the text after the prompt glyph. When the value fits on one
// row textinput's own View is used unchanged (it pads the line and draws the
// cursor); only an overflowing value is folded here, with the cursor placed on
// the row and column it occupies. The other lines of a prompt of several lines
// wrap the same way (promptRows).

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// inputFitsOnOneRow reports whether the value fits on one row in textinput's
// own view: its Width is the number of value cells it shows (the prompt sits
// outside it), so a longer value would scroll horizontally there.
func inputFitsOnOneRow(value string, inputWidth int) bool {
	if inputWidth < 1 {
		return true
	}
	return lipgloss.Width(value) <= inputWidth
}

// wrapInput folds the live input onto as many rows as it needs. usable is the
// number of value cells each row holds (textinput's Width); prompt is the
// already-styled glyph shown only on the first row ("❯ " or "! "). Rows after
// the first carry no indent: renderInputFrame indents continuation rows by the
// prompt's width. The returned cursorRow is the index of the row holding the
// cursor, for keeping it visible when the rows are windowed to the terminal
// height.
func wrapInput(value string, pos int, prompt string, usable int, focused bool, plain bool, st *styles) (rows []string, cursorRow int) {
	if usable < 1 {
		usable = 1
	}
	lines, cursorRow, cursorCol := wrapWithCursor(value, pos, usable)
	if len(lines) == 0 {
		lines = []string{""}
	}
	out := make([]string, len(lines))
	for i, r := range lines {
		cell := r
		if focused && i == cursorRow {
			cell = insertCursor(r, cursorCol, plain)
		}
		if i == 0 {
			out[i] = prompt + cell
		} else {
			out[i] = cell
		}
	}
	return out, cursorRow
}

// inputCell is one grapheme of the value with the width and rune count it
// occupies.
type inputCell struct {
	text  string
	width int
	runes int
}

// wrapWithCursor splits value into rows of at most usable display cells,
// preserving every character (a space that ends a row stays on that row), and
// reports the cursor's row and column in display cells. pos is the cursor's
// rune offset (as textinput.Position() reports it): the cursor sits on the
// grapheme covering that rune, or after the last grapheme when pos is at the
// end, wrapping to a new row when the current one is full.
func wrapWithCursor(value string, pos, usable int) (rows []string, row, col int) {
	if usable < 1 {
		usable = 1
	}
	var cells []inputCell
	for _, ge := range graphemesOf(value) {
		cells = append(cells, inputCell{ge, ansi.StringWidth(ge), len([]rune(ge))})
	}
	// Rune offset → the index of the grapheme that contains it (len(cells)
	// when the cursor is at the end).
	runeIndex, gi := 0, len(cells)
	for i, c := range cells {
		if pos < runeIndex+c.runes {
			gi = i
			break
		}
		runeIndex += c.runes
	}

	// Lay cells out greedily, breaking at the last space on a full row. Every
	// cell is placed: nothing is dropped, so strings.Join(rows, "") == value.
	var lines [][]int // cell indices per row
	var cur []int
	curW := 0
	for i, c := range cells {
		for {
			if curW+c.width <= usable || curW == 0 {
				// Fits on the current row (a single cell wider than the row
				// overflows it rather than loop forever).
				cur = append(cur, i)
				curW += c.width
				break
			}
			// Does not fit. Break after the last space on this row, if any,
			// keeping the space on this row and carrying the word to the next.
			sp := -1
			for k := len(cur) - 1; k >= 0; k-- {
				if cells[cur[k]].text == " " {
					sp = k
					break
				}
			}
			if sp >= 0 {
				carry := append([]int(nil), cur[sp+1:]...)
				lines = append(lines, cur[:sp+1])
				cur = carry
				curW = 0
				for _, k := range cur {
					curW += cells[k].width
				}
				continue
			}
			// No space to break at: hard-break this row.
			lines = append(lines, cur)
			cur = nil
			curW = 0
		}
	}
	if len(cur) > 0 || len(lines) == 0 {
		lines = append(lines, cur)
	}

	rows = make([]string, len(lines))
	rowOf := make([]int, len(cells))
	colOf := make([]int, len(cells))
	for r, line := range lines {
		var b textBuilder
		w := 0
		for _, k := range line {
			rowOf[k], colOf[k] = r, w
			b.WriteString(cells[k].text)
			w += cells[k].width
		}
		rows[r] = b.String()
	}
	if gi < len(cells) {
		return rows, rowOf[gi], colOf[gi]
	}
	// Cursor at the end: after the last grapheme on its row, wrapping onto a
	// new row if that row is full.
	last := len(rows) - 1
	endW := lipgloss.Width(rows[last])
	if endW >= usable {
		rows = append(rows, "")
		return rows, len(rows) - 1, 0
	}
	return rows, last, endW
}

// graphemesOf splits s into grapheme clusters (wide-rune-aware).
func graphemesOf(s string) []string {
	var out []string
	for len(s) > 0 {
		ge, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if ge == "" {
			break
		}
		out = append(out, ge)
		s = s[len(ge):]
	}
	return out
}

// cursorStyle is the cursor's reverse-video cell, matching textinput's own
// cursor (reverse video over the character under it).
var cursorStyle = lipgloss.NewStyle().Reverse(true)

// insertCursor draws the cursor at display column col in a row's text: the
// cell (or a trailing space) in reverse video when styled, or the row as is
// in plain rendering (as the rest of the plain UI has no cursor glyph).
func insertCursor(row string, col int, plain bool) string {
	if plain {
		return row
	}
	before, at, after := splitAtCol(row, col)
	if at == "" {
		at = " "
	}
	cell := cursorStyle.Render(at)
	if cell == at && os.Getenv("NO_COLOR") != "" {
		cell = "\x1b[7m" + at + "\x1b[0m" // reverse video is no colour
	}
	return before + cell + after
}

// withCaret is a prompt that fits on one row. Its own view draws no cursor
// when there are no colours.
func (m *model) withCaret(input *promptInput) string {
	if !m.plain || m.noCaret() || !input.Focused() {
		return input.View()
	}
	typed := []rune(input.Value())
	return insertCursor(input.View(), lipgloss.Width(input.Prompt+string(typed[:min(len(typed), input.Position())])), false)
}

// noCaret reports whether the prompt shows no cursor: the text is read out
// line by line, or it goes to no terminal. NO_COLOR alone keeps it.
func (m *model) noCaret() bool {
	return m.plain && (m.opts.ScreenReader != "" || os.Getenv("NO_COLOR") == "")
}

// splitAtCol splits row into the text before display column col, the grapheme
// at that column (or "" when col is past the end), and the rest.
func splitAtCol(row string, col int) (before, at, after string) {
	c := 0
	for i := 0; i < len(row); {
		ge, w := ansi.FirstGraphemeCluster(row[i:], ansi.GraphemeWidth)
		if ge == "" {
			break
		}
		if c >= col {
			return row[:i], ge, row[i+len(ge):]
		}
		c += w
		i += len(ge)
	}
	return row, "", ""
}

// promptRows puts the other lines of the prompt, wrapped, around the rows of
// the edited one, and keeps at most limit rows, with the cursor's among them.
// Only lines that can be among those are wrapped, so a key costs the same in a
// prompt of thousands of lines. The glyph is on the first row of the prompt.
func (m *model) promptRows(edited []string, cursorRow int, glyph string, limit int) []string {
	off := 0 // where a line begins in the prompt, in runes; only a selection needs it
	if m.vimSelecting() {
		for _, l := range m.pasteHead {
			off += utf8.RuneCountInString(l) + 1
		}
	}
	usable := m.input.Width
	if usable < 1 {
		usable = m.contentWidth() - 4 // the size is not known yet
	}
	wrap := func(line string, off int) []string {
		if m.vimSelecting() {
			line = strings.ReplaceAll(line, "\t", " ") // a cell for each character marked
		}
		rows, _, _ := wrapWithCursor(spacedTabs(line), 0, usable)
		if m.vimSelecting() {
			for i, row := range rows {
				rows[i] = m.vimPaint(row, off, line == "", -1)
				off += utf8.RuneCountInString(row)
			}
		}
		return rows
	}
	rows, top := edited, len(m.pasteHead) // top is the first line that is in rows
	for at := off; top > 0 && cursorRow < limit; {
		top--
		line := m.pasteHead[top]
		at -= utf8.RuneCountInString(line) + 1
		above := m.promptHits(wrap(line, at), top, line)
		if top == 0 {
			above[0] = glyph + above[0]
		}
		rows = append(above, rows...)
		cursorRow += len(above)
	}
	off += utf8.RuneCountInString(m.input.Value()) + 1
	for i, line := range m.pasteTail {
		if len(rows) >= cursorRow+limit {
			break
		}
		rows = append(rows, m.promptHits(wrap(line, off), len(m.pasteHead)+1+i, line)...)
		off += utf8.RuneCountInString(line) + 1
	}
	shown := windowRows(rows, cursorRow, limit)
	if top > 0 || &shown[0] != &rows[0] {
		shown[0] = "  " + shown[0] // renderInputFrame leaves the first row to the glyph
	}
	return shown
}

// windowRows returns the slice of rows of at most max rows that keeps
// cursorRow visible: the window starts at cursorRow when it is near the end,
// and is centred otherwise.
func windowRows(rows []string, cursorRow, max int) []string {
	if max < 1 {
		max = 1
	}
	if len(rows) <= max {
		return rows
	}
	start := cursorRow - max + 1
	if start < 0 {
		start = 0
	}
	if start+max > len(rows) {
		start = len(rows) - max
	}
	return rows[start : start+max]
}
