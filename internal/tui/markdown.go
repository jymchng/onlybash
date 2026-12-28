package tui

// Answers are drawn as Markdown (card #424).
//
// The conversation keeps an answer as the model wrote it, each line ending in
// mdMark; mdLayout draws it for the window's width, in history through
// layoutText and while it streams through withTail. It works line by line: a
// line that is done is never drawn again, and what later text can still change
// (an open "**", a table's header) is drawn afresh with each frame until it is
// decided. Both ways give the same lines, however the text was cut.
//
// Nothing of the model's text reaches the screen but through mdInline.next and
// mdInline.text, which leave control characters and escape sequences out.

import (
	"math"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const (
	// mdMark ends the lines of an answer in the history.
	mdMark = "\x1d"
	// mdReach is how far a mark looks for the one that closes it, in bytes.
	// It bounds what a frame draws again.
	mdReach = 1000
	// mdLine is the longest line that can be a table's header or a rule.
	mdLine = 4096
)

// mdUnsafe takes out what the history gives a meaning of its own.
//
//go:noinline
func mdUnsafe(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, mdMark, ""), "\x00", "")
}

// markdownEntry is an answer for the history.
func markdownEntry(o *Options, text string, width int) string {
	text = hungAnswer(o, strings.TrimRight(mdUnsafe(text), " \t\r\n"), mdMark+"\n")
	if width < flowWidth {
		return layoutText(text, width)
	}
	return text
}

// hungAnswer puts the mark and the indent before the lines of an answer, and
// end behind them.
//
//go:noinline
func hungAnswer(o *Options, text, end string) string {
	return answerMark(o) + strings.ReplaceAll(text, "\n", end+answerIndent) + end
}

// answerSource is an answer as the model wrote it, for the transcript view.
func answerSource(o *Options, text string) string {
	if o.ScreenReader != "" {
		return RenderAssistant(o, text, flowWidth)
	}
	return hungAnswer(o, strings.TrimSpace(strings.ReplaceAll(mdUnsafe(stripANSI(text)), "\t", "    ")), "\n")
}

// appendMarkdown draws the answer that starts at lines[0], and returns how
// many of the lines are its own.
func appendMarkdown(dst, lines []string, width int) ([]string, int) {
	i := 1
	for i < len(lines) && strings.HasSuffix(lines[i], mdMark) && strings.HasPrefix(lines[i], answerIndent) {
		i++
	}
	mark, text, _ := strings.Cut(strings.TrimSuffix(strings.Join(lines[:i], "\n"), mdMark), "● ")
	mark += "● "
	if rest, ok := strings.CutPrefix(text, "\x1b[0m"); ok {
		mark, text = mark+"\x1b[0m", rest
	}
	var a mdLayout
	return a.appendTo(dst, strings.ReplaceAll(text, mdMark+"\n"+answerIndent, "\n"), width-len(answerIndent), mark, themedStyles(), false, false), i
}

// mdAttr says how a piece of text is drawn.
type mdAttr uint16

const (
	mdBold mdAttr = 1 << iota
	mdItalic
	mdStrike
	mdUnder
	mdCode
	mdURL
	mdDim
	mdRef // owner/repo#123, see issue_links.go
	mdYellow
	mdGreen
	mdRed
	mdPath // may name a file, see path_links.go
)

// mdPens are the sequences that turn the attributes on, "" without colours.
type mdPens struct {
	_       [0]func()
	st      *styles
	profile termenv.Profile
	on      [12]string
	bare    *mdPens // the same without marks for references
	joins   bool    // rows say how they go on: joinBit
}

var mdPensNow atomic.Pointer[mdPens]

func pensOf(st *styles) *mdPens {
	profile := lipgloss.ColorProfile()
	if p := mdPensNow.Load(); p != nil && p.st == st && p.profile == profile {
		return p
	}
	p := &mdPens{st: st, profile: profile}
	for i, s := range []style{st.bold, {}, {}, {}, st.cyan, st.goal, st.dim, {}, st.yellow, st.green, st.red} {
		if s.of != nil {
			p.on[i], _, _ = strings.Cut(s.Render("x"), "x")
		}
	}
	if p.on[0] != "" { // colours are on
		p.on[1], p.on[2], p.on[3] = "\x1b[3m", "\x1b[9m", "\x1b[4m"
	}
	if !st.plain {
		bare := *p
		p.bare, p.on[7], p.on[11] = &bare, mdRefPen, mdPathPen
	}
	mdPensNow.Store(p)
	return p
}

//go:noinline
func (p *mdPens) of(a mdAttr) string {
	s := ""
	for i, on := range p.on {
		if a&(1<<i) != 0 {
			s += on
		}
	}
	return s
}

//go:noinline
func (p *mdPens) dim(s string) string { return p.st.dim.Render(s) }

// mdToken is a piece of a word, and whether a space stands before it.
type mdToken struct {
	_    [0]func()
	text string
	attr mdAttr
	at   int // where text starts in the line
	gap  bool
}

