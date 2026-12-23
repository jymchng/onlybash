package tui

// Vim keys in the TUI (PRD-079): vim.go's editor joined to the prompt, the
// footer, /config and the free-text row of a question. With the setting off
// m.vim is nil and none of this runs.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

// vimPrompt is vim mode switched on.
type vimPrompt struct {
	*vimEditor
	remap vimRemap
	seen  string // the text as the last NORMAL key left it
}

// setEditorMode switches between "vim" and normal. The draft stays.
func (m *model) setEditorMode(mode string) {
	m.vim = nil
	if mode == "vim" {
		m.vim = &vimPrompt{vimEditor: newVimEditor(nil), remap: newVimRemap(m.opts.VimRemaps)}
		m.vim.insert.before = vimSnap{text: strings.Join(m.inputLines(), "\n")}
	}
}

// saveEditorMode writes the setting; a variable for tests.
var saveEditorMode = func(mode string) error { return config.SetSetting("editorMode", mode) }

func (m model) editorMode() string {
	if m.vim != nil {
		return "vim"
	}
	return "normal"
}

// toggleEditorMode is /config's Editor mode.
func (m *model) toggleEditorMode() tea.Cmd {
	mode := "vim"
	if m.vim != nil {
		mode = "normal"
	}
	m.setEditorMode(mode)
	if err := saveEditorMode(mode); err != nil {
		m.toast, m.toastUntil = "Editor mode not saved: "+err.Error(), time.Now().Add(5*time.Second)
	}
	return m.refreshStatusLine()
}

// vimCells splits a text into the editor's cells.
func vimCells(s string, pastes map[int]string) []string {
	var out []string
	plain := func(s string) {
		for i := 0; i < len(s); {
			if s[i] < utf8.RuneSelf && (i+1 == len(s) || s[i+1] < utf8.RuneSelf) {
				out = append(out, s[i:i+1])
				i++
				continue
			}
			// Up to where two plain characters follow each other again.
			end := i + 1
			for end < len(s) && s[end] != '\n' && !(s[end] < utf8.RuneSelf && (end+1 == len(s) || s[end+1] < utf8.RuneSelf)) {
				end++
			}
			out = append(out, graphemesOf(s[i:end])...)
			i = end
		}
	}
	from := 0
	if len(pastes) > 0 {
		for _, loc := range pasteTokenRE.FindAllStringSubmatchIndex(s, -1) {
			id, _ := strconv.Atoi(s[loc[2]:loc[3]])
			if _, ok := pastes[id]; ok {
				plain(s[from:loc[0]])
				out = append(out, s[loc[0]:loc[1]])
				from = loc[1]
			}
		}
	}
	plain(s[from:])
	return out
}

// vimLoad gives the editor the prompt as it is now.
func (m *model) vimLoad() {
	pastes := m.pastes
	m.vim.split = func(s string) []string { return vimCells(s, pastes) }
	pos := m.input.Position()
	for _, l := range m.pasteHead {
		pos += utf8.RuneCountInString(l) + 1
	}
	m.vim.load(strings.Join(m.inputLines(), "\n"), pos)
}

// vimStore puts the editor's text and cursor back in the prompt.
func (m *model) vimStore() {
	v := m.vim
	row := 0
	for _, c := range v.cells[:v.cur] {
		if c == "\n" {
			row++
		}
	}
	lines := strings.Split(v.text(), "\n")
	before := strings.Join(v.cells[v.lineStart(v.cur):v.cur], "")
	m.pasteHead = append([]string(nil), lines[:row]...)
	m.pasteTail = append([]string(nil), lines[row+1:]...)
	// The input field shows a tab as four spaces.
	m.editRow(lines[row], utf8.RuneCountInString(strings.ReplaceAll(before, "\t", "    ")))
}

