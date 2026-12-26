package tui

// Vim keys for the prompt (PRD-079), after Claude Code's Vim editor mode.
// This file is the editor alone: it knows a text and a cursor, not the TUI.
// vim_prompt.go joins it to the prompt.
//
// The text is a list of cells. A cell is what a person sees as one character
// (a grapheme cluster), a line break, or a whole "[Pasted text #N]"
// placeholder, so no command can cut one of them apart.

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type vimMode int

const (
	vimInsert vimMode = iota
	vimNormal
	vimVisual
	vimVisualLine
)

func (m vimMode) String() string {
	return [...]string{"INSERT", "NORMAL", "VISUAL", "VISUAL LINE"}[m]
}

// vimShift is what >> adds and << takes away.
const vimShift = "  "

// vimMaxCount bounds a count, so that a slip cannot fill the memory.
const vimMaxCount = 10000

// vimEditor is the editing state. The zero value is INSERT mode.
type vimEditor struct {
	mode   vimMode
	cells  []string
	cur    int      // the cell the cursor is on; len(cells) is after the last
	anchor int      // where the visual selection began
	want   int      // the column j and k try to keep, -1 for the present one
	pend   []string // the keys of an unfinished command

	reg     string // the yank register
	regLine bool   // it holds whole lines

	find     vimFind // what ; and , repeat
	last     *vimChange
	undo     []vimSnap
	insert   vimSession
	split    func(string) []string
	maxUndos int
}

type vimSnap struct {
	text string
	cur  int
}

// vimFind is an f, F, t or T with its character.
type vimFind struct{ kind, char string }

// vimSession is one stay in INSERT mode: one step for undo, one for dot.
type vimSession struct {
	before vimSnap    // before the command that began it
	start  vimSnap    // as it began
	by     *vimChange // that command, nil when INSERT was there from the start
}

// vimChange is what dot repeats.
type vimChange struct {
	cmd  vimCmd
	text string  // what was typed in the INSERT mode it began
	sel  *vimSel // the size of the selection a visual command worked on
}

type vimSel struct {
	line         bool
	lines, width int
}

// vimCmd is one parsed command: an operator with a motion or text object, or
// a motion or command alone.
type vimCmd struct {
	count int // 0 when none was given
	op    string
	name  string
	char  string // the argument of f, F, t, T and r
}

//go:noinline
func (c vimCmd) n() int { return max(1, c.count) }

func newVimEditor(split func(string) []string) *vimEditor {
	return &vimEditor{want: -1, split: split, maxUndos: 200}
}

// load takes the text and the cursor, a rune offset, from the prompt.
func (v *vimEditor) load(text string, pos int) {
	v.cells = v.split(text)
	v.cur = 0
	for v.cur < len(v.cells) && pos > 0 {
		if pos -= utf8.RuneCountInString(v.cells[v.cur]); pos < 0 {
			break // inside a cell: on it
		}
		v.cur++
	}
	v.anchor = min(v.anchor, len(v.cells))
}

//go:noinline
func (v *vimEditor) text() string { return strings.Join(v.cells, "") }

// pos is the cursor as a rune offset.
func (v *vimEditor) pos() int { return utf8.RuneCountInString(strings.Join(v.cells[:v.cur], "")) }

func (v *vimEditor) snap() vimSnap { return vimSnap{v.text(), v.pos()} }

func (v *vimEditor) pushUndo(s vimSnap) {
	if v.undo = append(v.undo, s); len(v.undo) > v.maxUndos {
		v.undo = v.undo[1:]
	}
}

// forget drops what belongs to the prompt that was sent.
func (v *vimEditor) forget() {
	v.undo, v.pend, v.want = nil, nil, -1
	v.insert = vimSession{}
	if v.mode != vimInsert {
		v.mode = vimNormal
	}
}

// Lines.

//go:noinline
func (v *vimEditor) lineStart(i int) int {
	for i > 0 && v.cells[i-1] != "\n" {
		i--
	}
	return i
}

//go:noinline
func (v *vimEditor) lineEnd(i int) int {
	for i < len(v.cells) && v.cells[i] != "\n" {
		i++
	}
	return i
}

// down is the start of the line n lines below the one i is in (above when n
// is negative), or of the last one in that direction, and how far that is.
func (v *vimEditor) down(i, n int) (start, moved int) {
	start = v.lineStart(i)
	for ; moved < n; moved++ {
		e := v.lineEnd(start)
		if e == len(v.cells) {
			break
		}
		start = e + 1
	}
	for ; moved < -n && start > 0; moved++ {
		start = v.lineStart(start - 1)
	}
	return start, moved
}

func (v *vimEditor) firstNonBlank(i int) int {
	i = v.lineStart(i)
	for i < len(v.cells) && vimClass(v.cells[i], false) == vimBlank && v.cells[i] != "\n" {
		i++
	}
	if e := v.lineEnd(i); i == e && i > v.lineStart(i) {
		return i - 1
	}
	return i
}

