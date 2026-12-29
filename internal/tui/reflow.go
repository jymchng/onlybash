package tui

// The conversation is kept as it was said and laid out for the window's
// width when it is drawn (card #252): a history entry holds whole lines, and
// layoutText breaks them. A new width lays out what is on the screen at once
// and the rest in pieces (resizeConversation).

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	// flowWidth is the width history entries are written for: none of their
	// lines is broken.
	flowWidth = 1 << 20
	// clipMark starts a line that is a one-line preview: it is cut with a
	// "…" where the others wrap.
	clipMark = "\x1f"
	// sideMark stands in a line between a picture's row and the text beside
	// it. The texts go under the picture where both do not fit.
	sideMark = "\x1e"
	// previewCells is the most a history entry keeps of a preview or of a
	// line of output.
	previewCells = 400
	// joinBit in a width asks for a mark where a wrapped row's text starts,
	// for a selection: gapJoin when it broke at a space, else cutJoin.
	joinBit   = 1 << 30
	gapJoin   = '\x1c'
	cutJoin   = '\x1d'
	codeEdge  = '\x1a' // where the text of a line of code starts
	joinMarks = "\x1a\x1c\x1d"
)

// clipLine marks a rendered line as a one-line preview.
func clipLine(line string) string { return clipMark + line }

// textWidth is the widest line of a text, in cells.
func textWidth(text string) int {
	w := 0
	for len(text) > 0 {
		line, rest, _ := strings.Cut(text, "\n")
		if len(line) > w { // a cell takes a byte at least
			w = max(w, ansi.StringWidth(line))
		}
		text = rest
	}
	return w
}

// layoutText breaks text's lines at width, at spaces where it can. The rows
// of a line hang under its text, past a row marker. What fits stays as it is.
func layoutText(text string, width int) string {
	text = settled(text)
	if width <= 0 || !strings.ContainsAny(text, clipMark+sideMark+mdMark) && textWidth(text) <= width&^widthBits {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines)+len(lines)/2)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.HasSuffix(line, mdMark) {
			var n int
			out, n = appendMarkdown(out, lines[i:], width)
			i += n - 1
			continue
		}
		if rest, ok := strings.CutPrefix(line, clipMark); ok {
			out = append(out, clipTo(rest, width&^widthBits))
			continue
		}
		if strings.Contains(line, sideMark) {
			n := i + 1
			for n < len(lines) && strings.Contains(lines[n], sideMark) {
				n++
			}
			out = appendBeside(out, lines[i:n], width&^widthBits)
			i = n - 1
			continue
		}
		if style := bandStyle(line); style != "" && strings.HasPrefix(stripANSI(line), promptMark) {
			n := i + 1
			for n < len(lines) && bandStyle(lines[n]) != "" && !strings.HasPrefix(stripANSI(lines[n]), promptMark) {
				n++
			}
			out = appendBand(out, lines[i:n], style, width)
			i = n - 1
			continue
		}
		out = appendFolded(out, line, width)
	}
	return strings.Join(out, "\n")
}

// appendBeside lays out a picture with texts beside it (sideMark), or, where
// they do not fit there, under it.
func appendBeside(dst, lines []string, width int) []string {
	const gap = 3
	left, right := make([]string, len(lines)), make([]string, len(lines))
	leftWide, rightWide := 0, 0
	for i, l := range lines {
		left[i], right[i], _ = strings.Cut(l, sideMark)
		leftWide, rightWide = max(leftWide, ansi.StringWidth(left[i])), max(rightWide, ansi.StringWidth(right[i]))
	}
	if leftWide+gap+rightWide <= width {
		for i, l := range left {
			if right[i] != "" {
				l += strings.Repeat(" ", leftWide-ansi.StringWidth(l)+gap) + right[i]
			}
			dst = append(dst, l)
		}
		return dst
	}
	indent := ""
	for i, l := range left {
		plain := stripANSI(l)
		if strings.TrimSpace(plain) == "" {
			continue
		}
		if i == 0 {
			indent = plain[:len(plain)-len(strings.TrimLeft(plain, " "))]
		}
		if leftWide > width { // the squares move together
			l = indent + strings.ReplaceAll(l, " ", "")
		}
		if strings.Contains(l, "\x1b") {
			l += "\x1b[0m"
		}
		dst = append(dst, clipTo(l, width))
	}
	dst = append(dst, "")
	for _, r := range right {
		if stripANSI(r) == "" {
			dst = append(dst, "")
			continue
		}
		dst = appendFolded(dst, indent+r, width)
	}
	for dst[len(dst)-1] == "" {
		dst = dst[:len(dst)-1]
	}
	return dst
}