// mdInline reads the text of one line. It is a value: a copy goes on from
// where it was taken, also when the line has grown since.
type mdInline struct {
	_    [0]func()
	s    string
	open bool // the line can still grow
	// unsure: something from here on depends on text that is not there yet.
	unsure bool
	at     int
	raw    bool   // a line of code: every character counts
	lang   uint8  // raw: 0, or the code's language, see code_colours.go
	in     byte   // what the code is inside of at until
	attr   mdAttr // of the whole line
	pen    mdAttr // of the code up to until
	until  int
	column int // raw: the one at stands in
	label  int // the text before it is bold
	// Where what is on now ends, 0 for off.
	bold, italic, strike, code, link int
	codeN                            int
	url                              string // the link's
	after                            int    // where the text goes on behind it
	path                             int    // where the path ends that began before
	// dry[k]: no mark of kind k closes before there.
	dry [13]int
}

//go:noinline
func push(to []string, more ...string) []string { return append(to, more...) }

// blanks is n spaces.
//
//go:noinline
func blanks(n int) string { return strings.Repeat(" ", max(0, n)) }

//go:noinline
func mdIn(set string, c byte) bool { return strings.IndexByte(set, c) >= 0 }

//go:noinline
func mdOnly(s, set string) bool { return strings.Trim(s, set) == "" }

//go:noinline
func mdPunct(c byte) bool {
	return c > ' ' && c < 0x7f && !mdAlnum(c)
}

//go:noinline
func mdAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0x80
}

//go:noinline
func runLen(s string, i int) int {
	n := 1
	for i+n < len(s) && s[i+n] == s[i] {
		n++
	}
	return n
}

// closer finds the run of n c's that closes one before from, 0 for none.
// unsure says that the text may still bring it.
func (p *mdInline) closer(c byte, n, from int) (at int, unsure bool) {
	k := n
	switch c {
	case '*':
		k = 7 + n
	case '_':
		k = 9 + n
	case '~':
		k = 12
	}
	s, stop := p.s, min(len(p.s), from+mdReach)
	for i := max(from, p.dry[k]); i < stop; {
		switch b := s[i]; {
		case b == c:
			r := runLen(s, i)
			switch {
			case c == '`':
				if r == n {
					return i, false
				}
			case r != n && r != 3 || c == '~' && r != n || s[i-1] == ' ' || s[i-1] == '\t' || i == from:
			case c == '_' && i+r < len(s) && mdAlnum(s[i+r]):
			case n == 2:
				return i + r - 2, false
			default:
				return i, false
			}
			i += r
		case c == '`':
			i++
		case b == '\\':
			i += 2
		case b == '`':
			r := runLen(s, i)
			i += r
			if r < 8 {
				end, unsure := p.closer('`', r, i)
				if unsure {
					return 0, true
				}
				if end > 0 {
					i = end + r
				}
			}
		default:
			i++
		}
	}
	p.dry[k] = max(p.dry[k], stop)
	return 0, p.open && len(s) < from+mdReach
}

// linkAt reads "[text](url)" at i.
func (p *mdInline) linkAt(i int) (end int, url string, after int, unsure bool) {
	s, depth := p.s, 0
	j := i
	for ; ; j++ {
		if j >= min(len(s), i+mdReach) {
			return 0, "", 0, p.open && len(s) < i+mdReach
		}
		if s[j] == '\\' {
			j++
		} else if s[j] == '[' {
			depth++
		} else if s[j] == ']' {
			if depth--; depth == 0 {
				break
			}
		}
	}
	if j+1 >= len(s) {
		return 0, "", 0, p.open
	}
	if s[j+1] != '(' {
		return 0, "", 0, false
	}
	from, gap := j+2, 0
	depth = 1
	for k := from; k < len(s) && k < from+2*mdReach; k++ {
		switch c := s[k]; {
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 || gap > 0 {
				if gap == 0 {
					gap = k
				}
				return j, strings.Trim(s[from:gap], "<>"), k + 1, false
			}
		case c <= ' ' || c == 0x7f:
			if gap == 0 {
				gap = k // a title follows
			}
		case c >= 0x80 && gap == 0 && c == 0xc2 && k+1 < len(s) && s[k+1] < 0xa0:
			return 0, "", 0, false
		}
	}
	return 0, "", 0, p.open && len(s) < from+2*mdReach
}

// opens reports whether the run of marks at i, r long, can start a style.
func (p *mdInline) opens(i, r int) bool {
	s := p.s
	if i+r >= len(s) || s[i+r] == ' ' || s[i+r] == '\t' {
		return false
	}
	before := byte(' ')
	if i > 0 {
		before = s[i-1]
	}
	if s[i] == '_' {
		return !mdAlnum(before)
	}
	if next := s[i+r]; mdPunct(next) && !mdIn("`\"'([*_~$<\\", next) {
		return before == ' ' || mdPunct(before)
	}
	return true
}