func (v *vimEditor) column(i int) int {
	w := 0
	for _, c := range v.cells[v.lineStart(i):i] {
		w += vimWidth(c)
	}
	return w
}

// atColumn is the cell at display column col of the line that starts at
// start, or its last one.
func (v *vimEditor) atColumn(start, col int) int {
	i, w := start, 0
	for i < len(v.cells) && v.cells[i] != "\n" {
		if w += vimWidth(v.cells[i]); w > col {
			return i
		}
		i++
	}
	return max(start, i-1)
}

// clamp keeps the cursor on a character: only INSERT mode has a place after
// the last one.
//
//go:noinline
func (v *vimEditor) clamp() {
	v.cur = max(0, min(v.cur, len(v.cells)))
	if v.mode != vimInsert && v.cur > v.lineStart(v.cur) && v.cur == v.lineEnd(v.cur) {
		v.cur--
	}
}

// Characters.

// vimWidth is how many columns a cell takes.
func vimWidth(cell string) int { return max(1, ansi.StringWidth(cell)) }

const (
	vimBlank = iota
	vimPunct
	vimWord
	vimHan
	vimHiragana
	vimKatakana
	vimHangul
	vimEmoji
	vimPaste
)

// vimClass is the kind of character a cell is: a word is a run of one kind.
func vimClass(cell string, big bool) int {
	r, _ := utf8.DecodeRuneInString(cell)
	switch {
	case unicode.IsSpace(r):
		return vimBlank
	case big:
		return vimWord
	case vimIsPaste(cell):
		return vimPaste
	case unicode.Is(unicode.Han, r):
		return vimHan
	case unicode.Is(unicode.Hiragana, r):
		return vimHiragana
	case unicode.Is(unicode.Katakana, r) || r == 'ー':
		return vimKatakana
	case unicode.Is(unicode.Hangul, r):
		return vimHangul
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		return vimWord
	case r > unicode.MaxLatin1 && unicode.Is(unicode.So, r):
		return vimEmoji
	}
	return vimPunct
}

//go:noinline
func vimIsPaste(cell string) bool {
	return len(cell) > 1 && cell[0] == '[' && pasteTokenRE.MatchString(cell)
}

// Parsing.

type vimParse int

const (
	vimPartial vimParse = iota
	vimDone
	vimBad
)

// parseVim reads the keys typed so far.
func parseVim(keys []string, visual bool) (vimCmd, vimParse) {
	var c vimCmd
	i := 0
	number := func() int {
		n := 0
		for ; i < len(keys) && len(keys[i]) == 1 && keys[i] >= "0" && keys[i] <= "9" && (n > 0 || keys[i] != "0"); i++ {
			n = min(vimMaxCount, n*10+int(keys[i][0]-'0'))
		}
		return n
	}
	next := func() string {
		if i == len(keys) {
			return ""
		}
		i++
		return keys[i-1]
	}
	c.count = number()
	k := next()
	if k == "" {
		return c, vimPartial
	}
	if !visual && strings.Contains("dcy<>", k) {
		c.op = k
		if n := number(); n > 0 {
			c.count = min(vimMaxCount, c.n()*n)
		}
		if k = next(); k == "" {
			return c, vimPartial
		}
		if k == c.op {
			c.name = "line"
			return c, vimDone
		}
	}
	switch {
	case k == "g":
		if k = next(); k == "" {
			return c, vimPartial
		} else if k != "g" {
			return c, vimBad
		}
		c.name = "gg"
	case strings.Contains("fFtT", k) || k == "r" && c.op == "":
		c.name = k
		if c.char = next(); c.char == "" {
			return c, vimPartial
		}
	case (k == "i" || k == "a") && (c.op != "" || visual):
		o := next()
		if o == "" {
			return c, vimPartial
		}
		if !strings.Contains(`wW"'()[]{}`, o) {
			return c, vimBad
		}
		c.name = k + o
	case strings.Contains("hjklwWeEbB0$^G;,%", k):
		c.name = k
	case c.op == "" && !visual && strings.Contains("xDCsSYpPJu.~iIaAoOvV", k):
		c.name = k
	case visual && strings.Contains("dxycspPuU~><JovV", k):
		c.name = k
	default:
		return c, vimBad
	}
	return c, vimDone
}

// key takes one key of NORMAL or VISUAL mode: a character, or "" for a key
// that is none, which ends an unfinished command. It reports the parsed
// command, after running it.
func (v *vimEditor) key(k string) (vimCmd, vimParse) {
	if k == "" {
		v.pend = nil
		return vimCmd{}, vimBad
	}
	v.pend = append(v.pend, k)
	c, st := parseVim(v.pend, v.visual())
	if st == vimPartial {
		return c, st
	}
	v.pend = nil
	if st == vimDone {
		v.run(c)
	}
	return c, st
}

