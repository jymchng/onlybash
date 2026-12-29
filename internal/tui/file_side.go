package tui

// A file of the project beside the conversation, in the place of /diff's
// panel (diff_side.go): a click on its path in an answer opens it.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// fileMost is how much of a file is shown.
const fileMost = 2 << 20

// fileView is the file. f holds its lines as those of a patch, each behind a
// blank, so that they get the same colours.
type fileView struct {
	name    string // as the answer has it
	line    int    // the one that was named, 0 for none
	f       diffFile
	note    string
	loading bool
	focus   bool // it has the arrow keys
	nth     int  // which of the paths on the screen Ctrl+X F opened, from 1

	at, sub int  // the line at the top, and the first of its rows that is seen
	placed  bool // at was set for line
}

type fileReadMsg struct {
	view *fileView
	f    diffFile
	cut  bool
	err  error
}

// openFile shows a file beside the conversation.
func (m *model) openFile(file, name string, line int) tea.Cmd {
	s := m.side
	v := &fileView{name: name, line: line, loading: true, focus: true}
	s.file = v
	if s.plan != nil {
		s.plan.open, s.plan.focus = false, false
	}
	m.panelFocus, m.bgFocus = false, false
	return tea.Batch(m.fitWindow(s.window, m.height), func() tea.Msg {
		msg := fileReadMsg{view: v}
		msg.f.path = file
		msg.f.lines, msg.cut, msg.err = readLines(file)
		msg.f.scan() // here, as a long file takes a while
		return msg
	})
}

func readLines(file string) (lines []string, cut bool, err error) {
	r, err := os.Open(file)
	if err != nil {
		return nil, false, err
	}
	defer r.Close()
	if info, err := r.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, false, errors.Join(err, errors.New("not a file"))
	}
	data, err := io.ReadAll(io.LimitReader(r, fileMost+1))
	if err != nil {
		return nil, false, err
	}
	if cut = len(data) > fileMost; cut {
		data = data[:bytes.LastIndexByte(data[:fileMost], '\n')+1]
	}
	if head := data[:min(len(data), 8000)]; bytes.IndexByte(head, 0) >= 0 {
		return nil, false, errNoText
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil, cut, nil
	}
	lines = strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = " " + strings.ToValidUTF8(l, string(utf8.RuneError))
	}
	return lines, cut, nil
}

var errNoText = errors.New("no text")

// fileRead takes over what was read.
func (m *model) fileRead(msg fileReadMsg) {
	v := msg.view
	v.loading, v.f, v.note = false, msg.f, ""
	switch {
	case errors.Is(msg.err, errNoText):
		v.note = i18n.T("This file holds no text.")
	case msg.err != nil:
		v.note = i18n.T("Could not read it. ") + m.errText(msg.err, "")
	case len(msg.f.lines) == 0 && !msg.cut:
		v.note = i18n.T("The file is empty.")
	case msg.cut:
		v.note = i18n.T("Too long to show: only its start is here.")
	}
}

// closeFile gives the place back, to /diff's panel if that was there.
func (m *model) closeFile() tea.Cmd {
	m.side.file = nil
	return m.fitWindow(m.side.window, m.height)
}

// fileKey takes the keys while the file has them: any other key goes to the
// prompt, and the arrow keys with it.
func (m *model) fileKey(key string) (tea.Cmd, bool) {
	v := m.side.file
	page := max(1, m.height-4)
	by, always := 0, true
	switch key {
	case "ctrl+up", "alt+up":
		by = -1
	case "ctrl+down", "alt+down":
		by = 1
	default:
		always = false
	}
	if !always {
		if !v.focus {
			return nil, false
		}
		switch key {
		case "esc":
			return m.closeFile(), true
		case "up":
			by = -1
		case "down":
			by = 1
		case "pgup":
			by = -page
		case "pgdown":
			by = page
		case "home":
			v.at, v.sub = 0, 0
		case "end":
			v.at, v.sub = m.fileEnd()
		default:
			v.focus = false
			return nil, false
		}
	}
	m.scrollFile(by)
	return nil, true
}

// fileMouse takes the mouse over the file.
func (m *model) fileMouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.scrollFile(-m.wheelLines())
	case tea.MouseButtonWheelDown:
		m.scrollFile(m.wheelLines())
	case tea.MouseButtonLeft:
		if msg.Y == 0 && m.side.window-msg.X <= 3 {
			return m.closeFile()
		}
		m.side.file.focus = true
	}
	return nil
}