// mark handles the mark at p.at. done is false when it is text.
func (p *mdInline) mark() (done bool) {
	s, i := p.s, p.at
	switch c := s[i]; c {
	case '`':
		r := runLen(s, i)
		if r > 7 {
			return false
		}
		end, unsure := p.closer('`', r, i+r)
		p.unsure = p.unsure || unsure
		if unsure {
			end = math.MaxInt
		}
		if end == 0 {
			return false
		}
		p.code, p.codeN, p.at = end, r, i+r
		return true
	case '*', '_', '~':
		r := runLen(s, i)
		if c == '~' && r != 2 || r > 3 || !p.opens(i, r) {
			return false
		}
		n, to := min(r, 2), &p.bold
		if n == 1 {
			to = &p.italic
		} else if c == '~' {
			to = &p.strike
		}
		if *to > 0 {
			return false
		}
		end, unsure := p.closer(c, n, i+r)
		p.unsure = p.unsure || unsure
		if unsure && n == 2 && !mdIn("./", s[i+r]) {
			end = math.MaxInt // most are closed: do not show the marks first
		}
		if end == 0 {
			return false
		}
		*to, p.at = end, i+n
		return true
	case '[', '!':
		b := i
		if c == '!' {
			b++
		}
		if p.link > 0 || b >= len(s) || s[b] != '[' {
			return false
		}
		end, url, after, unsure := p.linkAt(b)
		if unsure { // wait for the rest rather than show it raw
			p.unsure, p.at = true, len(s)
			return true
		}
		if end == 0 {
			return false
		}
		p.link, p.url, p.after, p.at = end, url, after, b+1
		return true
	}
	return false
}

// next reads the next piece of the line into t, false at its end.
func (p *mdInline) next(t *mdToken) bool {
	s := p.s
	t.gap = false
	for p.at < len(s) {
		i := p.at
		c := s[i]
		// The end of what is on.
		switch {
		case p.code > 0 && i >= p.code:
			p.code, p.at = 0, i+p.codeN
			continue
		case p.code > 0:
		case p.bold > 0 && i >= p.bold:
			p.at, p.bold = max(i, p.bold+2), 0
			continue
		case p.italic > 0 && i >= p.italic:
			p.at, p.italic = max(i, p.italic+1), 0
			continue
		case p.strike > 0 && i >= p.strike:
			p.at, p.strike = max(i, p.strike+2), 0
			continue
		case p.link > 0 && i >= p.link:
			text := s[max(0, i-len(p.url)):i]
			p.link, p.at = 0, p.after
			if p.url == "" || text == p.url {
				continue
			}
			t.text, t.attr, t.gap = "("+p.url+")", p.attr|mdURL|mdUnder, true
			if pathRef(p.url, 0, true) == len(p.url) {
				t.attr |= mdPath
			}
			return true
		}
		if c == '\t' && p.raw { // spaces up to the next fourth column
			t.text, t.attr, t.at = " ", 0, i
			if p.column++; p.column%4 == 0 {
				p.at++
			}
			return true
		}
		if !p.raw && (c == ' ' || c == '\t') {
			t.gap = true
			p.at++
			continue
		}
		if n := controlLen(s, i); n > 0 {
			p.at += n
			continue
		}
		if !p.raw && p.code == 0 && p.mark() {
			continue
		}
		if !p.raw && p.code == 0 && c == '\\' {
			if i+1 >= len(s) && p.open {
				p.unsure, p.at = true, len(s)
				continue
			}
			if i+1 < len(s) && mdPunct(s[i+1]) {
				i++ // the character itself
			}
		}
		p.text(t, i)
		return true
	}
	return false
}