// clipTo cuts a one-line preview to width with a "…"; the bracket that
// closes a call's arguments stays.
func clipTo(line string, width int) string {
	if ansi.StringWidth(line) <= width {
		return line
	}
	tail := "…"
	if width > 2 && strings.HasSuffix(stripANSI(line), ")") {
		tail = "…)"
	}
	return ansi.Truncate(line, width, tail)
}

// hangOf is the column the further rows of a line start at.
func hangOf(line string, width int) int {
	plain := stripANSI(line)
	n := len(plain) - len(strings.TrimLeft(plain, " "))
	mark, size := utf8.DecodeRuneInString(plain[n:])
	if mark == '⎿' || n == 0 && mark >= utf8.RuneSelf && !unicode.IsLetter(mark) {
		rest := plain[n+size:]
		n += 1 + len(rest) - len(strings.TrimLeft(rest, " "))
	}
	if n = max(n, len(answerIndent)); n > width/2 {
		n = min(len(answerIndent), width-2) // a character may have two cells
	}
	return max(0, n)
}

// appendFolded appends line's rows to dst. Colours go on across rows, each
// of which starts and ends with its own.
func appendFolded(dst []string, line string, width int) []string {
	joins := width&joinBit != 0
	width &^= widthBits
	if len(line) <= width || ansi.StringWidth(line) <= width {
		return append(dst, line)
	}
	hang := hangOf(line, width)
	var (
		row    textBuilder // the row being filled
		cells  int         // its width
		style  string      // the colours in effect
		full   bool        // it ended at a space that did not fit
		inGap  bool        // the last cell was a space to break at
		gap    int         // where that run of spaces starts in row, 0 for none
		gapEnd int         // and ends
		before string      // the colours at gap
		after  string      // and at gapEnd
		wide   int         // cells up to gapEnd
	)
	end := func(text, style string) {
		text = strings.TrimRight(text, " ")
		if style != "" {
			text += "\x1b[0m"
		}
		dst = append(dst, text)
	}
	start := func(style, text string, w int, join string) {
		row.Reset()
		row.WriteString(strings.Repeat(" ", hang))
		if joins {
			row.WriteString(join)
		}
		row.WriteString(style)
		row.WriteString(text)
		cells, full, inGap, gap = hang+w, false, false, 0
	}
	state := byte(ansi.NormalState)
	for len(line) > 0 {
		seq, w, n, next := ansi.DecodeSequence(line, state, nil)
		line, state = line[n:], next
		if w == 0 {
			if isSGR(seq) {
				if seq == "\x1b[m" || seq == "\x1b[0m" {
					style = ""
				} else {
					style += seq
				}
			} else if r, _ := utf8.DecodeRuneInString(seq); unicode.Is(unicode.M, r) {
				// An accent on the space before it: no place to break at.
				if inGap {
					inGap, gap = false, 0
				}
				if full {
					start(style, " ", 1, string(cutJoin))
				}
			}
			if !full {
				row.WriteString(seq)
				if inGap {
					gapEnd, after = row.Len(), style
				}
			}
			continue
		}
		if seq == " " {
			if full {
				continue
			}
			if cells+w > width {
				end(row.String(), style)
				full = true
				continue
			}
			if !inGap && cells >= hang && cells > 0 {
				gap, before, inGap = row.Len(), style, true
			}
			row.WriteString(seq)
			cells += w
			if inGap {
				gapEnd, after, wide = row.Len(), style, cells
			}
			continue
		}
		if full {
			start(style, "", 0, string(gapJoin))
		} else if cells+w > width && cells > hang {
			if gap > 0 {
				text := row.String()
				end(text[:gap], before)
				start(after, text[gapEnd:], cells-wide, string(gapJoin))
			}
			if cells+w > width && cells > hang {
				end(row.String(), style)
				start(style, "", 0, string(cutJoin))
			}
		}
		inGap = false
		row.WriteString(seq)
		cells += w
	}
	if !full {
		dst = append(dst, row.String())
	}
	return dst
}

func isSGR(seq string) bool {
	return strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m")
}

// promptMark starts a prompt's first row.
const promptMark = "❯ "

// bandStyle is the colour sequence of a line of a prompt's band, "" for
// other lines: the last one that sets a background.
func bandStyle(line string) string {
	for {
		i := strings.LastIndex(line, "\x1b[")
		if i < 0 {
			return ""
		}
		if n := strings.IndexByte(line[i:], 'm'); n > 0 && hasBackground(line[i+2:i+n]) {
			return line[i : i+n+1]
		}
		line = line[:i]
	}
}

