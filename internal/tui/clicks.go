package tui

// Clicks on what is drawn below the conversation: the prompt line, the menus
// above it, a question, a list. After Claude Code's documentation of
// fullscreen rendering ("Use the mouse"). A click finds its row by laying the
// screen out once more with a mark before each row that can be chosen, and
// then presses the keys that choose it, so every rule about keys holds.

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// What a click on a marked row does.
const (
	hitEnter  = iota + 1 // goes there and presses Enter
	hitSpace             // or Space, where Enter takes the whole list
	hitMove              // only goes there
	hitPrompt            // puts the cursor there
	hitTab               // presses Tab
)

// hit marks a row of a list: i is its place, on says that the list's cursor
// is there. It is empty but in the copy that a click lays out.
func (st *styles) hit(kind, i int, on bool) string {
	if st.clean == nil {
		return ""
	}
	at := 0
	if on {
		at = 1
	}
	return hitMark(kind, i, at)
}

// hitKey ends every mark. A text on the screen that brings its own mark along
// cannot know it, so a click on that text chooses nothing.
var hitKey = strconv.FormatUint(rand.Uint64(), 10)

func hitMark(kind, i, at int) string {
	return fmt.Sprintf("\x1b[%d;%d;%d;%sz", kind, max(0, i), at, hitKey)
}

var hitRE = lazyregexp.New("\x1b\\[([0-9]+);([0-9]+);([0-9]+);([0-9]+)z")

// rowHit is a mark: at is 1 on the cursor's row, and in the prompt the place
// of the row's first character in its line.
type rowHit struct{ kind, i, at int }

func hitIn(row string) (h rowHit, ok bool) {
	for _, f := range hitRE.FindAllStringSubmatch(row, -1) {
		if f[4] == hitKey {
			h.kind, _ = strconv.Atoi(f[1])
			h.i, _ = strconv.Atoi(f[2])
			h.at, _ = strconv.Atoi(f[3])
			return h, true
		}
	}
	return h, false
}

// hitAt is the mark that a click at column x is on. A row with several, a
// slider's, has each mark before its text; strict leaves out a place before
// the first.
func hitAt(row string, x int, strict bool) (h rowHit, ok bool) {
	at := 0
	for {
		loc := hitRE.FindStringIndex(row)
		if loc == nil {
			return h, ok
		}
		if at += ansi.StringWidth(row[:loc[0]]); x < at && (ok || strict) {
			return h, ok
		}
		h, ok = hitIn(row[loc[0]:])
		row = row[loc[1]:]
	}
}

// sliding reports an open slider: its cursor goes left and right.
func (m *model) sliding() bool {
	return m.overlay == nil && (m.autocompact != nil || m.info != nil && m.info.effort != nil)
}

// marked is a copy of the model that draws the marks.
func (m *model) marked() *model {
	c := m.copied()
	st := *m.styles
	st.clean = m.styles
	c.styles = &st
	if c.resumePanel != nil {
		p := *c.resumePanel
		own := *p.st
		own.clean = p.st
		p.st = &own
		c.resumePanel = &p
	}
	return c
}

// hitRows are the lines of the screen, with the marks.
func (m *model) hitRows() ([]string, []footerSpan) {
	text, spans := m.marked().layout()
	return strings.Split(text, "\n"), spans
}

// clickState is what clicks leave for the next one.
type clickState struct {
	cameAt   time.Time // when the window came to the front
	chose    time.Time // the last choice, and where the mouse was
	x, y     int
	armed    int            // 1 + the row that a second click chooses
	question *questionSheet // whose row that is; nil for a panel's
	cuts     map[uint32]*cutResult
	slid     map[uint32]int // how far wide tables have gone (table_slide.go)
	notch    float64        // what the wheel owes: less than a line (scroll_speed.go)
	wheel    wheelRun       // how fast it turns (scroll_fast.go)
}

// clickWaits reports a row that was clicked once and takes one click more.
func (m *model) clickWaits(q *questionSheet) bool {
	return m.sel != nil && m.sel.click.armed > 0 && m.sel.click.question == q
}

func (m *model) clicked() *clickState {
	if m.sel == nil {
		m.sel = &selection{}
	}
	return &m.sel.click
}