// vimKey takes one key of the prompt. It reports whether the key is done
// with; otherwise the key it returns goes on to the TUI's own handling.
func (m *model) vimKey(msg tea.KeyMsg) (tea.KeyMsg, tea.Cmd, bool) {
	v, key, was := m.vim, msg.String(), m.vim.mode
	if v.mode == vimInsert {
		switch {
		case key == "esc" && !m.menuOpen && !m.showHelp:
			m.vimLoad()
		case len(v.remap.seqs) > 0 && msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) == 1 && v.remap.see(string(msg.Runes), time.Now()):
			m.vimLoad()
			if v.cur > 0 { // the first of the two was typed
				v.replace(v.cur-1, v.cur, nil)
				v.cur--
			}
		default:
			if msg.Type != tea.KeyRunes {
				v.remap.first = ""
			}
			return msg, nil, false
		}
		v.leaveInsert()
		m.vimStore()
		v.seen = v.text()
		m.mentionOpen = false
		return msg, m.refreshStatusLine(), true
	}

	if key == "esc" {
		if len(v.pend) == 0 && !v.visual() {
			return msg, nil, false // interrupts, closes the help, and so on
		}
		v.pend = nil
		if v.visual() {
			v.mode = vimNormal
		}
		return msg, m.refreshStatusLine(), true
	}
	k, typed := "", true
	switch {
	case msg.Type == tea.KeySpace, msg.Type == tea.KeyRunes && string(msg.Runes) == " ":
		k = " "
	case msg.Type == tea.KeyRunes && !msg.Alt:
		k = string(msg.Runes)
	default:
		typed = false
		k = map[string]string{"left": "h", "right": "l", "up": "k", "down": "j", "home": "0", "end": "$", "backspace": "h", "delete": "x"}[key]
	}
	if k == "" {
		if len(v.pend) > 0 {
			v.pend = nil
			if key == "enter" {
				return msg, nil, true // ends the command, does not send
			}
		}
		return msg, nil, false
	}
	m.vimLoad()
	waits := len(v.pend) > 0 && strings.Contains("fFtTr", v.pend[len(v.pend)-1])
	if waits && !typed {
		v.pend = nil // not a character to look for
		return msg, nil, true
	}
	if k == " " && !waits {
		k = "l"
	}
	if len(v.pend) == 0 && !v.visual() {
		start, end := v.lineStart(v.cur), v.lineEnd(v.cur)
		switch {
		case key == "left" && len(v.cells) == 0:
			return msg, nil, false // the agent hub
		case k == "k" && start == 0:
			return tea.KeyMsg{Type: tea.KeyUp}, nil, false // history
		case k == "j" && end == len(v.cells):
			return tea.KeyMsg{Type: tea.KeyDown}, nil, false
		case k == "?":
			m.showHelp = !m.showHelp
			return msg, nil, true
		case k == "/":
			m.openHistorySearch()
			m.histSearch.vim = true
			return msg, nil, true
		}
	}
	if text := v.text(); text != v.seen {
		// ctrl+w, a paste or the history changed it: a step of its own.
		v.pushUndo(vimSnap{v.seen, 0})
	}
	v.key(k)
	m.vimStore()
	v.seen = v.text()
	if v.mode != was {
		return msg, m.refreshStatusLine(), true
	}
	return msg, nil, true
}

// vimSettle follows whatever else changed the prompt: it keeps the cursor on
// a character, and starts afresh once a prompt was sent.
func (m *model) vimSettle(msg tea.Msg) {
	v := m.vim
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyEnter && m.input.Value() == "" && len(m.pasteHead)+len(m.pasteTail) == 0 {
		v.forget()
		v.seen = ""
		return
	}
	if v.mode == vimInsert {
		return
	}
	m.menuOpen, m.mentionOpen = false, false
	m.vimLoad()
	at := v.cur
	if v.clamp(); v.cur != at {
		m.vimStore()
	}
}

// vimTakesText reports that a burst of keys is only typed text.
func (m model) vimTakesText(runes []rune) bool {
	if m.vim.mode != vimInsert {
		return false
	}
	for seq := range m.vim.remap.seqs {
		if first, _ := utf8.DecodeRuneInString(seq); strings.ContainsRune(string(runes), first) {
			return false
		}
	}
	return true
}

// vimIndicator is the mode in the footer. As in Vim, NORMAL shows none.
func (m model) vimIndicator() string {
	if m.vim == nil || m.vim.mode == vimNormal || m.opts.HideVimIndicator {
		return ""
	}
	return "-- " + m.vim.mode.String() + " --"
}

func (m model) vimSelecting() bool { return m.vim != nil && m.vim.visual() }

// vimPaintLines draws whole prompt lines with the selection in them. first
// is the number of the first one in the prompt.
func (m model) vimPaintLines(lines []string, first int) []string {
	if !m.vimSelecting() {
		return lines
	}
	off := 0
	for _, l := range m.inputLines()[:first] {
		off += utf8.RuneCountInString(l) + 1
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = m.vimPaint(l, off, true, -1)
		off += utf8.RuneCountInString(l) + 1
	}
	return out
}

// vimWrap is wrapInput for the edited line while text is selected.
func (m model) vimWrap(prompt string, usable int) ([]string, int) {
	value, pos := m.input.Value(), m.input.Position()
	rows, cursorRow, _ := wrapWithCursor(value, pos, usable)
	off := 0
	for _, l := range m.pasteHead {
		off += utf8.RuneCountInString(l) + 1
	}
	pos += off
	for i, r := range rows {
		n := utf8.RuneCountInString(r)
		rows[i] = m.vimPaint(r, off, value == "", pos)
		off += n
	}
	rows[0] = prompt + rows[0]
	return rows, cursorRow
}