func hasBackground(params string) bool {
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		switch p := ps[i]; {
		case p == "48", len(p) == 2 && p[0] == '4' && p[1] <= '7', len(p) == 3 && p[:2] == "10":
			return true
		case p == "38" && i+1 < len(ps) && ps[i+1] == "5":
			i += 2
		case p == "38":
			i += 4
		}
	}
	return false
}

// appendBand lays out a prompt: its rows are padded to the widest.
func appendBand(dst, lines []string, style string, width int) []string {
	mark := lines[0][:strings.Index(lines[0], promptMark)+len(promptMark)]
	if strings.Contains(mark, "\x1b") {
		mark += "\x1b[0m"
	}
	var rows []string
	for _, l := range lines {
		rows = appendFolded(rows, strings.TrimRight(stripANSI(l), " "), width)
	}
	w := 0
	for _, r := range rows {
		w = max(w, ansi.StringWidth(r)+1)
	}
	w = min(w, width&^widthBits)
	for i, r := range rows {
		pad := strings.Repeat(" ", max(0, w-ansi.StringWidth(r)))
		if i == 0 {
			dst = append(dst, mark+style+strings.TrimPrefix(r, promptMark)+pad+"\x1b[0m")
		} else {
			dst = append(dst, style+r+pad+"\x1b[0m")
		}
	}
	return dst
}

// userTurn is a prompt laid out for the window, for what is not history.
func (m *model) userTurn(text string) string {
	return layoutText(RenderUserTurn(&m.opts, wrapPrompt(text, flowWidth)), m.flowCells())
}

// reflowMsg lays out the next piece of a conversation after a resize.
type reflowMsg struct{}

const (
	// reflowEntries and reflowBytes bound one piece.
	reflowEntries = 250
	reflowBytes   = 256 << 10
)

// shown is the model whose conversation is on the screen: m, or the replay
// of the viewed agent.
//
//go:noinline
func (m *model) shown() *model {
	if m.viewKey != "" && m.view != nil && m.view.replay != nil {
		return m.view.replay.view(m)
	}
	if f := m.focusModel(); f != nil {
		return f
	}
	return m
}

// place is what stands at the top of a scrolled-up view: a history entry and
// the characters of it above the view, which stay when a new width moves the
// line breaks.
type place struct{ entry, ink int }

// topPlace finds the view's place; ok is false when the view follows the end.
func (m *model) topPlace() (p place, ok bool) {
	if m.scroll == 0 {
		return p, false
	}
	lines := m.displayLines()
	rc := m.shown().rc
	if rc == nil || !rc.flatValid || len(rc.flatStart) == 0 {
		return p, false
	}
	top := max(0, len(lines)-m.scroll-m.viewportHeight())
	for p.entry < len(rc.flatStart)-1 && rc.flatStart[p.entry+1] <= top {
		p.entry++
	}
	for i := rc.flatStart[p.entry]; i < top; i++ {
		p.ink += inkOf(lines[i])
	}
	return p, true
}

// scrollToPlace puts p at the top of the view again.
func (m *model) scrollToPlace(p place) {
	lines := m.displayLines()
	rc := m.shown().rc
	if rc == nil || !rc.flatValid || p.entry >= len(rc.flatStart) {
		return
	}
	top := rc.flatStart[p.entry]
	for n := p.ink; top < len(lines); top++ {
		if n -= inkOf(lines[top]); n < 0 {
			break
		}
	}
	m.scroll = max(1, min(len(lines)-m.viewportHeight()-top, m.maxScroll()))
}

// resizeConversation takes the window's new size. The part of the
// conversation on the screen is laid out at once; the rest follows.
func (m *model) resizeConversation(width, height int) tea.Cmd {
	p, held := m.topPlace()
	changed := m.width != width
	m.width, m.height = width, height
	if sm := m.shown(); changed && sm.rc != nil && len(sm.rc.entries) > 0 {
		sm.rc.width, sm.rc.behind = sm.flowCells(), true
		sm.rc.layoutScreen(p.entry, held, height)
	}
	if rc := m.rc; changed && rc != nil && rc != m.shown().rc && len(rc.entries) > 0 {
		// The main conversation, behind the viewed agent's.
		rc.width, rc.behind = m.flowCells(), true
		rc.layoutScreen(0, false, height)
	}
	if held {
		m.scrollToPlace(p)
	}
	return tea.Batch(m.reflowRest(), m.layoutBig())
}