// text takes the plain characters from i on.
func (p *mdInline) text(t *mdToken, i int) {
	s, stop := p.s, len(p.s)
	t.attr, t.at = p.attr, i
	for k, end := range [...]int{p.bold, p.italic, p.strike, p.link, p.code, p.label} {
		if end > i {
			stop = min(stop, end)
			t.attr |= [...]mdAttr{mdBold, mdItalic, mdStrike, mdUnder, mdCode, mdBold}[k]
		}
	}
	if p.lang > 0 {
		if i >= p.until {
			p.token(i)
		}
		for s[i] >= 0x80 && p.until < stop && ansi.StringWidth(s[i:p.until]) == 0 {
			p.token(p.until) // what combines, after a control character: not by itself
		}
		if stop = min(stop, p.until); p.pen != 0 {
			t.attr = p.pen
		}
	}
	url := false
	j := i
	if !p.raw && p.code == 0 && p.link == 0 {
		if end := issueRef(s, i); end > 0 && end <= stop {
			p.at, t.text = end, s[i:end]
			t.attr |= mdRef
			p.unsure = p.unsure || p.open && end == len(s)
			return
		}
	}
	if !p.raw && i >= p.path {
		if end := pathRef(s, i, p.code > 0); end > 0 && end <= stop {
			p.path = end
			p.unsure = p.unsure || p.open && end == len(s)
		}
	}
	if !p.raw && i < p.path {
		t.attr |= mdPath
		stop = min(stop, p.path)
	}
	if !p.raw && p.code == 0 && s[i] == 'h' && (i == 0 || !mdAlnum(s[i-1])) {
		rest := s[i:]
		url = strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://")
		p.unsure = p.unsure || p.open && !url && (strings.HasPrefix("https://", rest) || strings.HasPrefix("http://", rest))
	}
	if url {
		t.attr |= mdURL | mdUnder
		stop = min(stop, i+2*mdReach)
		for j < stop && s[j] > ' ' && s[j] < 0x7f && !mdIn("<>\"`|\\^{}", s[j]) {
			j++
		}
		p.unsure = p.unsure || p.open && j == len(s)
		for j > i+8 && mdIn(".,;:!?)*_'~]", s[j-1]) {
			j--
		}
	} else {
		j += runLen(s[:stop], i)
	scan:
		for ; j < stop; j++ {
			switch c := s[j]; {
			case j-i >= 512 && (c < 0x80 || c >= 0xe4 && c <= 0xe9): // a very long word goes in parts
				break scan
			case c == ' ' && p.raw:
			case c <= ' ' || c == 0x7f || c == 0xc2 && j+1 < len(s) && s[j+1] < 0xa0:
				break scan
			case p.code > 0 || p.raw:
			case c == '\\' || c == '`' || c == '*' || c == '_' || c == '~' || c == '[' || c == '!':
				break scan
			case j >= p.path && !pathByte(s[j-1], false) && pathByte(c, false) && pathRef(s, j, false) > 0,
				c == 'h' && !mdAlnum(s[j-1]), mdAlnum(c) && p.link == 0 && issueRef(s, j) > 0:
				break scan
			}
		}
	}
	p.at, t.text = j, s[i:j]
	if p.raw {
		p.column += cellsOf(t.text)
	}
}

// controlLen is how many bytes the control character or escape sequence at i
// takes, 0 when there is none.
//
//go:noinline
func controlLen(s string, i int) int {
	switch c := s[i]; {
	case c == 0x1b:
		_, w, n, _ := ansi.DecodeSequence(s[i:min(len(s), i+mdLine)], ansi.NormalState, nil)
		if w > 0 {
			return 1
		}
		return max(1, n)
	case c < 0x20 && c != '\t' || c == 0x7f:
		return 1
	case c == 0xc2 && i+1 < len(s) && s[i+1] < 0xa0:
		return 2
	}
	return 0
}

// mdRow collects the pieces of one row.
type mdRow struct {
	text  []byte
	pen   mdAttr
	cells int
}

//go:noinline
func (r *mdRow) put(s string) { r.text = append(r.text, s...) }

// write adds t, which takes w cells with the space before it.
//
//go:noinline
func (r *mdRow) write(pens *mdPens, t *mdToken, w int) {
	if t.text == "" {
		return
	}
	fresh := t.attr != r.pen || t.attr&mdRef != 0 // each reference has a mark of its own
	if fresh {
		r.off(pens)
	}
	if t.gap {
		r.put(" ")
	}
	if fresh {
		r.pen = t.attr
		r.put(pens.of(r.pen))
	}
	r.put(t.text)
	r.cells += w
}

// off turns the colours off.
//
//go:noinline
func (r *mdRow) off(pens *mdPens) {
	if pens.of(r.pen) != "" {
		r.put("\x1b[0m")
	}
}

// take is the finished row, and starts the next one.
//
//go:noinline
func (r *mdRow) take(pens *mdPens) string {
	r.off(pens)
	s := string(r.text)
	*r = mdRow{}
	return s
}

// from is a copy of p that goes on at byte at.
//
//go:noinline
func (p *mdInline) from(at int) *mdInline {
	c := *p
	c.at = at
	return &c
}

// fold breaks the rest of p's line into rows of at most width cells and gives
// each to emit, with where the next row starts, nil when that is not settled.
func (p *mdInline) fold(pens *mdPens, width int, emit func(row string, next *mdInline)) {
	var (
		row, last mdRow    // the row, and what it was before its last word
		start     mdInline // where that word starts, when the row has two
		t         mdToken
	)
	for {
		before := *p
		if !p.next(&t) {
			break
		}
		w := cellsOf(t.text)
		if t.gap = t.gap && row.cells > 0; t.gap {
			last, start = row, before // last shares row's text
			w++
		}
		if last.cells > 0 && row.cells+w > width { // the word goes to the next row
			var next *mdInline
			if !p.unsure { // the word may still get shorter, and fit
				next = start.from(start.at)
			}
			*p, row, last = start, last, mdRow{}
			emit(row.take(pens), next)
			if pens.joins {
				row.put(string(gapJoin))
			}
			continue
		}
		for row.cells+w > width { // it is longer than a row
			n := 0
			if row.cells < width {
				if n = cutWord(t.text, width-row.cells); row.cells > 0 && row.cells+cellsOf(t.text[:n]) > width {
					n = 0
				}
			}
			if n == len(t.text) {
				break
			}
			t.attr &^= mdRef // half of one would lead elsewhere
			piece := t
			piece.text = t.text[:n]
			row.write(pens, &piece, 0)
			t.text, t.at = t.text[n:], t.at+n
			next := p.from(t.at)
			if b := p.s[max(0, t.at-1)]; p.raw {
				next.column -= cellsOf(t.text)
				if p.until == len(p.s) && p.in != 0 && p.in != inTag {
					next.until = 0 // the string or comment is read on from here
				}
				if p.unsure {
					next = nil
				}
			} else if p.unsure || t.attr&mdURL != 0 || b == '\\' || b == t.text[0] && mdIn("*_~`", b) {
				next = nil // an address, an escape or a run of marks is read from its start
			}
			emit(row.take(pens), next)
			if pens.joins {
				row.put(string(cutJoin))
			}
			w = cellsOf(t.text)
		}
		row.write(pens, &t, w)
	}
	emit(row.take(pens), nil)
}

