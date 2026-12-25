package tui

// /diff: the changed files with their counts, in place of the prompt box;
// enter opens one. After Claude Code's diff dialog.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/termtext"
)

// What has the keys in the panel.
const (
	diffOnList   = iota
	diffOnSource // the picker of a turn
	diffOnFile   // an open file
	diffOnAsk    // its ask button
)

// diffTurn is a prompt whose turn changed files.
type diffTurn struct {
	task, text string
}

type diffPanel struct {
	_       [0]func()
	seq     int // of the last read; an older answer does not count
	loading bool
	err     string

	repos []string
	tab   int
	base  string
	turns []diffTurn
	turn  int // in turns, -1: the working tree

	files []diffFile
	note  string
	cut   bool
	noise bool // test and generated files are listed

	focus  int
	sel    int
	source int // the row of the open picker, 0: the working tree
	scroll int
	chord  bool // ctrl+x came before
	asked  string
}

// diffReadMsg is what one read of the panel found.
type diffReadMsg struct {
	_     [0]func()
	seq   int
	repos []string
	base  string
	turns []diffTurn
	files []diffFile
	note  string
	cut   bool
	err   error
}

func (m *model) diffCommand() tea.Cmd {
	m.diff = &diffPanel{turn: -1}
	m.panelFocus = false
	return m.readDiff()
}

// readDiff reads what the panel is set to show.
func (m *model) readDiff() tea.Cmd {
	d := m.diff
	m.diffSeq++
	d.seq, d.loading, d.err = m.diffSeq, true, ""
	seq, repos, tab, base, turn := d.seq, d.repos, d.tab, d.base, d.turn
	turns, added := d.turns, slices.Clone(m.opts.AddDirs)
	c, session := m.opts.Client, m.sessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
		defer cancel()
		out := diffReadMsg{seq: seq, repos: repos, base: base, turns: turns}
		if repos == nil {
			dir, err := os.Getwd()
			if err != nil {
				out.err = err
				return out
			}
			out.repos = diffRepositories(ctx, dir, added)
			out.turns = diffTurns(ctx, c, session)
		}
		if len(out.repos) == 0 {
			return out
		}
		if out.base == "" {
			out.base = diffBaseOf(out.repos[tab])
		}
		switch {
		case turn >= 0:
			out.fromSession(ctx, c, session, turns[turn].task)
		case out.base == diffSession && tab == 0:
			out.fromSession(ctx, c, session, "")
		case out.base == diffSession:
			out.note = "Only the conversation's own project has snapshots of its files."
		default:
			out.files, out.note, out.cut, out.err = readRepository(ctx, out.repos[tab], out.base)
		}
		return out
	}
}

// fromSession has the daemon compare its snapshots.
func (r *diffReadMsg) fromSession(ctx context.Context, c *client.Client, session, task string) {
	if c == nil || session == "" {
		r.note = "This conversation has changed nothing yet."
		return
	}
	got, err := c.SessionDiff(ctx, session, task)
	if err != nil {
		r.err = err
		return
	}
	r.files, r.cut = parsePatch(got.Patch), got.Cut
	if got.Reason != "" {
		r.note = "Not known: " + got.Reason
	}
}

// diffTurns are the prompts whose turns changed files, the oldest first.
func diffTurns(ctx context.Context, c *client.Client, session string) (turns []diffTurn) {
	if c == nil || session == "" {
		return nil
	}
	info, err := c.RewindInfo(ctx, session)
	if err != nil {
		return nil // an older daemon: the working tree alone
	}
	for _, p := range info.Prompts {
		if p.Files > 0 && p.TaskID != "" {
			turns = append(turns, diffTurn{task: p.TaskID, text: firstLine(p.Text)})
		}
	}
	return turns
}

// diffRead takes over what was read.
func (m *model) diffRead(msg diffReadMsg) {
	d := m.diff
	if d == nil || d.seq != msg.seq {
		return
	}
	if msg.err == nil && len(msg.repos) == 0 {
		m.diff = nil
		m.sessionReply("/diff", "Not a git repository: nothing to diff.", false)
		return
	}
	d.loading, d.repos, d.base, d.turns = false, msg.repos, msg.base, msg.turns
	d.files, d.note, d.cut = msg.files, msg.note, msg.cut
	d.sel, d.scroll = 0, 0
	if msg.err != nil {
		d.err = m.errText(msg.err, "/diff")
	}
}