//go:noinline
func (v *vimEditor) visual() bool { return v.mode == vimVisual || v.mode == vimVisualLine }

// run runs one command, and keeps it for undo and dot when it changed the
// text or went to INSERT mode.
func (v *vimEditor) run(c vimCmd) {
	before := v.snap()
	switch {
	case c.name == "u" && c.op == "" && !v.visual():
		for n := c.n(); n > 0 && len(v.undo) > 0; n-- {
			s := v.undo[len(v.undo)-1]
			v.undo = v.undo[:len(v.undo)-1]
			v.load(s.text, s.cur)
		}
		v.want = -1
		v.clamp()
		return
	case c.name == "." && !v.visual():
		v.repeat(c.count)
		if v.text() != before.text {
			v.pushUndo(before)
		}
		return
	}
	ch := &vimChange{cmd: c}
	if v.visual() {
		ch.sel = v.selectionSize()
	}
	v.exec(c)
	switch {
	case v.mode == vimInsert:
		v.insert = vimSession{before: before, start: v.snap(), by: ch}
	case v.text() != before.text:
		v.pushUndo(before)
		v.last = ch
	}
}

// enterInsert and leaveInsert bound a stay in INSERT mode.
func (v *vimEditor) enterInsert(at int) {
	v.mode, v.cur = vimInsert, at
}

func (v *vimEditor) leaveInsert() {
	s := v.insert
	if s.by != nil {
		s.by.text = vimTyped(s.start, v.text())
		v.last = s.by
		v.typeAgain(s.by, s.by.cmd.n()-1)
	}
	if v.text() != s.before.text {
		v.pushUndo(s.before)
	}
	v.insert = vimSession{}
	v.toNormal()
}

func (v *vimEditor) toNormal() {
	v.mode, v.want = vimNormal, -1
	if v.cur > v.lineStart(v.cur) {
		v.cur--
	}
	v.clamp()
}

// vimTyped is what was inserted since start.
func vimTyped(start vimSnap, now string) string {
	old, rs := []rune(start.text), []rune(now)
	head := 0
	for head < min(start.cur, len(old), len(rs)) && old[head] == rs[head] {
		head++
	}
	tail := 0
	for tail < min(len(old), len(rs))-head && old[len(old)-1-tail] == rs[len(rs)-1-tail] {
		tail++
	}
	return string(rs[head : len(rs)-tail])
}

// typeAgain types a change's text n more times: 3ix, 3ox.
func (v *vimEditor) typeAgain(ch *vimChange, n int) {
	if ch.cmd.op != "" || ch.sel != nil || !strings.Contains("iIaAoO", ch.cmd.name) || ch.text == "" {
		return
	}
	text := ch.text
	if ch.cmd.name == "o" || ch.cmd.name == "O" {
		text = "\n" + text
	}
	v.insertText(strings.Repeat(text, max(0, n)))
}

func (v *vimEditor) insertText(s string) {
	cells := v.split(s)
	v.replace(v.cur, v.cur, cells)
	v.cur += len(cells)
}

func (v *vimEditor) repeat(count int) {
	if v.last == nil {
		return
	}
	ch := *v.last
	if count > 0 {
		ch.cmd.count = count
	}
	if ch.sel != nil {
		v.anchor = v.cur
		v.mode = vimVisual
		start, _ := v.down(v.cur, ch.sel.lines-1)
		switch {
		case ch.sel.line:
			v.mode, v.cur = vimVisualLine, start
		case ch.sel.lines == 1:
			v.cur = max(v.cur, min(v.cur+ch.sel.width, v.lineEnd(v.cur))-1)
		default:
			v.cur = max(start, min(start+ch.sel.width, v.lineEnd(start))-1)
		}
	}
	v.exec(ch.cmd)
	if v.mode == vimInsert {
		v.insertText(ch.text)
		v.typeAgain(&ch, ch.cmd.n()-1)
		v.toNormal()
	}
	v.last = &ch
}

// replace puts cells in place of [from, to).
//
//go:noinline
func (v *vimEditor) replace(from, to int, cells []string) {
	out := make([]string, 0, len(v.cells)-(to-from)+len(cells))
	out = append(append(append(out, v.cells[:from]...), cells...), v.cells[to:]...)
	v.cells = out
}