// behindCache is a cache that still has entries to lay out: first the one on
// the screen, then the one behind it.
func (m *model) behindCache() *renderCache {
	for _, rc := range m.caches() {
		if rc != nil && rc.behind {
			return rc
		}
	}
	return nil
}

func (m *model) caches() []*renderCache {
	caches := []*renderCache{m.shown().rc, m.rc}
	if m.view != nil && m.view.replay != nil {
		caches = append(caches, m.view.replay.m.rc)
	}
	return caches
}

// reflowRest asks for the next piece while there is one.
func (m *model) reflowRest() tea.Cmd {
	if m.behindCache() == nil {
		return nil
	}
	return func() tea.Msg { return reflowMsg{} }
}

// reflowNext lays out one more piece, the newest entries first.
func (m *model) reflowNext() tea.Cmd {
	rc := m.behindCache()
	if rc == nil {
		return nil
	}
	p, held := m.topPlace()
	rc.layoutPiece()
	if held {
		m.scrollToPlace(p)
	}
	return m.reflowRest()
}

// layoutScreen lays out what the screen can show: two screens of lines from
// entry from on, or the last ones when the view follows the end.
func (rc *renderCache) layoutScreen(from int, down bool, height int) {
	n := len(rc.entries)
	i, step := n-1, -1
	if down {
		i, step = max(0, from-1), 1
	}
	for lines := 0; i >= 0 && i < n && lines < 2*max(height, 1); i += step {
		rc.layout(i)
		if i >= from || !down {
			lines += len(rc.entries[i].lines)
		}
	}
	rc.next = n - 1
}

// layoutPiece lays out the next entries, from rc.next towards the first.
func (rc *renderCache) layoutPiece() {
	count, size := 0, 0
	for rc.next = min(rc.next, len(rc.entries)-1); rc.next >= 0 && count < reflowEntries && size < reflowBytes; rc.next-- {
		if rc.layout(rc.next) {
			count++
			size += len(rc.entries[rc.next].raw)
		}
	}
	rc.behind = rc.next >= 0
}

// layout brings entry i to the cache's width and reports whether that took
// any work.
func (rc *renderCache) layout(i int) bool {
	ce := &rc.entries[i]
	if ce.width == rc.width {
		return false
	}
	if ce.dynamic {
		ce.width = 0 // drawn again with the next frame
	} else {
		fits := ce.wide <= min(ce.width&^widthBits, rc.width&^widthBits)
		if !fits && rc.behind && ce.waits() {
			return false // layoutBig
		}
		ce.width = rc.width
		if fits {
			return false
		}
		ce.spaced = spaceBlocks(layoutText(ce.raw, rc.width))
		ce.fillFlags()
	}
	rc.touched = min(rc.touched, i)
	rc.laid++
	return true
}

// wideOf is the width from which on an entry is drawn as it is.
func wideOf(raw string) int {
	if strings.ContainsAny(raw, clipMark+sideMark+mdMark) {
		return math.MaxInt // the mark has to go in any case, and a table may fit now
	}
	return textWidth(raw)
}

// cellsOf is a word's width.
func cellsOf(word string) int {
	for i := 0; i < len(word); i++ {
		if word[i] >= 0x80 || word[i] < 0x20 {
			return ansi.StringWidth(word)
		}
	}
	return len(word)
}

// cutWord is how many bytes of word fill width cells, at least one
// character's.
func cutWord(word string, width int) int {
	n := 0
	for used := 0; n < len(word); {
		_, w, size, _ := ansi.DecodeSequence(word[n:], ansi.NormalState, nil)
		if n > 0 && used+w > width {
			break
		}
		n, used = n+size, used+w
	}
	return n
}

// wrapBottom lays out what stands below the conversation: panels and notes
// wrap too, and the clickable spans move with them. Where the window is too
// short for that, their lines are cut.
func (m *model) wrapBottom(text string, spans []footerSpan) (string, []footerSpan) {
	width := m.contentWidth()
	if textWidth(text) <= width {
		return text, spans
	}
	lay := layoutText
	if rowsOf(text, width) >= m.height {
		lay = clipTo
	}
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines)) // the row each line starts at now
	row := 0
	for i, line := range lines {
		starts[i] = row
		lines[i] = lay(line, width)
		row += 1 + strings.Count(lines[i], "\n")
	}
	spans = slices.Clone(spans)
	for i := range spans {
		if l := spans[i].Line; l >= 0 && l < len(starts) {
			spans[i].Line = starts[l]
		}
	}
	return strings.Join(lines, "\n"), spans
}