// rows is all of p's line, for a cell of a table.
//
//go:noinline
func (p *mdInline) rows(pens *mdPens, width int) (rows []string) {
	p.fold(pens, width, func(row string, _ *mdInline) { rows = push(rows, row) })
	return rows
}

// mdLayout draws an answer and keeps its finished lines.
type mdLayout struct {
	text   string
	open   bool // more text can come
	width  int
	slides bool   // tables may be wider: slideBit
	mark   string // what the first line starts with
	pens   *mdPens
	lines  []string
	kept   int // lines[:kept] are finished

	pos     int // the source line being drawn starts there
	rows    int // and its rows in lines
	checked int // no source line ends in text[pos:checked]
	// mid is where in that line the next row starts, once it has a finished
	// one; hang is what its rows start with.
	mid  *mdInline
	hang string

	list, blank bool // in a list; after a blank line
	// What they are once the line being drawn is settled.
	nextList, nextBlank bool

	fence       string // the marks that opened the code block, "" outside one
	fenceIndent int
	fenceDepth  int
	code        uint8 // its language
	in          byte  // what its next line starts inside of
	table       *mdTable
}

// appendTo draws text and appends its lines to dst. spaced puts a blank line
// before the first where spaceBlocks does. open says that more text can come; it
// gets that line always, else it would jump down when it is whole.
// With plain styles it only breaks the lines.
func (a *mdLayout) appendTo(dst []string, text string, width int, mark string, st *styles, spaced, open bool) []string {
	pens := pensOf(st)
	if pens.bare != nil && (len(text) > 100_000 || strings.Count(text, "\n") >= 1000) {
		pens = pens.bare // Claude Code's limits for links in one answer
	}
	if width&joinBit != 0 {
		marked := *pens
		marked.joins, pens = true, &marked
	}
	slides := width&slideBit != 0
	width &^= widthBits
	if width = max(1, width); !a.open || a.width != width || a.slides != slides || a.pens != pens || !strings.HasPrefix(text, a.text) {
		*a = mdLayout{width: width, slides: slides, mark: mark, pens: pens, blank: true, nextBlank: true}
	}
	a.text, a.open = text, open
	for a.pos <= len(text) {
		line, next, whole := a.lineAt(a.pos, max(a.pos, a.checked))
		if !whole {
			a.checked = len(text)
		}
		to := a.draw(line, next, whole)
		if to < 0 {
			break // drawn again with the next piece
		}
		a.pos, a.mid = to, nil
		a.list, a.blank = a.nextList, a.nextBlank
		a.kept, a.rows = len(a.lines), len(a.lines)
	}
	if !open && a.table != nil {
		a.tableEnd()
	}
	if len(a.lines) == 0 {
		a.add("")
	}
	if (spaced || open) && len(dst) > 0 && needsGap(dst[len(dst)-1], a.lines[0]) {
		dst = push(dst, "")
	}
	dst = push(dst, a.lines...)
	a.lines = a.lines[:a.kept]
	return dst
}

// lineAt is the source line at pos and where the next one starts. whole is
// false when it can still grow. No line ends before from.
//
//go:noinline
func (a *mdLayout) lineAt(pos, from int) (line string, next int, whole bool) {
	if n := strings.IndexByte(a.text[from:], '\n'); n >= 0 {
		return a.text[pos : from+n], from + n + 1, true
	}
	return a.text[pos:], len(a.text) + 1, !a.open
}

//go:noinline
func (a *mdLayout) add(row string) {
	if len(a.lines) == 0 {
		row = a.mark + row
	} else {
		row = answerIndent + row
	}
	a.lines = push(a.lines, row)
}

// hold keeps a line back whose first characters do not say yet what it is.
//
//go:noinline
func (a *mdLayout) hold() int {
	a.add("")
	return -1
}

// mdQuotes counts the quote marks a line starts with, most at the most.
func mdQuotes(line string, most int) (depth, at int) {
	for depth < most {
		rest, ok := strings.CutPrefix(strings.TrimLeft(line[at:], " "), ">")
		if !ok {
			break
		}
		at = len(line) - len(strings.TrimPrefix(rest, " "))
		depth++
	}
	return depth, at
}