// exec runs a command on the text; undo and dot are run's.
func (v *vimEditor) exec(c vimCmd) {
	want := v.want
	v.want = -1
	if v.visual() {
		v.execVisual(c, want)
		return
	}
	if c.op != "" {
		v.operate(c)
		return
	}
	start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
	switch c.name {
	case "i":
		v.enterInsert(v.cur)
	case "I":
		at := start
		for at < end && vimClass(v.cells[at], false) == vimBlank {
			at++
		}
		v.enterInsert(at)
	case "a":
		v.enterInsert(min(v.cur+1, end))
	case "A":
		v.enterInsert(end)
	case "o":
		v.replace(end, end, []string{"\n"})
		v.enterInsert(end + 1)
	case "O":
		v.replace(start, start, []string{"\n"})
		v.enterInsert(start)
	case "v":
		v.mode, v.anchor = vimVisual, v.cur
	case "V":
		v.mode, v.anchor = vimVisualLine, v.cur
	case "x":
		if v.cur < end {
			v.cut(v.cur, min(v.cur+c.n(), end), false)
		}
	case "s":
		to := min(v.cur+c.n(), end)
		v.cut(v.cur, to, false)
		v.enterInsert(v.cur)
	case "D":
		v.operate(vimCmd{count: c.count, op: "d", name: "$"})
	case "C":
		v.operate(vimCmd{count: c.count, op: "c", name: "$"})
	case "S":
		v.operate(vimCmd{count: c.count, op: "c", name: "line"})
	case "Y":
		v.operate(vimCmd{count: c.count, op: "y", name: "line"})
	case "r":
		if v.cur+c.n() <= end {
			v.replaceChars(v.cur, v.cur+c.n(), c.char)
			v.cur += c.n() - 1
		}
	case "~":
		to := min(v.cur+c.n(), end)
		v.changeCase(v.cur, to, "~")
		v.cur = to
	case "J":
		v.join(max(2, c.count))
	case "p", "P":
		v.paste(c)
	default:
		v.want = want
		v.move(c)
	}
	v.clamp()
}

func (v *vimEditor) move(c vimCmd) {
	if to, _, ok := v.motion(c); ok {
		v.cur = to
	}
	if c.name != "j" && c.name != "k" {
		v.want = -1
		if c.name == "$" {
			v.want = 1 << 30
		}
	}
}

// Motions.

type vimSpan int

const (
	vimExclusive vimSpan = iota
	vimInclusive
	vimLinewise
)

// motion is where a motion goes and what an operator takes with it; false
// when it cannot move.
func (v *vimEditor) motion(c vimCmd) (int, vimSpan, bool) {
	start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
	n := c.n()
	switch c.name {
	case "h":
		to := max(start, v.cur-n)
		return to, vimExclusive, to != v.cur
	case "l":
		last := end
		if c.op == "" {
			last = max(start, end-1)
		}
		to := min(last, v.cur+n)
		return to, vimExclusive, to != v.cur
	case "0":
		return start, vimExclusive, true
	case "^":
		return v.firstNonBlank(v.cur), vimExclusive, true
	case "$":
		at, _ := v.down(v.cur, n-1)
		e := v.lineEnd(at)
		if e == at && at == v.cur {
			return at, vimExclusive, true
		}
		return max(at, e-1), vimInclusive, true
	case "j", "k":
		if v.want < 0 {
			v.want = v.column(v.cur)
		}
		if c.name == "k" {
			n = -n
		}
		at, moved := v.down(v.cur, n)
		return v.atColumn(at, v.want), vimLinewise, moved > 0
	case "gg":
		at, _ := v.down(0, n-1)
		return at, vimLinewise, true
	case "G":
		if c.count == 0 {
			return v.lineStart(len(v.cells)), vimLinewise, true
		}
		at, _ := v.down(0, n-1)
		return at, vimLinewise, true
	case "w", "W":
		to := v.cur
		for ; n > 0; n-- {
			to = v.nextWord(to, c.name == "W")
		}
		return to, vimExclusive, true
	case "b", "B":
		to := v.cur
		for ; n > 0; n-- {
			to = v.prevWord(to, c.name == "B")
		}
		return to, vimExclusive, to != v.cur
	case "e", "E":
		to := v.cur
		for ; n > 0; n-- {
			to = v.wordEnd(to, c.name == "E")
		}
		return to, vimInclusive, len(v.cells) > 0
	case "f", "F", "t", "T":
		v.find = vimFind{c.name, c.char}
		return v.findChar(v.find, n, false)
	case ";", ",":
		f := v.find
		if f.kind == "" {
			return 0, 0, false
		}
		if c.name == "," {
			f.kind = map[string]string{"f": "F", "F": "f", "t": "T", "T": "t"}[f.kind]
		}
		return v.findChar(f, n, true)
	case "%":
		return v.matchBracket(end)
	}
	return 0, 0, false
}

// nextWord is the start of the next word; an empty line is one.
func (v *vimEditor) nextWord(i int, big bool) int {
	n := len(v.cells)
	if i < n {
		if cl := vimClass(v.cells[i], big); cl != vimBlank {
			for i < n && vimClass(v.cells[i], big) == cl {
				i++
			}
		}
	}
	for i < n && vimClass(v.cells[i], big) == vimBlank {
		i++
		if v.cells[i-1] == "\n" && (i == n || v.cells[i] == "\n") {
			return i
		}
	}
	return i
}