// clickBelow takes a click under the conversation.
func (m *model) clickBelow(rows []string, msg tea.MouseMsg) tea.Cmd {
	c := m.clicked()
	armed := c.armed
	c.armed = 0
	if m.planBeside() && m.side.plan.focus {
		if m.side.plan.keepNote(); m.askedPlan() != nil {
			m.leavePlan()
			return nil
		}
		m.side.plan.focus = false
	}
	if f := m.side.file; f != nil && f.focus {
		if f.focus = false; m.question != nil {
			return nil // it takes the keys from now on, after its pause
		}
	}
	if msg.Y < 0 || msg.Y >= len(rows) || msg.Shift || msg.Alt || msg.Ctrl {
		return nil
	}
	row := rows[msg.Y]
	h, ok := hitAt(row, msg.X, m.sliding())
	if m.sliding() && !ok && msg.Y+1 < len(rows) { // the line above the names
		if h, ok = hitAt(rows[msg.Y+1], msg.X, true); h.kind != hitMove {
			return nil
		}
	}
	if o := m.overlay; ok && o != nil {
		if o.renaming || o.replying {
			return nil // Enter there is for what is typed
		}
		if o.input != "" && !o.searching {
			h.kind = hitMove // Enter would start a session with it
		}
	}
	switch {
	case !ok:
		return nil
	case h.kind == hitPrompt:
		m.clickPrompt(h, msg.X)
		return nil
	case msg.X >= ansi.StringWidth(strings.TrimRight(stripANSI(row), " ")):
		return nil // beside the row's text
	}
	now := time.Now()
	if now.Sub(c.chose) < clickAgain && c.x == msg.X && c.y == msg.Y {
		return nil // a double click chooses once: what is there now came after it
	}
	if now.Sub(c.cameAt) < questionPause {
		return nil // it brought the window to the front
	}
	q := m.question
	if m.questionReady() && now.Before(q.pauseEnds) {
		q.pauseEnds = now.Add(questionPause) // as for a key
		return nil
	}
	return m.clickRow(h, armed, msg)
}

func (m *model) clickRow(h rowHit, armed int, msg tea.MouseMsg) tea.Cmd {
	c, q := m.clicked(), m.question
	if h.kind == hitTab {
		return m.press(tea.KeyMsg{Type: tea.KeyTab})
	}
	approves := m.approves()
	cmd, there := m.clickCursor(h.i)
	if !there || h.kind == hitMove {
		return cmd
	}
	if approves && m.notify.focus == focusUnknown && (armed != h.i+1 || c.question != q) {
		// This terminal does not say when its window comes to the front, so
		// this click may be the one that brought it there.
		c.armed, c.question = h.i+1, q
		return cmd
	}
	c.chose, c.x, c.y = time.Now(), msg.X, msg.Y
	key := tea.KeyMsg{Type: tea.KeyEnter}
	switch {
	case h.kind == hitSpace:
		key = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case m.pathsListed():
		key.Type = tea.KeyTab // Enter runs the line as it stands
	}
	return tea.Batch(cmd, m.press(key))
}

// approves reports that a row of what is open lets a command, a hook, a
// server or a plugin run.
func (m *model) approves() bool {
	if m.questionReady() {
		q := m.question
		return q.questions[min(q.tab, len(q.questions)-1)].Kind != ""
	}
	return m.hooksPanel != nil && m.hooksPanel.page != nil || m.mcpPanel != nil && m.mcpPanel.page != "" ||
		m.pluginPanel != nil && m.pluginPanel.staged != nil
}

// clickCursor brings the open list's cursor to row i with the arrow keys, and
// reports whether it is there.
func (m *model) clickCursor(i int) (tea.Cmd, bool) {
	var cmds []tea.Cmd
	back, on := tea.KeyUp, tea.KeyDown
	if m.sliding() {
		back, on = tea.KeyLeft, tea.KeyRight
	}
	if s := m.permPanel; s != nil && s.form == nil && s.confirm == nil && !s.focus && s.search == "" {
		cmds = append(cmds, m.press(tea.KeyMsg{Type: tea.KeyDown})) // into the list
	}
	for range 4 {
		at := m.listCursor()
		if at == i {
			return tea.Batch(cmds...), true
		}
		key, n := tea.KeyMsg{Type: on}, i-at
		if n < 0 {
			key, n = tea.KeyMsg{Type: back}, -n
		}
		if m.memoryPanel != nil && at*i == 0 && at >= 0 {
			key, n = tea.KeyMsg{Type: tea.KeyTab}, 1 // to and from the switch
		}
		for range n {
			cmds = append(cmds, m.press(key))
		}
	}
	return tea.Batch(cmds...), false
}

// listCursor is the row where the open list's cursor is, -1 for none.
func (m *model) listCursor() int {
	rows, _ := m.hitRows()
	for _, row := range rows {
		for loc := hitRE.FindStringIndex(row); loc != nil; loc = hitRE.FindStringIndex(row) {
			if h, ok := hitIn(row[loc[0]:]); ok && h.kind != hitPrompt && h.at == 1 {
				return h.i
			}
			row = row[loc[1]:]
		}
	}
	return -1
}

// press is a key that a click stands for. What keybindings.json makes of the
// key does not count.
func (m *model) press(key tea.KeyMsg) tea.Cmd {
	m.freshKeys()
	m.aside.keys.looked = time.Now() // not again below
	bound, draft := m.keymap, m.draftState()
	m.keymap = nil
	_, cmd := m.update(key)
	m.keymap = bound
	m.noteDraft(draft, key)
	return cmd
}

