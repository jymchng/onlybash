package tui

// Text marked with the mouse in the conversation, and copied: after Claude
// Code's documentation of fullscreen rendering ("Use the mouse").

import (
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	clickAgain = 500 * time.Millisecond // a further click counts with the last one
	edgeStep   = 50 * time.Millisecond  // a line, while the mouse is held at the edge
)

// spot is a cell of the conversation: a line of displayLines and a column.
type spot struct{ line, col int }

func (a spot) before(b spot) bool { return a.line < b.line || a.line == b.line && a.col < b.col }

// selection is the marked text. It goes from from up to to, whose column is
// the first one behind it.
type selection struct {
	_        [0]func()
	click    clickState // on what cannot be marked
	on       bool       // something is marked
	dragging bool       // the button is down
	edging   bool       // the view goes on by itself
	told     bool       // which key the terminal's own selection takes
	from, to spot
	a, b     spot // what was clicked: from there it grows
	head     spot // the cell where it grows
	x, y     int  // the mouse
	clicks   int
	at       time.Time // of the last click
	lines    int       // of the conversation
	ends     [2]string // the marked text of its first and last line
}

// selectMouse takes the mouse over the conversation.
func (m *model) selectMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	s := m.sel
	switch {
	case m.overlay != nil:
		return nil, false
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		if msg.X >= m.width || msg.Y >= m.viewportHeight() {
			if s != nil {
				s.on = false
			}
			return nil, false
		}
		if s == nil {
			s = &selection{}
			m.sel = s
		}
		if !msg.Shift && m.clickEdge(msg.Y) {
			s.on = false
			return nil, true
		}
		lines := m.displayLines()
		at := m.spotAt(lines, msg.X, msg.Y)
		s.dragging, s.x, s.y = true, msg.X, msg.Y
		if msg.Shift && s.clicks > 0 {
			s.clicks = 1
			m.growTo(lines, at)
			return nil, true
		}
		if s.clicks < 3 && at == s.head && time.Since(s.at) < clickAgain {
			s.clicks++
		} else {
			s.clicks = 1
		}
		s.at, s.head, s.on = time.Now(), at, false
		s.a, s.b = m.unitAt(lines, at)
		if s.clicks > 1 {
			m.growTo(lines, at)
		}
		return nil, true
	case s == nil || !s.dragging:
		return nil, false
	case msg.Action == tea.MouseActionRelease:
		s.dragging = false
		if !s.on && s.clicks == 1 {
			return m.clickText(s.head), true
		}
		if set, err := config.LoadSettings(); !s.on || err == nil && turnedOff(set.CopyOnSelect) {
			return nil, true
		}
		return m.copySelected(), true
	case msg.Action == tea.MouseActionMotion:
		if s.x == msg.X && s.y == msg.Y {
			return nil, true
		}
		s.x, s.y = msg.X, msg.Y
		lines := m.displayLines()
		m.growTo(lines, m.spotAt(lines, msg.X, msg.Y))
		if s.edging || m.edge() == 0 {
			return nil, true
		}
		s.edging = true
		return edgeTick(), true
	}
	return nil, false
}

func edgeTick() tea.Cmd {
	return tea.Tick(edgeStep, func(time.Time) tea.Msg { return bgMsg((*model).edgeScroll) })
}

// edge is the way the view goes while the mouse is held where it is.
func (m *model) edge() int {
	switch s := m.sel; {
	case s.y <= 0 && m.scroll < m.maxScroll():
		return 1
	case s.y >= m.viewportHeight()-1 && m.scroll > 0:
		return -1
	}
	return 0
}

func (m *model) edgeScroll() tea.Cmd {
	s := m.sel
	by := 0
	if s.dragging {
		by = m.edge()
	}
	if s.edging = by != 0; !s.edging {
		return nil
	}
	m.scrollBy(by)
	lines := m.displayLines()
	m.growTo(lines, m.spotAt(lines, s.x, s.y))
	return tea.Batch(edgeTick(), m.maybeLoadEarlier())
}