// rows are the files the list shows, as places in files; the last row of a
// folded list, -1, stands for the hidden ones.
func (d *diffPanel) rows() []int {
	var shown, hidden []int
	for i := range d.files {
		if diffNoise(d.files[i].path) {
			hidden = append(hidden, i)
		} else {
			shown = append(shown, i)
		}
	}
	switch {
	case len(hidden) == 0:
		return shown
	case d.noise:
		return append(append(shown, -1), hidden...)
	}
	return append(shown, -1)
}

func (d *diffPanel) file() *diffFile {
	rows := d.rows()
	if d.sel >= len(rows) || rows[d.sel] < 0 {
		return nil
	}
	return &d.files[rows[d.sel]]
}

// diffRoom is how many rows a list or a file gets.
func (m *model) diffRoom() int { return max(3, min(m.height-14, 40)) }

func (m *model) handleDiffKey(msg tea.KeyMsg) tea.Cmd {
	d, key := m.diff, msg.String()
	chord := d.chord
	d.chord = key == "ctrl+x"
	if key == "ctrl+c" || key == "q" {
		m.diff = nil
		return nil
	}
	if chord && (key == "b" || key == "ctrl+b") && !d.loading {
		if d.turn >= 0 || len(d.repos) == 0 {
			return nil // a turn is compared with nothing else
		}
		d.base = diffBases[(slices.Index(diffBases, d.base)+1)%len(diffBases)]
		d.focus = diffOnList
		if err := keepDiffBase(d.repos[d.tab], d.base); err != nil {
			m.say("Not kept for this repository: " + err.Error())
		}
		return m.readDiff()
	}
	switch d.focus {
	case diffOnFile, diffOnAsk:
		m.diffFileKey(key)
		return nil
	case diffOnSource:
		return m.diffSourceKey(key)
	}
	rows := d.rows()
	switch key {
	case "esc":
		m.diff = nil
	case "up", "k":
		d.sel = max(0, d.sel-1)
	case "down", "j":
		d.sel = max(0, min(len(rows)-1, d.sel+1))
	case "pgup":
		d.sel = max(0, d.sel-m.diffRoom())
	case "pgdown":
		d.sel = max(0, min(len(rows)-1, d.sel+m.diffRoom()))
	case "home":
		d.sel = 0
	case "end":
		d.sel = max(0, len(rows)-1)
	case "tab":
		if len(d.turns) > 0 {
			d.focus, d.source = diffOnSource, d.turn+1
		}
	case "left", "right":
		if n := len(d.repos); n > 1 && !d.loading {
			step := 1
			if key == "left" {
				step = n - 1
			}
			d.tab, d.base, d.turn = (d.tab+step)%n, "", -1
			return m.readDiff()
		}
	case "enter":
		if d.loading || d.sel >= len(rows) {
			return nil
		}
		if rows[d.sel] < 0 {
			d.noise = !d.noise
			return nil
		}
		d.focus, d.scroll = diffOnFile, 0
	}
	return nil
}

func (m *model) diffSourceKey(key string) tea.Cmd {
	d := m.diff
	switch key {
	case "esc", "tab":
		d.focus = diffOnList
	case "up", "k":
		d.source = max(0, d.source-1)
	case "down", "j":
		d.source = min(len(d.turns), d.source+1)
	case "enter":
		d.focus, d.turn = diffOnList, d.source-1
		if d.turn >= 0 && d.tab != 0 { // the turns' snapshots are of the first
			d.tab, d.base = 0, ""
		}
		return m.readDiff()
	}
	return nil
}

func (m *model) diffFileKey(key string) {
	d := m.diff
	f := d.file()
	if f == nil {
		d.focus = diffOnList
		return
	}
	room := m.diffRoom()
	last := max(0, len(f.lines)-room)
	switch key {
	case "esc":
		d.focus = diffOnList
	case "up", "k":
		d.scroll = max(0, d.scroll-1)
	case "down", "j":
		d.scroll = min(last, d.scroll+1)
	case "pgup":
		d.scroll = max(0, d.scroll-room)
	case "pgdown", " ":
		d.scroll = min(last, d.scroll+room)
	case "home":
		d.scroll = 0
	case "end":
		d.scroll = last
	case "tab":
		if d.turn < 0 && d.focus == diffOnFile {
			d.focus = diffOnAsk
		} else {
			d.focus = diffOnFile
		}
	case "enter":
		if d.focus == diffOnAsk {
			m.askAboutDiff(f)
			d.focus = diffOnFile
		}
	}
}