func (v *vimEditor) prevWord(i int, big bool) int {
	for i--; i > 0 && vimClass(v.cells[i], big) == vimBlank; i-- {
		if v.cells[i] == "\n" && v.cells[i-1] == "\n" {
			return i
		}
	}
	if i <= 0 {
		return 0
	}
	for cl := vimClass(v.cells[i], big); i > 0 && vimClass(v.cells[i-1], big) == cl; {
		i--
	}
	return i
}

func (v *vimEditor) wordEnd(i int, big bool) int {
	n := len(v.cells)
	for i++; i < n && vimClass(v.cells[i], big) == vimBlank; {
		i++
	}
	if i >= n {
		return max(0, n-1)
	}
	for cl := vimClass(v.cells[i], big); i+1 < n && vimClass(v.cells[i+1], big) == cl; {
		i++
	}
	return i
}

// findChar finds the nth char on the line. again is ; or ,: a t that stands
// just before its character goes on to the next one.
func (v *vimEditor) findChar(f vimFind, n int, again bool) (int, vimSpan, bool) {
	step, limit, span := 1, v.lineEnd(v.cur), vimInclusive
	if f.kind == "F" || f.kind == "T" {
		step, limit, span = -1, v.lineStart(v.cur)-1, vimExclusive
	}
	till := f.kind == "t" || f.kind == "T"
	i := v.cur + step
	if till && again && n == 1 && i*step < limit*step && v.cells[i] == f.char {
		i += step
	}
	for ; i*step < limit*step; i += step {
		if v.cells[i] != f.char {
			continue
		}
		if n--; n == 0 {
			if till {
				i -= step
			}
			return i, span, true
		}
	}
	return 0, 0, false
}

func (v *vimEditor) matchBracket(end int) (int, vimSpan, bool) {
	for i := v.cur; i < end; i++ {
		if k := strings.Index("([{", v.cells[i]); k >= 0 {
			to := v.scan(i, 1, v.cells[i], ")]}"[k:k+1])
			return to, vimInclusive, to >= 0
		}
		if k := strings.Index(")]}", v.cells[i]); k >= 0 {
			to := v.scan(i, -1, v.cells[i], "([{"[k:k+1])
			return to, vimInclusive, to >= 0
		}
	}
	return 0, 0, false
}