// spotAt is the cell under the mouse.
func (m *model) spotAt(lines []string, x, y int) spot {
	start, end := viewRange(len(lines), m.viewportHeight(), m.scroll)
	at := spot{min(start+max(0, y), end-1), max(0, x)}
	if start+y >= end {
		at.col = m.contentWidth() // below the last line
	} else {
		at.col = m.slideColumn(lines[at.line], at.col)
	}
	return at
}

// viewRange is the part of n lines that a view of avail rows shows. Scroll 0
// pins to the bottom; scrolled up, the first line stops at the top.
func viewRange(n, avail, scroll int) (start, end int) {
	end = min(n, max(n-scroll, min(avail, n)))
	return max(0, end-avail), end
}

// growTo marks from what was clicked to a cell, by words or lines when that
// is what was clicked.
func (m *model) growTo(lines []string, at spot) {
	s := m.sel
	s.head = at
	from, to := m.unitAt(lines, at)
	if s.a.before(from) {
		from = s.a
	}
	if to.before(s.b) {
		to = s.b
	}
	s.from, s.to, s.on = from, to, true
	s.note(lines)
}

// note keeps what is marked at both ends, to find it again.
func (s *selection) note(lines []string) {
	s.lines, s.ends = len(lines), s.endsIn(lines, 0)
}

func (s *selection) endsIn(lines []string, by int) (ends [2]string) {
	for i, at := range []int{s.from.line + by, s.to.line + by} {
		if at < 0 || at >= len(lines) {
			return [2]string{"\x00"}
		}
		from, to := s.columns(at - by)
		ends[i] = cutCells(stripANSI(lines[at]), from, to)
	}
	return ends
}

// columns is the marked part of a line.
func (s *selection) columns(line int) (from, to int) {
	to = math.MaxInt
	if line == s.from.line {
		from = s.from.col
	}
	if line == s.to.line {
		to = s.to.col
	}
	return from, to
}

// keepSelection follows the marked text when lines came above it, and lets go
// of it when it is no longer there.
func (m *model) keepSelection() {
	s := m.sel
	if s == nil || !s.on {
		return
	}
	lines := m.displayLines()
	for _, by := range []int{0, len(lines) - s.lines} {
		if s.endsIn(lines, by) == s.ends {
			for _, at := range []*spot{&s.from, &s.to, &s.a, &s.b, &s.head} {
				at.line += by
			}
			s.lines = len(lines)
			return
		}
	}
	s.on, s.dragging = false, false
}

// unitAt is the cell, the word or the line at a spot, for one, two or three
// clicks.
func (m *model) unitAt(lines []string, at spot) (from, to spot) {
	plain := stripANSI(lines[at.line])
	cells := cellsIn(plain)
	i := len(cells)
	for i > 0 && cells[i-1].col > at.col {
		i--
	}
	wide := ansi.StringWidth(plain)
	if i == 0 || at.col >= wide { // behind the text
		from = spot{at.line, wide}
		to = from
	} else {
		from = spot{at.line, cells[i-1].col}
		to = spot{at.line, from.col + ansi.StringWidth(cells[i-1].text)}
	}
	if m.sel.clicks < 2 {
		return from, to
	}
	first := max(0, at.line-50)
	joins := m.joinsIn(lines, first, min(len(lines)-1, at.line+50))
	join := func(line int) lineJoin {
		if line -= first; line >= 0 && line < len(joins) {
			return joins[line]
		}
		return lineJoin{}
	}
	if m.sel.clicks > 2 {
		for from.col = 0; join(from.line).how != 0; from.line-- {
		}
		for join(to.line+1).how != 0 {
			to.line++
		}
		to.col = ansi.StringWidth(strings.TrimRight(stripANSI(lines[to.line]), " "))
		return from, to
	}
	if from == to || !wordCell(cells[i-1].text) {
		return from, to
	}
	// A word, a path or an address, also over the rows it is cut into.
	for from = wordStart(cells, i-1, at.line); join(from.line).how == cutJoin && from.col <= join(from.line).col; {
		above := cellsIn(strings.TrimRight(stripANSI(lines[from.line-1]), " "))
		if len(above) == 0 || !wordCell(above[len(above)-1].text) {
			break
		}
		from = wordStart(above, len(above)-1, from.line-1)
	}
	for to = wordEnd(cells, i-1, at.line); to.col >= ansi.StringWidth(strings.TrimRight(stripANSI(lines[to.line]), " ")); {
		j := join(to.line + 1)
		if j.how != cutJoin {
			break
		}
		below := cellsIn(stripANSI(lines[to.line+1]))
		k := 0
		for k < len(below) && below[k].col < j.col {
			k++
		}
		if k == len(below) || !wordCell(below[k].text) {
			break
		}
		to = wordEnd(below, k, to.line+1)
	}
	// What ends a sentence is not part of the word before it.
	for to.line > at.line || to.col > at.col+1 {
		cell := cutCells(stripANSI(lines[to.line]), to.col-1, to.col)
		if cell == "" || !strings.Contains(".:?", cell) {
			break
		}
		to.col--
	}
	return from, to
}