// bars is what the lines of a quote start with.
//
//go:noinline
func (a *mdLayout) bars(depth int) (string, int) {
	depth = min(depth, a.width/6)
	return strings.Repeat(a.pens.dim("▎")+" ", depth), 2 * depth
}

// draw appends the rows of the source line at a.pos. It returns where the
// next one starts, -1 while the line is not settled.
func (a *mdLayout) draw(line string, next int, whole bool) int {
	if a.pens.st.plain {
		return a.drawPlain(line, next, whole)
	}
	var p mdInline
	most := math.MaxInt
	if a.fence != "" {
		most = a.fenceDepth
	}
	wait := false
	if whole && a.fence == "" && a.table == nil && len(line) <= mdLine && strings.IndexByte(line, '|') >= 0 {
		var to int
		if to, wait = a.startTable(line, next); to > 0 {
			return to
		}
	}
	if a.mid != nil {
		p = *a.mid
		return a.inline(&p, line, a.hang, next, whole, wait)
	}

	a.nextList, a.nextBlank = a.list, false
	depth, at := mdQuotes(line, most)
	bars, barsWide := a.bars(depth)
	bare := strings.TrimLeft(line[at:], " \t")
	body := at + len(line[at:]) - len(bare)
	indent := body - at + 3*strings.Count(line[at:body], "\t")
	bare = strings.TrimRight(bare, " \t\r")

	if a.fence != "" {
		switch {
		case depth < a.fenceDepth && bare == "" && !whole:
			return a.hold()
		case depth < a.fenceDepth: // the quote is over, and the code with it
			a.fence = ""
		case bare != "" && mdOnly(bare, a.fence[:1]) && !whole:
			return a.hold()
		case strings.HasPrefix(bare, a.fence) && mdOnly(bare, a.fence[:1]):
			a.fence = ""
			return next
		default:
			for n := 0; n < a.fenceIndent && at < len(line) && line[at] == ' '; n++ {
				at++
			}
			a.hang = bars + blanks(min(a.fenceIndent, a.width/3)+2)
			p.at, p.raw, p.lang, p.in = at, true, a.code, a.in
			if a.code == codeDiff {
				p.lang, p.attr = 0, diffPen(line[at:])
			}
			return a.inline(&p, line, a.hang, next, whole, false)
		}
	}
	if t := a.table; t != nil {
		row := depth == t.depth && bare != "" && (bare[0] == '|' || !t.piped && strings.Contains(bare, "|"))
		if !whole && (bare == "" || row || !t.piped) {
			a.tableEnd()
			return a.hold()
		}
		if row {
			a.tableRow(bare)
			return next
		}
		a.tableEnd()
		a.table = nil
		a.kept, a.rows = len(a.lines), len(a.lines)
	}
	if bare == "" {
		if !whole {
			a.add(bars)
			return -1
		}
		if len(a.lines) > 0 || depth > 0 { // an answer does not start with one
			a.add(bars)
		}
		a.nextBlank = true
		return next
	}

	p.at = body
	c, short := bare[0], len(bare) <= mdLine
	first := ""
	switch {
	case c == '|' && short && (!whole || wait):
		return a.hold() // it may be a table
	case short && fenceLen(bare) > 0:
		r := fenceLen(bare)
		if !whole {
			return a.hold()
		}
		a.fence, a.fenceIndent, a.fenceDepth = bare[:r], indent, depth
		a.code, a.in = codeLangOf(bare[r:]), 0
		return next
	case (c == '-' || c == '*' || c == '_') && short && mdOnly(bare, bare[:1]+" ") && (!whole || strings.Count(bare, bare[:1]) >= 3):
		if !whole {
			return a.hold()
		}
		a.add(bars + a.pens.dim(strings.Repeat("─", max(1, a.width-barsWide))))
		a.nextList = false
		return next
	case c == '#' && runLen(bare, 0) <= 6:
		r := runLen(bare, 0)
		if r == len(bare) && !whole {
			return a.hold()
		}
		if r < len(bare) && bare[r] != ' ' && bare[r] != '\t' {
			break
		}
		p.attr, p.at = mdBold, body+r
		if r == 1 {
			p.attr |= mdUnder
		}
		a.nextList = a.list && indent > 0
	case indent >= 4 && a.blank && !a.list:
		a.hang = bars + "  "
		at = max(at, body-indent+4)
		a.nextBlank = true // more of it may follow
		p.at, p.raw = at, true
		return a.inline(&p, line, a.hang, next, whole, wait)
	default:
		if n := mdItem(bare); n > 0 && n <= a.width/3 {
			if first = bare[:n] + " "; c == '*' || c == '+' {
				first = "- "
			}
			p.at = body + n
			a.nextList = true
		} else if indent == 0 && a.blank {
			a.nextList = false
		}
	}
	bars += blanks(min(indent, a.width/3))
	a.hang = bars + blanks(len(first))
	return a.inline(&p, line, bars+first, next, whole, wait)
}