// scan goes from the bracket at i to its partner, -1 without one.
func (v *vimEditor) scan(i, step int, same, partner string) int {
	for depth := 0; i >= 0 && i < len(v.cells); i += step {
		switch v.cells[i] {
		case same:
			depth++
		case partner:
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// Text objects.

// object is the range [from, to) of a text object at the cursor.
func (v *vimEditor) object(name string, count int) (from, to int, ok bool) {
	around := name[0] == 'a'
	switch o := name[1:]; o {
	case "w", "W":
		from, to = v.wordObject(around, o == "W", count)
		return from, to, true
	case `"`, "'":
		return v.quoteObject(o, around)
	default:
		k := strings.Index("()[]{}", o) / 2
		return v.bracketObject("([{"[k:k+1], ")]}"[k:k+1], around, count)
	}
}

func (v *vimEditor) wordObject(around, big bool, count int) (from, to int) {
	start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
	from, to = v.cur, v.cur
	if v.cur == end { // an empty line, or a selection that has no next word
		return from, to
	}
	run := func() bool { // takes the run of one kind that begins at to
		if to == end {
			return false
		}
		cl := vimClass(v.cells[to], big)
		for to < end && vimClass(v.cells[to], big) == cl {
			to++
		}
		return cl == vimBlank
	}
	for cl := vimClass(v.cells[from], big); from > start && vimClass(v.cells[from-1], big) == cl; {
		from--
	}
	to = from
	trailing := false
	for ; count > 0; count-- {
		blank := run()
		if !around {
			continue
		}
		mark := to
		trailing = run() || blank
		if !trailing {
			to = mark // another word follows at once: it stays
		}
	}
	if around && !trailing {
		for from > start && vimClass(v.cells[from-1], big) == vimBlank {
			from--
		}
	}
	return from, to
}

func (v *vimEditor) quoteObject(q string, around bool) (from, to int, ok bool) {
	start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
	open := -1
	for i := start; i < end; i++ {
		if v.cells[i] == `\` {
			i++
			continue
		}
		if v.cells[i] != q {
			continue
		}
		if open < 0 {
			open = i
			continue
		}
		if i < v.cur {
			open = -1
			continue
		}
		if !around {
			return open + 1, i, true
		}
		from, to = open, i+1
		for to < end && vimClass(v.cells[to], false) == vimBlank {
			to++
		}
		if to == i+1 {
			for from > start && vimClass(v.cells[from-1], false) == vimBlank {
				from--
			}
		}
		return from, to, true
	}
	return 0, 0, false
}

func (v *vimEditor) bracketObject(open, shut string, around bool, count int) (from, to int, ok bool) {
	if len(v.cells) == 0 {
		return 0, 0, false
	}
	from = -1
	depth := 0
	for i := min(v.cur, len(v.cells)-1); i >= 0; i-- {
		switch {
		case v.cells[i] == shut && i != v.cur:
			depth++
		case v.cells[i] == open && depth > 0:
			depth--
		case v.cells[i] == open:
			if count--; count == 0 {
				from = i
			}
		}
		if from >= 0 {
			break
		}
	}
	if from < 0 {
		return 0, 0, false
	}
	if to = v.scan(from, 1, open, shut); to < 0 {
		return 0, 0, false
	}
	if around {
		return from, to + 1, true
	}
	// The line breaks just inside the brackets stay, as in Vim.
	from++
	if from < to && v.cells[from] == "\n" {
		from++
		at := to
		for at > from && vimClass(v.cells[at-1], false) == vimBlank && v.cells[at-1] != "\n" {
			at--
		}
		if at > from && v.cells[at-1] == "\n" {
			to = at - 1
		}
	}
	return from, max(from, to), true
}

// Operators.

func (v *vimEditor) operate(c vimCmd) {
	var from, to int // [from, to)
	linewise := false
	at := v.cur
	switch {
	case c.name == "line":
		start, moved := v.down(v.cur, c.n()-1)
		if moved == 0 && c.count > 1 {
			return // as in Vim: no such line below
		}
		from, to, linewise = v.lineStart(v.cur), v.lineEnd(start), true
	case len(c.name) == 2 && (c.name[0] == 'i' || c.name[0] == 'a'):
		var ok bool
		if from, to, ok = v.object(c.name, c.n()); !ok {
			return
		}
		at = from
	default:
		if c.op == "c" && (c.name == "w" || c.name == "W") && v.cur < len(v.cells) && vimClass(v.cells[v.cur], false) != vimBlank {
			// cw changes to the end of the word, and leaves the blanks.
			from, to = v.cur, v.changeWordEnd(c)
			break
		}
		dst, span, ok := v.motion(c)
		if !ok {
			return
		}
		from, to = min(v.cur, dst), max(v.cur, dst)
		at = from
		switch span {
		case vimLinewise:
			linewise = true
			if dst > v.cur {
				at = v.cur
			} else {
				at = dst
			}
			from, to = v.lineStart(from), v.lineEnd(to)
		case vimInclusive:
			to = min(to+1, len(v.cells))
		default:
			from, to, linewise = v.trimExclusive(c, from, to)
		}
	}
	if c.op == "d" && !linewise {
		linewise = v.wholeLines(from, to)
	}
	switch c.op {
	case "y":
		v.yank(from, to, linewise)
		v.cur = at
	case "d":
		v.cut(from, to, linewise)
	case "c":
		v.change(from, to, linewise)
	default:
		v.shift(from, to, c.op, 1)
	}
	v.clamp()
}

func (v *vimEditor) changeWordEnd(c vimCmd) int {
	big := c.name == "W"
	to := v.cur
	for cl := vimClass(v.cells[to], big); to+1 < len(v.cells) && vimClass(v.cells[to+1], big) == cl; {
		to++
	}
	for n := c.n(); n > 1; n-- {
		to = v.wordEnd(to, big)
	}
	return to + 1
}

// trimExclusive keeps an exclusive motion that ends in another line from
// taking that line's break (:help exclusive, and w's own rule).
func (v *vimEditor) trimExclusive(c vimCmd, from, to int) (int, int, bool) {
	start := v.lineStart(to)
	if start <= from || from == to {
		return from, to, false
	}
	if c.name == "w" || c.name == "W" {
		for i := start; i < to; i++ {
			if vimClass(v.cells[i], false) != vimBlank {
				return from, to, false
			}
		}
		// The last word was the last of its line.
		for start > from && v.cells[start-1] == "\n" && v.lineStart(start-1) > from && v.blankLine(start-1) {
			start = v.lineStart(start - 1)
		}
		return from, start - 1, false
	}
	if to != start {
		return from, to, false
	}
	return from, to - 1, v.onlyBlanksBefore(from)
}

func (v *vimEditor) blankLine(i int) bool {
	for _, c := range v.cells[v.lineStart(i):v.lineEnd(i)] {
		if vimClass(c, false) != vimBlank {
			return false
		}
	}
	return true
}

func (v *vimEditor) onlyBlanksBefore(i int) bool {
	for _, c := range v.cells[v.lineStart(i):i] {
		if vimClass(c, false) != vimBlank {
			return false
		}
	}
	return true
}

// wholeLines is :help d-special: a delete over several lines that leaves
// only blanks on them deletes the lines.
func (v *vimEditor) wholeLines(from, to int) bool {
	if v.lineEnd(from) >= to || !v.onlyBlanksBefore(from) {
		return false
	}
	for _, c := range v.cells[to:v.lineEnd(to)] {
		if vimClass(c, false) != vimBlank {
			return false
		}
	}
	return true
}

func (v *vimEditor) yank(from, to int, linewise bool) {
	if linewise {
		from, to = v.lineStart(from), v.lineEnd(to)
	} else if from == to {
		return
	}
	v.reg, v.regLine = strings.Join(v.cells[from:to], ""), linewise
}

// cut deletes [from, to), or the lines it touches, into the register.
func (v *vimEditor) cut(from, to int, linewise bool) {
	v.yank(from, to, linewise)
	if !linewise {
		v.replace(from, to, nil)
		v.cur = from
		return
	}
	from, to = v.lineStart(from), v.lineEnd(to)
	switch {
	case to < len(v.cells):
		to++
	case from > 0:
		from--
	}
	v.replace(from, to, nil)
	v.cur = v.firstNonBlank(min(from, len(v.cells)))
}

func (v *vimEditor) change(from, to int, linewise bool) {
	v.yank(from, to, linewise)
	if linewise {
		from, to = v.lineStart(from), v.lineEnd(to)
	}
	v.replace(from, to, nil)
	v.enterInsert(from)
}

// shift indents (>) or dedents (<) the lines of [from, to), times times.
func (v *vimEditor) shift(from, to int, op string, times int) {
	first := v.lineStart(from)
	lines := strings.Split(strings.Join(v.cells[first:v.lineEnd(to)], ""), "\n")
	for i, l := range lines {
		for n := 0; n < times; n++ {
			if op == ">" {
				if l != "" {
					l = vimShift + l
				}
			} else if t := strings.TrimPrefix(l, "\t"); t != l {
				l = t
			} else {
				l = strings.TrimPrefix(strings.TrimPrefix(l, " "), " ")
			}
		}
		lines[i] = l
	}
	v.replace(first, v.lineEnd(to), v.split(strings.Join(lines, "\n")))
	v.cur = v.firstNonBlank(first)
}

// replaceChars is r: line breaks and pasted texts stay.
func (v *vimEditor) replaceChars(from, to int, char string) {
	cells := append([]string(nil), v.cells...)
	for i := from; i < to; i++ {
		if cells[i] != "\n" && !vimIsPaste(cells[i]) {
			cells[i] = char
		}
	}
	v.cells = cells
}

func (v *vimEditor) changeCase(from, to int, how string) {
	cells := append([]string(nil), v.cells...)
	for i := from; i < to; i++ {
		up, low := strings.ToUpper(cells[i]), strings.ToLower(cells[i])
		switch {
		case vimIsPaste(cells[i]):
		case how == "u" || how == "~" && cells[i] == up:
			cells[i] = low
		default:
			cells[i] = up
		}
	}
	v.cells = cells
}

// join joins n lines, with one space where Vim puts one.
func (v *vimEditor) join(n int) {
	_, below := v.down(v.cur, n-1)
	if below == 0 {
		if n > 2 { // as in Vim, only the cursor moves
			v.cur = v.lineEnd(v.cur)
		}
		return
	}
	for ; below > 0; below-- {
		end := v.lineEnd(v.cur)
		to := end + 1
		for to < len(v.cells) && v.cells[to] != "\n" && vimClass(v.cells[to], false) == vimBlank {
			to++
		}
		var gap []string
		if to < len(v.cells) && v.cells[to] != "\n" && v.cells[to] != ")" &&
			end > v.lineStart(end) && vimClass(v.cells[end-1], false) != vimBlank {
			gap = []string{" "}
		}
		v.replace(end, to, gap)
		v.cur = end
	}
}

func (v *vimEditor) paste(c vimCmd) {
	if v.reg == "" && !v.regLine {
		return
	}
	n := min(c.n(), max(1, 1<<20/(len(v.reg)+1)))
	start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
	if v.regLine {
		if c.name == "P" {
			v.replace(start, start, v.split(strings.Repeat(v.reg+"\n", n)))
			v.cur = v.firstNonBlank(start)
			return
		}
		v.replace(end, end, v.split(strings.Repeat("\n"+v.reg, n)))
		v.cur = v.firstNonBlank(end + 1)
		return
	}
	at := v.cur
	if c.name == "p" {
		at = min(v.cur+1, end)
	}
	v.cur = v.putChars(at, at, strings.Repeat(v.reg, n))
}

// putChars replaces [from, to) with text and returns where the cursor goes:
// the last character of it, or the first when it has several lines.
func (v *vimEditor) putChars(from, to int, text string) int {
	cells := v.split(text)
	v.replace(from, to, cells)
	if strings.Contains(text, "\n") {
		return from
	}
	return from + max(0, len(cells)-1)
}

// Visual mode.

// selection is the selected range [from, to).
//
//go:noinline
func (v *vimEditor) selection() (from, to int) {
	from, to = min(v.anchor, v.cur), max(v.anchor, v.cur)
	if v.mode == vimVisualLine {
		return v.lineStart(from), v.lineEnd(to)
	}
	return from, min(to+1, len(v.cells))
}

func (v *vimEditor) selectionSize() *vimSel {
	from, to := v.selection()
	s := &vimSel{line: v.mode == vimVisualLine, lines: 1, width: to - from}
	last := max(from, to-1)
	for _, c := range v.cells[from:last] {
		if c == "\n" {
			s.lines++
		}
	}
	if s.lines > 1 {
		s.width = to - v.lineStart(last)
	}
	return s
}

func (v *vimEditor) execVisual(c vimCmd, want int) {
	from, to := v.selection()
	line := v.mode == vimVisualLine
	switch c.name {
	case "v", "V":
		mode := vimVisual
		if c.name == "V" {
			mode = vimVisualLine
		}
		if v.mode == mode {
			mode = vimNormal
		}
		v.mode = mode
	case "o":
		v.anchor, v.cur = v.cur, v.anchor
	case "d", "x":
		v.mode = vimNormal
		v.cut(from, to, line)
	case "y":
		at := min(v.anchor, v.cur)
		v.mode = vimNormal
		v.yank(from, to, line)
		v.cur = at
	case "c", "s":
		v.mode = vimNormal
		v.change(from, to, line)
	case "p", "P":
		v.mode = vimNormal
		v.pasteOver(from, to, line, c)
	case "r":
		v.mode = vimNormal
		v.replaceChars(from, to, c.char)
		v.cur = from
	case "~", "u", "U":
		v.mode = vimNormal
		v.changeCase(from, to, c.name)
		v.cur = from
	case ">", "<":
		v.mode = vimNormal
		v.shift(from, max(from, to-1), c.name, c.n())
	case "J":
		v.mode = vimNormal
		lines := 1 + strings.Count(strings.Join(v.cells[from:max(from, to-1)], ""), "\n")
		v.cur = from
		v.join(max(2, lines))
	default:
		if len(c.name) == 2 && (c.name[0] == 'i' || c.name[0] == 'a') {
			v.selectObject(c)
			break
		}
		v.want = want
		v.move(c)
	}
	v.clamp()
}

// selectObject selects a text object, or adds the next one to a selection
// that is more than one character.
func (v *vimEditor) selectObject(c vimCmd) {
	anchor, cur := v.anchor, v.cur
	if anchor != cur && cur > anchor && (c.name[1:] == "w" || c.name[1:] == "W") {
		v.cur = min(cur+1, len(v.cells))
	}
	from, to, ok := v.object(c.name, c.n())
	if !ok || to <= from {
		v.cur = cur
		return
	}
	if anchor == cur {
		v.anchor = from
	} else {
		v.anchor = min(anchor, from)
	}
	v.cur = to - 1
}

// pasteOver replaces the selection; p keeps what was there in the register.
func (v *vimEditor) pasteOver(from, to int, line bool, c vimCmd) {
	reg, regLine := v.reg, v.regLine
	v.yank(from, to, line)
	n := min(c.n(), max(1, 1<<20/(len(reg)+1)))
	switch {
	case line:
		v.putChars(from, to, strings.TrimSuffix(strings.Repeat(reg+"\n", n), "\n"))
		v.cur = v.firstNonBlank(from)
	case regLine:
		v.putChars(from, to, "\n"+strings.Repeat(reg+"\n", n))
		v.cur = v.firstNonBlank(from + 1)
	default:
		v.cur = v.putChars(from, to, strings.Repeat(reg, n))
	}
	if c.name == "P" {
		v.reg, v.regLine = reg, regLine
	}
}

// Two keys that leave INSERT mode (vimInsertModeRemaps).

const vimRemapWait = time.Second

// vimRemap watches INSERT mode for a two-key sequence.
type vimRemap struct {
	seqs  map[string]bool
	first string
	at    time.Time
}

// newVimRemap takes the setting: two printable characters each, for "<Esc>".
func newVimRemap(setting map[string]string) vimRemap {
	r := vimRemap{seqs: map[string]bool{}}
	for keys, to := range setting {
		if rs := []rune(keys); to == "<Esc>" && len(rs) == 2 && unicode.IsPrint(rs[0]) && unicode.IsPrint(rs[1]) {
			r.seqs[keys] = true
		}
	}
	return r
}

// see takes one typed character and reports that it ends a sequence.
func (r *vimRemap) see(k string, now time.Time) bool {
	hit := r.first != "" && r.seqs[r.first+k] && now.Sub(r.at) <= vimRemapWait
	r.first, r.at = k, now
	if hit {
		r.first = ""
	}
	return hit
}