// cell is a character on the screen.
type cell struct {
	text string
	col  int
}

func cellsIn(plain string) []cell {
	var out []cell
	col := 0
	for _, g := range graphemesOf(plain) {
		out = append(out, cell{g, col})
		col += ansi.StringWidth(g)
	}
	return out
}

func wordCell(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(`_-./\:~@%+=?&#$`, r)
}

func wordStart(cells []cell, i, line int) spot {
	for i > 0 && wordCell(cells[i-1].text) {
		i--
	}
	return spot{line, cells[i].col}
}

func wordEnd(cells []cell, i, line int) spot {
	for i+1 < len(cells) && wordCell(cells[i+1].text) {
		i++
	}
	return spot{line, cells[i].col + ansi.StringWidth(cells[i].text)}
}

// cutCells is the text in the columns from up to to of a line without colours.
func cutCells(plain string, from, to int) string {
	if from <= 0 && to >= len(plain) {
		return plain
	}
	var b strings.Builder
	for _, c := range cellsIn(plain) {
		if c.col >= from && c.col < to {
			b.WriteString(c.text)
		}
	}
	return b.String()
}

// highlightSelection shows what is marked in the lines on the screen.
func (m *model) highlightSelection(shown []string, start int) []string {
	s := m.sel
	if s == nil || !s.on || s.to.line < start || s.from.line >= start+len(shown) {
		return shown
	}
	out := append([]string(nil), shown...)
	for i := max(0, s.from.line-start); i < len(out) && start+i <= s.to.line; i++ {
		from, to := s.columns(start + i)
		if mid := cutCells(stripANSI(out[i]), from, to); mid != "" {
			out[i] = ansi.Truncate(out[i], from, "") + "\x1b[0m\x1b[7m" + mid + "\x1b[0m" + ansi.TruncateLeft(out[i], from+ansi.StringWidth(mid), "")
		}
	}
	return out
}

// lineJoin says how a line goes on from the one before: how is 0 when it does
// not, and col is where its text starts, 0 for unknown.
type lineJoin struct {
	how rune
	col int
}