// vimPaint draws one row, which begins at rune off of the prompt, with the
// selection and the cursor (cur, -1 for elsewhere). An empty line that is
// selected shows as one cell.
func (m model) vimPaint(row string, off int, whole bool, cur int) string {
	if m.plain {
		return row
	}
	v := m.vim
	a, b := v.selection()
	from := utf8.RuneCountInString(strings.Join(v.cells[:a], ""))
	to := from + utf8.RuneCountInString(strings.Join(v.cells[a:b], ""))
	if row == "" {
		switch {
		case cur == off:
			return cursorStyle.Render(" ")
		case whole && off >= from && (off < to || off == to && v.mode == vimVisualLine):
			return m.styles.findOther.Render(" ")
		}
		return row
	}
	var out, run strings.Builder
	style := 0 // 0 plain, 1 selected, 2 the cursor
	flush := func() {
		switch {
		case run.Len() == 0:
		case style == 1:
			out.WriteString(m.styles.findOther.Render(run.String()))
		case style == 2:
			out.WriteString(cursorStyle.Render(run.String()))
		default:
			out.WriteString(run.String())
		}
		run.Reset()
	}
	for _, ge := range graphemesOf(row) {
		n, s := utf8.RuneCountInString(ge), 0
		if off >= from && off < to {
			s = 1
		}
		if cur >= off && cur < off+n {
			s = 2
		}
		if s != style {
			flush()
			style = s
		}
		run.WriteString(ge)
		off += n
	}
	flush()
	return out.String()
}

// vimOther is the free-text row of a question under vim mode: it starts in
// INSERT each time it gets the focus.
type vimOther struct {
	*vimEditor
	tab int
}

// vimOtherKey edits the free-text row. false leaves the key to the dialog:
// esc in NORMAL mode, which cancels, and the keys that move between rows.
func (m *model) vimOtherKey(msg tea.KeyMsg) bool {
	s := m.question
	if m.vim == nil || s.tab >= len(s.questions) || s.otherRow(s.tab) < 0 || s.cursor[s.tab] != s.otherRow(s.tab) {
		s.vim = nil
		return false
	}
	if s.vim == nil || s.vim.tab != s.tab {
		s.vim = &vimOther{vimEditor: newVimEditor(func(t string) []string { return vimCells(t, nil) }), tab: s.tab}
		s.vim.load(s.other[s.tab], utf8.RuneCountInString(s.other[s.tab]))
		s.vim.insert.before = s.vim.snap()
	}
	v := s.vim
	if v.mode == vimInsert {
		switch {
		case msg.Type == tea.KeyEsc:
			v.leaveInsert()
		case msg.Type == tea.KeyBackspace:
			if v.cur > 0 {
				v.replace(v.cur-1, v.cur, nil)
				v.cur--
			}
		case (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt:
			t := string(msg.Runes)
			if t == "" {
				t = " "
			}
			v.insertText(vimOneLine(t))
		default:
			return false
		}
	} else {
		switch {
		case msg.Type == tea.KeyEsc:
			if len(v.pend) == 0 && !v.visual() {
				return false
			}
			v.pend = nil
			v.mode = vimNormal
		case msg.Paste:
			v.insertText(vimOneLine(string(msg.Runes)))
			v.clamp()
		case msg.Type == tea.KeyBackspace:
			v.key("h")
		case msg.Type == tea.KeyDelete:
			v.key("x")
		case msg.Type == tea.KeySpace, msg.Type == tea.KeyRunes && !msg.Alt:
			k := string(msg.Runes)
			if k == "" {
				k = " "
			}
			if k == " " && (len(v.pend) == 0 || !strings.Contains("fFtTr", v.pend[len(v.pend)-1])) {
				k = "l"
			}
			v.key(k)
			if t := v.text(); strings.Contains(t, "\n") { // o, O: the answer is one line
				v.load(vimOneLine(t), v.pos())
			}
		default:
			v.pend = nil
			return false
		}
	}
	s.other[s.tab] = v.text()
	if q := s.questions[s.tab]; q.MultiSelect {
		s.picked[s.tab][s.otherRow(s.tab)] = strings.TrimSpace(s.other[s.tab]) != ""
	}
	return true
}

func vimOneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// vimOtherText draws the row with its cursor, and what esc does.
func (s *questionSheet) vimOtherText() (text, esc string) {
	v := s.vim
	esc = "esc for NORMAL mode"
	if v.mode != vimInsert {
		esc = "esc to cancel"
	}
	return fmt.Sprintf("%s█%s", strings.Join(v.cells[:v.cur], ""), strings.Join(v.cells[v.cur:], "")), esc
}