// mdItem is how long the mark of a list item is, 0 for other lines.
func mdItem(s string) int {
	n := 0
	for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == len(s) || n > 0 && s[n] != '.' && s[n] != ')' || n == 0 && !mdIn("-*+", s[0]) {
		return 0
	}
	if n++; n < len(s) && s[n] != ' ' && s[n] != '\t' {
		return 0
	}
	return n
}

// inline draws the rest of a line of text from p on. wait says that the next
// line can make it a table's header.
func (a *mdLayout) inline(p *mdInline, line, first string, next int, whole, wait bool) int {
	p.s, p.open = line, a.open && !whole
	if p.open && !p.raw && !a.pens.st.plain {
		p.s = strings.TrimRight(line, "*_`~") // a mark that is not whole yet
	}
	width := a.width
	if prose := int(proseWidth.Load()); prose > 0 && !p.raw && !a.pens.st.plain {
		width = min(width, prose)
	}
	p.fold(a.pens, max(1, width-cellsOf(first)), func(row string, mid *mdInline) {
		if p.raw && first == a.hang && a.pens.joins {
			first += string(codeEdge)
		}
		a.add(first + row)
		first = a.hang
		if mid != nil && p.open {
			a.mid, a.kept = mid, len(a.lines)
		}
	})
	switch {
	case wait:
		return a.hold()
	case !whole:
		return -1
	}
	a.in = p.ends()
	return next
}

// mdTable is the table being drawn. While it grows its columns only get
// wider; all of it is drawn again when they do.
type mdTable struct {
	_       [0]func()
	piped   bool // its lines start with "|"
	depth   int
	bars    string
	width   int // for the whole table
	start   int // its first row in lines
	head    []string
	marks   []string // the "---", with a ":" at the side the text goes to
	rows    []string // as they came
	wide    []int    // the widest cell of each column
	least   []int    // the narrowest column that is still easy to read
	cols    []int    // the columns as drawn, nil for "Header: value" rows
	wrapped bool     // a cell takes more than one row
	slides  bool     // it may keep its width and go sideways
	mark    string   // what its lines say when it does, see table_slide.go
}

// mdCells splits a table's row into n cells, 0 for as many as there are.
func mdCells(s string, n int) []string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\\|", "\x00"))
	s = strings.TrimSuffix(strings.TrimPrefix(s, "|"), "|")
	if n == 0 {
		n = -1
	}
	cells := strings.SplitN(s, "|", n)
	for i, c := range cells {
		cells[i] = strings.ReplaceAll(strings.TrimSpace(c), "\x00", "|")
	}
	for len(cells) < n {
		cells = push(cells, "")
	}
	return cells
}

// fenceLen is how many marks open a code block with this line, 0 for none.
func fenceLen(bare string) int {
	if bare == "" || bare[0] != '`' && bare[0] != '~' {
		return 0
	}
	r := runLen(bare, 0)
	if r < 3 || bare[0] == '`' && strings.IndexByte(bare[r:], '`') >= 0 {
		return 0
	}
	return r
}

// startTable starts a table when the line after line is its "|---|---|". wait
// says that this cannot be told yet.
func (a *mdLayout) startTable(line string, next int) (to int, wait bool) {
	if next > len(a.text) {
		return 0, false
	}
	under, to, whole := a.lineAt(next, next)
	if len(under) > mdLine || !mdOnly(under, "-:|> \t\r") {
		return 0, false
	}
	if _, at := mdQuotes(line, math.MaxInt); fenceLen(strings.TrimLeft(line[at:], " \t")) > 0 {
		return 0, false // a code block, with a "|" in its first line
	}
	if !whole {
		return 0, true
	}
	depth, at := mdQuotes(line, math.MaxInt)
	underDepth, underAt := mdQuotes(under, math.MaxInt)
	under = under[underAt:]
	head, marks := mdCells(line[at:], 0), mdCells(under, 0)
	if depth != underDepth || len(head) != len(marks) || strings.IndexByte(under, '|') < 0 {
		return 0, false
	}
	bare := strings.TrimLeft(line[at:], " \t")
	bars, wide := a.bars(depth)
	indent := min(len(line)-at-len(bare), a.width/3)
	t := &mdTable{slides: a.slides, piped: bare[0] == '|', depth: depth, bars: bars + blanks(indent), width: max(1, a.width-wide-indent),
		head: head, marks: marks, wide: make([]int, len(head)), least: make([]int, len(head))}
	for _, m := range marks {
		if !mdOnly(m, ":-") || mdOnly(m, ":") {
			return 0, false
		}
	}
	a.lines, a.mid = a.lines[:a.rows], nil
	t.start, a.table, a.nextList, a.nextBlank = len(a.lines), t, a.list, false
	a.tableRow("")
	return to, false
}

