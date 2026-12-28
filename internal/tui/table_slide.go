package tui

// Tables that go sideways. A table that would have to break its cells into
// very narrow columns keeps its width instead, and the mouse moves it: after
// Claude Code's changelog (2.1.354), for tables only. In the conversation's
// lines such a table is as wide as it is, so that marking, copying and searching
// have the whole cells; only what is drawn is cut to the window (slideLines).
// The first column stays, and a sign at an edge says that there is more.

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/envvar"
)

const (
	// slideBit in a width lets tables be wider than it.
	slideBit = 1 << 29
	// widthBits are all that a width can have besides the cells.
	widthBits = joinBit | slideBit

	slideLeast   = 12 // a cell with fewer columns than that makes the table slide
	slideMost    = 40 // the widest column of one that does, but for a long word
	slideColumns = 3  // a table with fewer is made to fit
	slideStep    = 8  // cells for a turn of the wheel

	slideOpen = "\x1b[>" // begins the mark of a line; it never reaches the terminal
)

// slides reports whether tables may go sideways: in the conversation on the
// screen, where the mouse can move them. A screen reader has the cells wrapped;
// so has the transcript view, which takes the bit away.
func (m *model) slides() bool {
	return !m.plain && !m.opts.Plain && m.opts.ScreenReader == "" &&
		!envvar.Truthy(envvar.DisableMouse) && !envvar.Falsy(envvar.HorizontalScroll)
}

// slideRow is what a line of such a table says of it: the columns that stay,
// its whole width, and which table it is.
type slideRow struct {
	stay, wide int
	table      uint32
}

func (r slideRow) mark() string {
	return fmt.Sprintf("%s%d;%d;%dy", slideOpen, r.stay, r.wide, r.table)
}

// slideIn reads the mark of a line, and returns the line without it.
func slideIn(line string) (r slideRow, bare string, ok bool) {
	at := strings.Index(line, slideOpen)
	if at < 0 {
		return r, line, false
	}
	text, after, _ := strings.Cut(line[at+len(slideOpen):], "y")
	f := strings.Split(text, ";")
	if len(f) != 3 {
		return r, line, false
	}
	r.stay, _ = strconv.Atoi(f[0])
	r.wide, _ = strconv.Atoi(f[1])
	id, _ := strconv.ParseUint(f[2], 10, 32)
	r.table = uint32(id)
	return r, line[:at] + after, true
}

// most is how far the table can go in a window of width cells.
func (r slideRow) most(width int) int { return max(0, r.wide-width) }

// slid is how far the table of a line has gone.
func (m *model) slid(r slideRow) int {
	if m.sel == nil {
		return 0
	}
	return min(m.sel.click.slid[r.table], r.most(m.contentWidth()))
}

// slideLines cuts the lines of wide tables to the window. shown are lines as
// they are to be drawn, perhaps with something marked in them.
func (m *model) slideLines(lines, shown []string) []string {
	var out []string
	for i := range lines {
		r, _, ok := slideIn(lines[i])
		if !ok {
			continue
		}
		if out == nil {
			out = append(out, shown...)
		}
		_, bare, _ := slideIn(shown[i])
		out[i] = slideCut(bare, r, m.slid(r), m.contentWidth(), m.styles)
	}
	if out == nil {
		return shown
	}
	return out
}

// slideCut is a line that has gone by cells to the left, in width cells.
func slideCut(line string, r slideRow, by, width int, st *styles) string {
	most := r.most(width)
	if most == 0 {
		return line
	}
	from, to := r.stay+by, by+width
	left, right := "", ""
	if by > 0 {
		left = st.accent.Render("‹")
		from++
	}
	if by < most {
		right = st.accent.Render("›")
		to--
	}
	return cellsBetween(line, 0, r.stay) + left + cellsBetween(line, from, to) + right
}

// cellsBetween is the part of a line between two columns, exactly as wide: half of
// a wide character is a blank.
func cellsBetween(line string, from, to int) string {
	if to <= from {
		return ""
	}
	lead := ""
	for from < to && ansi.StringWidth(ansi.Truncate(line, from, "")) < from && ansi.StringWidth(line) > from {
		lead += " " // its other half stands before from
		from++
	}
	part := lead + ansi.Cut(line, from, to)
	return part + blanks(to-from+len(lead)-ansi.StringWidth(part))
}

// slideColumn is the column of a line that is at x on the screen.
func (m *model) slideColumn(line string, x int) int {
	if r, _, ok := slideIn(line); ok && x >= r.stay {
		return x + m.slid(r)
	}
	return x
}

// slideWheel moves the table under the mouse: the wheel sideways, or with
// Shift. It is false when there is none.
func (m *model) slideWheel(msg tea.MouseMsg) bool {
	by := 0
	switch {
	case msg.Button == tea.MouseButtonWheelLeft, msg.Shift && msg.Button == tea.MouseButtonWheelUp:
		by = -slideStep
	case msg.Button == tea.MouseButtonWheelRight, msg.Shift && msg.Button == tea.MouseButtonWheelDown:
		by = slideStep
	}
	if by == 0 || m.overlay != nil || msg.Y < 0 || msg.Y >= m.viewportHeight() {
		return false
	}
	lines := m.displayLines()
	start, end := viewRange(len(lines), m.viewportHeight(), m.scroll)
	if start+msg.Y >= end {
		return false
	}
	r, _, ok := slideIn(lines[start+msg.Y])
	if !ok {
		return false
	}
	c := m.clicked()
	if c.slid == nil {
		c.slid = map[uint32]int{}
	}
	c.slid[r.table] = max(0, min(m.slid(r)+by, r.most(m.contentWidth())))
	return true
}

// slide lets the table keep its width when fit left a cell too few columns, or
// found no room at all. It reports whether the table goes sideways.
func (t *mdTable) slide() bool {
	if !t.slides || len(t.head) < slideColumns || t.width < 3*slideLeast {
		return false
	}
	narrow := t.cols == nil
	for i, w := range t.cols {
		narrow = narrow || w < min(slideLeast, t.wide[i])
	}
	if !narrow {
		return false
	}
	t.cols, t.wrapped = make([]int, len(t.head)), false
	all := 1
	for i, w := range t.wide {
		most := max(slideMost, t.least[i])
		if i == 0 { // it stays, and must leave room for the others
			most = max(slideLeast, t.width/3)
		}
		t.cols[i] = min(w, most)
		t.wrapped = t.wrapped || t.cols[i] < w
		all += t.cols[i] + 3
	}
	h := fnv.New32a()
	for _, s := range t.head {
		_, _ = h.Write([]byte(s + "\x00"))
	}
	before := len(answerIndent) + cellsOf(stripANSI(t.bars))
	t.mark = slideRow{before + t.cols[0] + 4, before + all, h.Sum32()}.mark()
	return true
}