// joinsIn tells which of the lines first to last were only wrapped. Those
// lines are laid out once more with a mark at each break.
func (m *model) joinsIn(lines []string, first, last int) []lineJoin {
	c := m.copied()
	c.rc, c.joins = nil, true
	at := first // where the first line is in what is laid out again
	if m.transcript != nil {
		t := *m.transcript
		c.transcript = &t
	} else if rc := m.rc; m.viewKey == "" && !m.focused() && rc != nil && rc.flatValid && len(rc.flatStart) == len(m.history) && len(m.history) > 0 {
		// Only the entries that are asked for, in a long conversation.
		from, to := 0, len(m.history)
		for from+1 < to && rc.flatStart[from+1] <= first {
			from++
		}
		for to-1 > from && rc.flatStart[to-1] > last {
			to--
		}
		c.history = m.history[from:to]
		at -= rc.flatStart[from]
	}
	marked := c.displayLines()
	out := make([]lineJoin, last-first+1)
	// The blank line before the first entry lacks where others came before it.
	for _, at := range []int{at, at - 1} {
		same := true
		for i := range out {
			out[i] = lineJoin{}
			k := at + i
			if k < 0 || k >= len(marked) {
				same = same && lines[first+i] == ""
				continue
			}
			row := stripANSI(marked[k])
			n := strings.IndexAny(row, joinMarks)
			if n >= 0 {
				out[i] = lineJoin{rune(row[n]), ansi.StringWidth(row[:n])}
				if n+1 < len(row) && row[n] == codeEdge && strings.IndexByte(joinMarks, row[n+1]) > 0 {
					out[i].how = rune(row[n+1]) // code that was wrapped
				}
				if out[i].how == codeEdge {
					out[i].how = 0
				}
				row = strings.Map(func(r rune) rune {
					if strings.ContainsRune(joinMarks, r) {
						return -1
					}
					return r
				}, row)
			}
			if row != stripANSI(lines[first+i]) {
				out[i], same = lineJoin{}, false
			}
		}
		if same {
			break
		}
	}
	return out
}

// margin is how many columns of a line are not text: its glyph, or the space
// under the one of its block.
func margin(lines []string, i int) int {
	plain := stripANSI(lines[i])
	blank := len(plain) - len(strings.TrimLeft(plain, " "))
	for n := i; n >= 0; n-- {
		l := stripANSI(lines[n])
		wide := 0
		if rest := strings.TrimLeft(l, " "); strings.HasPrefix(rest, "⎿") {
			rest = strings.TrimPrefix(rest, "⎿")
			wide = strings.Index(l, "⎿") + 1 + len(rest) - len(strings.TrimLeft(rest, " "))
		} else if startsBlockOpener(l) || strings.HasPrefix(l, "! ") {
			wide = len(answerIndent)
		}
		if wide > 0 && n == i {
			return wide
		} else if wide > 0 {
			return min(wide, blank)
		}
	}
	return 0
}

// selectedText is what is marked as it was said: without colours, glyphs and
// margins, and wrapped lines in one.
func (m *model) selectedText() string {
	s := m.sel
	lines := m.displayLines()
	last := min(s.to.line, len(lines)-1)
	joins := m.joinsIn(lines, s.from.line, last)
	var b strings.Builder
	for i := s.from.line; i <= last; i++ {
		j := joins[i-s.from.line]
		from, to := s.columns(i)
		if j.col == 0 {
			j.col = margin(lines, i)
		}
		from = max(from, j.col)
		if i > s.from.line {
			switch j.how {
			case 0:
				b.WriteByte('\n')
			case gapJoin:
				b.WriteByte(' ')
			}
		}
		text := cutCells(stripANSI(lines[i]), from, to)
		for j.how == 0 && strings.HasPrefix(text, "▎ ") { // a quote's bar
			text = strings.TrimPrefix(text, "▎ ")
		}
		b.WriteString(strings.TrimRight(text, " "))
	}
	return strings.Trim(b.String(), "\n")
}

// Copies run beside the program; the last one asked for is the one that counts.
var (
	copying sync.Mutex
	copies  atomic.Int64
)

// copySelected copies what is marked and says so, the first time with the key
// for the terminal's own selection.
func (m *model) copySelected() tea.Cmd {
	text := m.selectedText()
	if strings.TrimSpace(text) == "" {
		return nil
	}
	how := ""
	if !m.sel.told {
		m.sel.told = true
		how = i18n.F(" · the terminal's own selection: hold %s", nativeKey(os.Getenv))
	}
	mine := copies.Add(1)
	return func() tea.Msg {
		copying.Lock()
		defer copying.Unlock()
		if copies.Load() != mine {
			return nil // more was marked since: two clicks, then three
		}
		via := copyToClipboard(text)
		return bgMsg(func(m *model) tea.Cmd {
			m.say(i18n.N(utf8.RuneCountInString(text), "Copied %d character%s%s", "Copied %d characters%s%s", via, how))
			return tea.Tick(time.Until(m.toastUntil), func(time.Time) tea.Msg { return exitDisarmMsg{} })
		})
	}
}