// measure takes a row into the widths of the columns and reports whether one
// changed.
func (t *mdTable) measure(pens *mdPens, cells []string) (changed bool) {
	for i, c := range cells {
		p := mdInline{s: c}
		longest, text := 0, stripANSI(p.rows(pens, flowWidth)[0])
		for _, word := range strings.Fields(text) {
			longest = max(longest, cellsOf(word))
		}
		w := max(t.wide[i], cellsOf(text), 1)
		l := max(t.least[i], longest, (w+5)/6)
		changed = changed || w != t.wide[i] || l != t.least[i]
		t.wide[i], t.least[i] = w, l
	}
	return changed
}

// fit shares the width out: the narrow columns get what they need, the wide
// ones the rest in equal parts. Where that leaves
// too little the table goes sideways instead. It reports whether anything changed.
func (t *mdTable) fit() bool {
	room := t.width - 3*len(t.head) - 1
	var cols []int
	for limit := 1; limit <= max(1, room); limit++ {
		try, sum, wrapped := make([]int, len(t.head)), 0, false
		for i := range try {
			try[i] = min(t.wide[i], max(t.least[i], limit))
			wrapped = wrapped || try[i] < t.wide[i]
			sum += try[i]
		}
		if sum > room {
			break
		}
		if cols = try; !wrapped {
			break
		}
	}
	wrapped := false
	for i := range cols {
		wrapped = wrapped || cols[i] < t.wide[i]
	}
	was, wasWrapped, mark := t.cols, t.wrapped, t.mark
	t.cols, t.wrapped, t.mark = cols, wrapped, ""
	t.slide()
	return !slices.Equal(was, t.cols) || wasWrapped != t.wrapped || mark != t.mark
}

// tableRule is a line of the table's frame.
//
//go:noinline
func (a *mdLayout) tableRule(left, cross, right string) string {
	t := a.table
	for i, w := range t.cols {
		if i > 0 {
			left += cross
		}
		left += strings.Repeat("─", w+2)
	}
	return t.mark + t.bars + a.pens.dim(left+right)
}

// tableRow takes a row in, "" for the header alone, and draws it, or
// everything when a column changed.
func (a *mdLayout) tableRow(line string) {
	t, cells := a.table, a.table.head
	if line != "" {
		cells = mdCells(line, len(t.head))
		t.rows = push(t.rows, line)
	}
	from := max(0, len(t.rows)-1)
	if t.measure(a.pens, cells) && t.fit() {
		a.lines, from = a.lines[:t.start], 0
		if t.cols != nil {
			a.add(a.tableRule("┌", "┬", "┐"))
			a.tableCells(t.head, mdBold)
		}
	}
	for i := from; i < len(t.rows); i++ {
		cells = mdCells(t.rows[i], len(t.head))
		if t.cols == nil {
			a.tableList(cells, i > 0)
			continue
		}
		if i == 0 || t.wrapped {
			a.add(a.tableRule("├", "┼", "┤"))
		}
		a.tableCells(cells, 0)
	}
}

// tableCells draws one row of cells, side by side.
func (a *mdLayout) tableCells(cells []string, attr mdAttr) {
	t := a.table
	parts, high := make([][]string, len(cells)), 0
	pens := *a.pens
	pens.joins = false // rows of cells beside each other
	for i, c := range cells {
		p := mdInline{s: c, attr: attr}
		parts[i] = p.rows(&pens, t.cols[i])
		high = max(high, len(parts[i]))
	}
	bar := a.pens.dim("│")
	for y := range high {
		line := t.mark + t.bars + bar
		for i, col := range parts {
			c := ""
			if y < len(col) {
				c = col[y]
			}
			left, right := 0, max(0, t.cols[i]-cellsOf(c))
			if m := t.marks[i]; m[len(m)-1] == ':' {
				if left = right; m[0] == ':' {
					left /= 2
				}
				right -= left
			}
			line += blanks(left+1) + c + blanks(right+1) + bar
		}
		a.add(line)
	}
}

// tableList draws a row of a table that does not fit as "Header: value" lines.
func (a *mdLayout) tableList(cells []string, ruled bool) {
	t := a.table
	if ruled {
		a.add(t.bars + a.pens.dim(strings.Repeat("─", min(t.width, 40))))
	}
	for i, c := range cells {
		if c == "" {
			continue
		}
		p := mdInline{s: c}
		if h := t.head[i]; h != "" {
			p.s, p.label = h+": "+c, len(h)+1
		}
		hang := ""
		if t.width > 8 {
			hang = answerIndent
		}
		first := ""
		for _, row := range p.rows(a.pens, t.width-len(hang)) {
			a.add(t.bars + first + row)
			first = hang
		}
	}
}

// tableEnd closes the table as it is now.
//
//go:noinline
func (a *mdLayout) tableEnd() {
	t := a.table
	switch {
	case t.cols != nil:
		if len(t.rows) == 0 {
			a.add(a.tableRule("├", "┼", "┤"))
		}
		a.add(a.tableRule("└", "┴", "┘"))
	case len(t.rows) == 0:
		a.tableList(t.head, false)
	}
}