// pathsListed reports that the list above a "!" line has the arrow keys.
func (m *model) pathsListed() bool {
	_, open := m.openPanel()
	return !open && !m.questionReady() && m.histSearch == nil && m.shellMode && m.shellAid.open()
}

// wheelList moves the cursor of the list under the mouse, or the text of a
// sheet that has no list.
func (m *model) wheelList(msg tea.MouseMsg) (tea.Cmd, bool) {
	if m.info != nil && m.info.speed != nil && m.overlay == nil {
		return nil, false // it moves the conversation, to try the speed
	}
	_, open := m.openPanel()
	open = open || m.overlay != nil
	if !open && !m.questionReady() && !m.menuOpen && !m.mentionOpen && m.histSearch == nil && !m.pathsListed() || m.overlay == nil && msg.Y < m.viewportHeight() {
		return nil, false
	}
	rows, _ := m.hitRows()
	if msg.Y >= len(rows) {
		return nil, false
	}
	if h, ok := hitIn(rows[msg.Y]); !ok || h.kind == hitPrompt {
		return m.wheelText(msg)
	}
	if m.sliding() {
		return nil, true
	}
	key := tea.KeyMsg{Type: tea.KeyDown}
	if msg.Button == tea.MouseButtonWheelUp {
		// Not out of the list: ↑ on the first row of some goes elsewhere.
		if key.Type = tea.KeyUp; m.listCursor() <= 0 {
			return nil, true
		}
	}
	return m.press(key), true
}

// wheelText scrolls the sheet under the mouse when it is a text: that of /btw,
// /status and the like, and the preview of /resume.
func (m *model) wheelText(msg tea.MouseMsg) (tea.Cmd, bool) {
	if m.info == nil && (m.resumePanel == nil || m.resumePanel.look.preview == nil) || m.listCursor() >= 0 {
		return nil, false
	}
	key := tea.KeyMsg{Type: tea.KeyDown}
	if msg.Button == tea.MouseButtonWheelUp {
		key.Type = tea.KeyUp
	}
	cmds := make([]tea.Cmd, m.wheelLines())
	for i := range cmds {
		cmds[i] = m.press(key)
	}
	return tea.Batch(cmds...), true
}

// promptUsable is how many cells a row of the prompt holds.
func (m *model) promptUsable() int {
	if m.input.Width < 1 {
		return m.contentWidth() - 4 // the size is not known yet
	}
	return m.input.Width
}

// promptHits marks the rows of a line of the prompt.
func (m *model) promptHits(rows []string, line int, text string) []string {
	if m.styles.clean == nil && m.spelling == nil {
		return rows
	}
	texts, _, _ := wrapWithCursor(strings.ReplaceAll(text, "\t", " "), 0, m.promptUsable())
	rows = m.underline(rows, line, text, texts)
	if m.styles.clean == nil || m.histSearch != nil {
		return rows
	}
	at := 0
	out := make([]string, len(rows))
	for i := range rows {
		out[i] = hitMark(hitPrompt, line, at) + rows[i]
		if i < len(texts) {
			at += utf8.RuneCountInString(texts[i])
		}
	}
	return out
}

// clickPrompt puts the cursor where the prompt was clicked: h is the row, x
// the column on the screen.
func (m *model) clickPrompt(h rowHit, x int) {
	lines := m.inputLines()
	if h.i >= len(lines) {
		return
	}
	m.panelFocus, m.bgFocus = false, false
	line := lines[h.i]
	texts, _, _ := wrapWithCursor(strings.ReplaceAll(line, "\t", " "), 0, m.promptUsable())
	pos, from := utf8.RuneCountInString(line), 0
	for i, text := range texts {
		n := utf8.RuneCountInString(text)
		if from == h.at && n > 0 {
			pos = from + runesTo(text, x-ansi.StringWidth(m.input.Prompt))
			if pos == from+n && i < len(texts)-1 {
				pos-- // the place behind it is the start of the next row
			}
			break
		}
		from += n
	}
	pos = outOfToken(line, pos)
	m.pasteHead, m.pasteTail = append([]string(nil), lines[:h.i]...), append([]string(nil), lines[h.i+1:]...)
	m.editRow(line, pos)
	m.syncMenus()
}

// runesTo counts the runes of text before column col.
func runesTo(text string, col int) int {
	n, at := 0, 0
	for _, g := range graphemesOf(text) {
		if at += ansi.StringWidth(g); at > col {
			break
		}
		n += utf8.RuneCountInString(g)
	}
	return n
}

// outOfToken moves a place inside "[Pasted text #1 +20 lines]" or a picture's
// token behind it: the cursor takes them as one character.
func outOfToken(line string, pos int) int {
	for _, re := range []*lazyregexp.Regexp{pasteTokenRE, imageTokenRE} {
		for _, loc := range re.FindAllStringIndex(line, -1) {
			from, to := utf8.RuneCountInString(line[:loc[0]]), utf8.RuneCountInString(line[:loc[1]])
			if pos > from && pos < to {
				return to
			}
		}
	}
	return pos
}