// askAboutDiff puts a file's changes into the prompt, as a pasted text that
// can be seen and deleted there. It replaces another file's.
func (m *model) askAboutDiff(f *diffFile) {
	d := m.diff
	if d.asked == f.path {
		return
	}
	text := "Changes of " + f.path + " in " + d.repos[d.tab] + ":\n" + f.text()
	if old := m.diffPaste; old > 0 && m.pasteIDs()[old] {
		token := pasteToken(old, m.pastes[old])
		m.pastes[old] = text
		s := m.draftState()
		s.before = strings.Replace(s.before, token, pasteToken(old, text), 1)
		s.after = strings.Replace(s.after, token, pasteToken(old, text), 1)
		m.pasteHead = nil
		m.setLiveLine(s.before, s.after)
	} else {
		if m.pastes == nil {
			m.pastes = map[int]string{}
		}
		m.pasteSeq++
		m.pastes[m.pasteSeq], m.diffPaste = text, m.pasteSeq
		rs := []rune(m.input.Value())
		cur := min(m.input.Position(), len(rs))
		m.setLiveLine(string(rs[:cur])+pasteToken(m.pasteSeq, text)+" ", string(rs[cur:]))
	}
	d.asked = f.path
}

func (d *diffPanel) title() string {
	if d.turn >= 0 {
		return "Changes of one turn"
	}
	switch d.base {
	case diffSession:
		return "Changes since this conversation began"
	case diffBranch:
		return "Changes of this branch"
	case diffUncommitted:
		return "Uncommitted changes"
	}
	return "Changes"
}

func (m *model) renderDiffPanel(width int) string {
	st, d := m.styles, m.diff
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	line := cutLines(&b, "  ", max(10, width-4))
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	title := st.bold.Render(d.title())
	if d.note != "" && len(d.files) > 0 {
		title += st.dim.Render(" · " + termtext.Printable(d.note))
	}
	line(title)
	if len(d.repos) > 1 {
		names := make([]string, len(d.repos))
		for i, r := range d.repos {
			names[i] = " " + showPath(filepath.Base(r)) + " "
			if i == d.tab {
				names[i] = st.bold.Render("[" + showPath(filepath.Base(r)) + "]")
			}
		}
		line(strings.Join(names, " "))
	}
	if len(d.turns) > 0 {
		m.renderDiffSource(line)
	}
	b.WriteString("\n")
	f := d.file()
	open := d.focus == diffOnFile || d.focus == diffOnAsk
	switch {
	case d.loading:
		line(st.dim.Render("Reading the changes…"))
	case d.err != "":
		line(st.red.Render(d.err))
	case d.focus == diffOnSource:
	case open && f != nil:
		m.renderDiffFile(line, f, max(10, width-4))
	case len(d.files) == 0:
		text := d.note
		if !strings.HasSuffix(text, ".") && !strings.HasPrefix(text, "Not known") {
			text = "No changes."
		}
		line(termtext.Printable(text))
	default:
		m.renderDiffList(line)
	}
	b.WriteString("\n")
	for l := range strings.SplitSeq(ansi.Wordwrap(d.hint(), max(10, width-4), ""), "\n") {
		line(st.dim.Render(strings.TrimSpace(l)))
	}
	return b.String()
}

func (d *diffPanel) hint() string {
	switch d.focus {
	case diffOnSource:
		return "↑/↓ to choose · enter to show · esc to go back"
	case diffOnAsk:
		return "enter to put these changes into your prompt · tab to go back"
	case diffOnFile:
		if d.turn < 0 {
			return "↑/↓ to scroll · tab to ask about it · esc to go back"
		}
		return "↑/↓ to scroll · esc to go back"
	}
	hint := "enter to open"
	if len(d.repos) > 1 {
		hint += " · ←/→ repository"
	}
	if len(d.turns) > 0 {
		hint += " · tab for a turn"
	}
	if d.turn < 0 {
		hint += " · ctrl+x b to compare"
	}
	return hint + " · esc to close"
}