// nativeKey is the key that leaves the mouse to the terminal. Behind tmux or
// SSH it is not known which one that is.
func nativeKey(env func(string) string) string {
	switch {
	case env("TMUX") != "" || env("SSH_CONNECTION") != "":
		return "shift (iTerm2 option, Terminal.app fn)"
	case env("TERM_PROGRAM") == "Apple_Terminal":
		return "fn"
	case env("TERM_PROGRAM") == "iTerm.app":
		return "option"
	}
	return "shift"
}

// selectionKey takes the keys that copy the marked text or change what is
// marked. The others go on, and most of them let go of it.
func (m *model) selectionKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := m.sel
	if s == nil || !s.on || m.overlay != nil {
		return nil, false
	}
	lines := m.displayLines()
	at := s.head
	if s.clicks > 1 { // from here on the end of the word or line moves
		at = spot{s.to.line, s.to.col - 1}
	}
	at.line = min(at.line, len(lines)-1)
	row := func(line int) (cells []cell, end int) {
		cells = cellsIn(stripANSI(lines[line]))
		if len(cells) > 0 {
			end = cells[len(cells)-1].col
		}
		return cells, end
	}
	cells, end := row(at.line)
	switch msg.String() {
	case "ctrl+c":
		cmd := m.copySelected()
		s.on = false
		return cmd, true
	case "shift+left":
		i := len(cells)
		for i > 0 && cells[i-1].col >= at.col {
			i--
		}
		if i > 0 {
			at.col = cells[i-1].col
		} else if at.line > 0 {
			at.line--
			_, at.col = row(at.line)
		}
	case "shift+right":
		if at.col < end {
			for _, c := range cells {
				if c.col > at.col {
					at.col = c.col
					break
				}
			}
		} else if at.line < len(lines)-1 {
			at = spot{at.line + 1, 0}
			if j := m.joinsIn(lines, at.line, at.line)[0]; j.how != 0 {
				at.col = j.col
			} else {
				at.col = margin(lines, at.line)
			}
		}
	case "shift+up":
		at.line = max(0, at.line-1)
	case "shift+down":
		at.line = min(len(lines)-1, at.line+1)
	case "shift+home":
		at.col = margin(lines, at.line)
	case "shift+end":
		at.col = end
	case "esc", "pgup", "pgdown", "ctrl+pgup", "ctrl+pgdown", "ctrl+home", "ctrl+end", "ctrl+shift+up", "ctrl+shift+down", "alt+up", "alt+down", "alt+left", "alt+right":
		return nil, false
	default:
		s.on = false
		return nil, false
	}
	if s.clicks > 1 {
		s.clicks, s.a, s.b = 1, s.from, s.from
	}
	m.growTo(lines, at)
	if start, stop := viewRange(len(lines), m.viewportHeight(), m.scroll); at.line < start {
		m.scrollBy(start - at.line)
	} else if at.line >= stop-1 {
		m.scrollBy(stop - 2 - at.line)
	}
	return nil, true
}

// mouseOptions is how much of the mouse the program asks the terminal for. Bubble
// Tea has one filter, the last one: this one does what the one in Run does too.
func mouseOptions(keysIn *escapeReader) []tea.ProgramOption {
	if envvar.Truthy(envvar.DisableMouse) {
		return nil
	}
	return []tea.ProgramOption{tea.WithMouseCellMotion(), tea.WithFilter(func(t tea.Model, msg tea.Msg) tea.Msg {
		// A move that changes nothing draws nothing.
		if move, ok := msg.(tea.MouseMsg); ok && move.Action == tea.MouseActionMotion {
			if m, ok := t.(model); ok && (m.sel == nil || !m.sel.dragging || m.sel.x == move.X && m.sel.y == move.Y) {
				return nil
			}
		}
		return keysIn.typed(t, msg)
	})}
}