// fileRoom is how many rows of the file are seen, below the two of the head.
func (m *model) fileRoom() int {
	n := m.height - 2
	if v := m.side.file; v.note != "" || v.line > len(v.f.lines) {
		n--
	}
	return max(1, n)
}

// fileEnd is where the last rows of the file fill the panel.
func (m *model) fileEnd() (at, sub int) {
	room := m.fileRoom()
	for at = len(m.side.file.f.lines) - 1; at >= 0; at-- {
		n := len(m.fileRows(at))
		if n >= room {
			return at, n - room
		}
		room -= n
	}
	return 0, 0
}

// scrollFile moves the file by rows. Only the lines on the way are laid out:
// for the whole of a long file that takes seconds.
func (m *model) scrollFile(by int) {
	v := m.side.file
	for ; by < 0 && (v.at > 0 || v.sub > 0); by++ {
		if v.sub--; v.sub < 0 {
			v.at--
			v.sub = len(m.fileRows(v.at)) - 1
		}
	}
	for ; by > 0 && v.at < len(v.f.lines); by-- {
		if v.sub++; v.sub >= len(m.fileRows(v.at)) {
			v.at, v.sub = v.at+1, 0
		}
	}
	m.keepFile()
}

// keepFile stops at the end of the file.
func (m *model) keepFile() {
	v := m.side.file
	if at, sub := m.fileEnd(); v.at > at || v.at == at && v.sub > sub {
		v.at, v.sub = at, sub
	}
}

// fileRows are the rows of a line, the first with its number.
func (m *model) fileRows(i int) []string {
	v := m.side.file
	digits := len(strconv.Itoa(len(v.f.lines)))
	number := strconv.Itoa(i + 1)
	number = strings.Repeat(" ", digits-len(number)) + number
	mark := "  "
	if i+1 == v.line {
		mark, number = m.styles.accent.Render("❯ "), m.styles.accent.Render(number)
	} else {
		number = m.styles.dim.Render(number)
	}
	rows := m.fileLine(&v.f, i, max(8, m.side.window-m.width-2-digits-3))
	if len(rows) == 0 {
		rows = []string{""}
	}
	for k, l := range rows {
		if k > 0 {
			mark, number = "  ", strings.Repeat(" ", digits)
		}
		rows[k] = mark + number + " " + l
	}
	return rows
}

// fileLine draws a line in rows of at most width cells. Control characters
// are written out.
func (m *model) fileLine(f *diffFile, i, width int) []string {
	l := f.lines[i][1:]
	if len(l) > mdLine { // more than a window holds
		l = strings.ToValidUTF8(l[:mdLine], "")
	}
	p := mdInline{s: termtext.Printable(strings.ReplaceAll(strings.TrimSuffix(l, "\r"), "\t", "    ")), raw: true}
	if f.code != nil {
		p.lang, p.in = f.code.lang, f.code.starts[i]
	}
	return p.rows(pensOf(m.styles), width)
}

func (m *model) drawFile(p *sidePage) {
	v, dim := m.side.file, m.styles.dim
	title := v.name
	if v.line > 0 {
		title += ":" + strconv.Itoa(v.line)
	}
	p.spread(m.styles.bold.Render(shownText(title)), "✕", sideClose, 0)
	keys := i18n.T("↑/↓ pgup/pgdn to scroll · esc to close")
	if !v.focus {
		keys = i18n.T("ctrl+↑/↓ to scroll · click it for ↑/↓ and esc")
	}
	p.say(dim.Render(keys))
	switch {
	case v.loading:
		p.say(dim.Render(i18n.T("Reading…")))
		return
	case v.note != "":
		for l := range strings.SplitSeq(ansi.Wordwrap(v.note, p.width, ""), "\n") {
			p.say(m.styles.yellow.Render(l))
		}
	case v.line > len(v.f.lines):
		p.say(m.styles.yellow.Render(i18n.N(len(v.f.lines), "It has %d line now.", "It has %d lines now.")))
	}
	if !v.placed {
		v.placed = true
		if v.line > 0 && len(v.f.lines) > 0 {
			v.at = min(v.line, len(v.f.lines)) - 1
			m.scrollFile(-m.fileRoom() / 3)
		}
	}
	m.keepFile()
	skip := v.sub
	for i := v.at; i < len(v.f.lines) && len(p.rows) < p.height; i++ {
		rows := m.fileRows(i)
		for _, r := range rows[min(skip, len(rows)-1):] {
			if len(p.rows) < p.height {
				p.say(r)
			}
		}
		skip = 0
	}
}