func (m *model) renderDiffSource(line func(string)) {
	st, d := m.styles, m.diff
	name := func(i int) string {
		if i < 0 {
			return "Current"
		}
		return fmt.Sprintf("T%d %s", i+1, termtext.Printable(d.turns[i].text))
	}
	if d.focus != diffOnSource {
		line(st.dim.Render("source ") + name(d.turn))
		return
	}
	line(st.dim.Render("source"))
	from, to := window(d.source, len(d.turns)+1, m.diffRoom())
	for i := from; i < to; i++ {
		mark, text := "  ", name(i-1)
		if i == d.source {
			mark, text = "❯ ", st.bold.Render(text)
		}
		line(mark + text)
	}
}

// window is the part of n rows that shows row sel in room rows.
func window(sel, n, room int) (from, to int) {
	from = max(0, min(sel-room/2, n-room))
	return from, min(n, from+room)
}

func (m *model) renderDiffList(line func(string)) {
	st, d := m.styles, m.diff
	rows := d.rows()
	add, del, hidden := 0, 0, 0
	for _, f := range d.files {
		add, del = add+f.add, del+f.del
		if diffNoise(f.path) {
			hidden++
		}
	}
	line(countFiles(len(d.files)) + " changed  " + st.green.Render(fmt.Sprintf("+%d", add)) + " " + st.red.Render(fmt.Sprintf("-%d", del)))
	from, to := window(d.sel, len(rows), m.diffRoom())
	if from > 0 {
		line(st.dim.Render(fmt.Sprintf("  ↑ %d more", from)))
	}
	for i := from; i < to; i++ {
		text := ""
		if rows[i] < 0 {
			text = st.dim.Render(fmt.Sprintf("%s of tests or generated · enter to show", countFiles(hidden)))
			if d.noise {
				text = st.dim.Render("Tests and generated files · enter to hide")
			}
		} else {
			f := &d.files[rows[i]]
			text = fmt.Sprintf("%s %s", st.green.Render(fmt.Sprintf("%5s", fmt.Sprintf("+%d", f.add))), st.red.Render(fmt.Sprintf("%-5s", fmt.Sprintf("-%d", f.del))))
			name := showPath(f.path)
			if i == d.sel {
				name = st.bold.Render(name)
			}
			text += " " + name
			if f.was != "" {
				text += st.dim.Render(" · was " + showPath(f.was))
			} else if f.state != "" {
				text += st.dim.Render(" · " + f.state)
			}
		}
		mark := "  "
		if i == d.sel {
			mark = "❯ "
		}
		line(mark + text)
	}
	if to < len(rows) {
		line(st.dim.Render(fmt.Sprintf("  ↓ %d more", len(rows)-to)))
	}
	if d.cut {
		line(st.yellow.Render("Too much to show: the last files are missing."))
	}
}

func (m *model) renderDiffFile(line func(string), f *diffFile, width int) {
	st, d := m.styles, m.diff
	head := st.bold.Render(showPath(f.path)) + "  " + st.green.Render(fmt.Sprintf("+%d", f.add)) + " " + st.red.Render(fmt.Sprintf("-%d", f.del))
	if d.turn < 0 {
		ask := "ask"
		if d.asked == f.path {
			ask = "asked ✓"
		}
		if d.focus == diffOnAsk {
			ask = st.bold.Render("❯ [" + ask + "]")
		} else {
			ask = st.dim.Render("  [" + ask + "]")
		}
		head = ansi.Truncate(head, max(5, width-ansi.StringWidth(ask)), "…") + ask
	}
	line(head)
	if len(f.lines) == 0 {
		line(st.dim.Render("No text to show" + strings.TrimSuffix(" ("+f.state+")", " ()") + "."))
		return
	}
	to := min(len(f.lines), d.scroll+m.diffRoom())
	for _, l := range f.lines[min(d.scroll, to):to] {
		l = termtext.Printable(strings.ReplaceAll(strings.TrimSuffix(l, "\r"), "\t", "    "))
		switch {
		case strings.HasPrefix(l, "+"):
			l = st.green.Render(l)
		case strings.HasPrefix(l, "-"):
			l = st.red.Render(l)
		case strings.HasPrefix(l, "@@"), strings.HasPrefix(l, `\`):
			l = st.dim.Render(l)
		}
		line(l)
	}
	if n := len(f.lines) - to; n > 0 {
		line(st.dim.Render(fmt.Sprintf("↓ %d more lines", n)))
	}
}
