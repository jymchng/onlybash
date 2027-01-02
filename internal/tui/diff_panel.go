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
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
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
	// Beside the conversation: changes from before it are listed.
	before bool

	focus  int
	sel    int
	source int // the row of the open picker, 0: the working tree
	scroll int
	chord  bool // ctrl+x came before
	asked  string
}

var (
	notInGit    = i18n.Mark("Not a git repository: nothing to diff.")
	diffCutNote = i18n.Mark("Too much to show: the last files are missing.")
)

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

	side bool // for the panel beside the conversation (diff_side.go)
	skip bool // nothing was read
	shut bool // it was closed for good
	took time.Duration
}

func (m *model) diffCommand() tea.Cmd {
	if cmd, ok := m.toggleSide(); ok {
		return cmd
	}
	m.diff = &diffPanel{turn: -1}
	m.panelFocus = false
	return m.readDiff()
}

// readDiff reads what the dialog is set to show.
func (m *model) readDiff() tea.Cmd {
	m.diff.loading, m.diff.err = true, ""
	read := m.diffReader(m.diff, false, false)
	return func() tea.Msg { return *read() }
}

// diffReader reads what d is set to show. The panel beside the conversation
// follows it, and by itself (auto) keeps still while git is in the middle of
// something.
func (m *model) diffReader(d *diffPanel, side, auto bool) func() *diffReadMsg {
	m.side.seq++
	d.seq = m.side.seq
	seq, repos, tab, base, turn := d.seq, d.repos, d.tab, d.base, d.turn
	turns, added := d.turns, slices.Clone(m.opts.AddDirs)
	c, session := m.opts.Client, m.sessionID
	return func() *diffReadMsg {
		ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
		defer cancel()
		out := &diffReadMsg{seq: seq, repos: repos, base: base, turns: turns, side: side}
		if repos == nil {
			dir, err := os.Getwd()
			if err != nil {
				out.err = err
				return out
			}
			out.repos = diffRepositories(ctx, dir, added)
		}
		if len(out.repos) == 0 {
			return out
		}
		root := out.repos[tab]
		if out.skip = auto && gitUnfinished(ctx, root); out.skip {
			return out
		}
		if repos == nil || side {
			out.turns = diffTurns(ctx, c, session)
		}
		if out.base == "" {
			out.base = diffBaseOf(root, side)
		}
		switch {
		case turn >= 0:
			out.fromSession(ctx, c, session, turns[turn].task)
		case out.base == diffSession && side:
			out.files, out.note, out.cut, out.err = readRepository(ctx, root, diffUncommitted)
			out.markBefore(ctx, c, session, root, tab == 0)
		case out.base == diffSession && tab == 0:
			out.fromSession(ctx, c, session, "")
		case out.base == diffSession:
			out.note = i18n.T("Only the conversation's own project has snapshots of its files.")
		default:
			out.files, out.note, out.cut, out.err = readRepository(ctx, root, out.base)
		}
		for i := range out.files {
			out.files[i].scan()
		}
		return out
	}
}

// fromSession has the daemon compare its snapshots.
func (r *diffReadMsg) fromSession(ctx context.Context, c *client.Client, session, task string) {
	if c == nil || session == "" {
		r.note = i18n.T("This conversation has changed nothing yet.")
		return
	}
	got, err := c.SessionDiff(ctx, session, task)
	if err != nil {
		r.err = err
		return
	}
	r.files, r.cut = parsePatch(got.Patch), got.Cut
	switch {
	case got.Reason != "":
		r.note = i18n.T("Not known: ") + got.Reason
	case got.Behind:
		r.note = i18n.T("Without the turn that runs: its files could not be looked at in time.")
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
func (m *model) diffRead(msg diffReadMsg) tea.Cmd {
	if msg.side {
		return m.sideRead(&msg)
	}
	d := m.diff
	if d == nil || d.seq != msg.seq {
		return nil
	}
	if msg.err == nil && len(msg.repos) == 0 {
		m.diff = nil
		m.sessionReply("/diff", notInGit, false)
		return nil
	}
	m.takeDiff(d, &msg)
	d.sel, d.scroll = 0, 0
	return nil
}

func (m *model) takeDiff(d *diffPanel, msg *diffReadMsg) {
	d.loading, d.repos, d.base, d.turns = false, msg.repos, msg.base, msg.turns
	d.files, d.note, d.cut = msg.files, msg.note, msg.cut
	if d.err = ""; msg.err != nil {
		d.err = m.errText(msg.err, "/diff")
	}
}

// Rows of the list that stand for files folded away.
const (
	diffNoiseRow  = -1
	diffBeforeRow = -2
)

// rows are the files the list shows, as places in files, and the lines that
// stand for the others.
func (d *diffPanel) rows() []int {
	var shown, noise, before []int
	for i := range d.files {
		switch f := &d.files[i]; {
		case f.before:
			before = append(before, i)
		case diffNoise(f.path):
			noise = append(noise, i)
		default:
			shown = append(shown, i)
		}
	}
	fold := func(row int, open bool, files []int) {
		if len(files) > 0 {
			shown = append(shown, row)
		}
		if open {
			shown = append(shown, files...)
		}
	}
	fold(diffNoiseRow, d.noise, noise)
	fold(diffBeforeRow, d.before, before)
	return shown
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
		m.nextDiffBase(d)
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

// nextDiffBase compares with something else, and keeps that.
func (m *model) nextDiffBase(d *diffPanel) {
	d.base = diffBases[(slices.Index(diffBases, d.base)+1)%len(diffBases)]
	d.focus = diffOnList
	if err := keepDiffBase(d.repos[d.tab], d.base); err != nil {
		m.say(i18n.T("Not kept for this repository: ") + err.Error())
	}
}

func (m *model) diffSourceKey(key string) tea.Cmd {
	m.sourceKey(m.diff, key)
	if key == "enter" {
		return m.readDiff()
	}
	return nil
}

func (m *model) sourceKey(d *diffPanel, key string) {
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
	}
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
			m.askAboutDiff(d, f)
			d.focus = diffOnFile
		}
	}
}

// askAboutDiff puts a file's changes into the prompt, as a pasted text that
// can be seen and deleted there. It replaces another file's.
func (m *model) askAboutDiff(d *diffPanel, f *diffFile) {
	if m.askedAbout(d, f) {
		return
	}
	text := "Changes of " + f.path + " in " + d.repos[d.tab] + ":\n" + f.text()
	if old := m.side.paste; old > 0 && m.pasteIDs()[old] {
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
		m.pastes[m.pasteSeq], m.side.paste = text, m.pasteSeq
		rs := []rune(m.input.Value())
		cur := min(m.input.Position(), len(rs))
		m.setLiveLine(string(rs[:cur])+pasteToken(m.pasteSeq, text)+" ", string(rs[cur:]))
	}
	d.asked = f.in(d)
}

func (f *diffFile) in(d *diffPanel) string { return d.repos[d.tab] + "\x00" + f.path }

// askedAbout: the prompt being written has the file's changes.
func (m *model) askedAbout(d *diffPanel, f *diffFile) bool {
	return d.asked != "" && d.asked == f.in(d) && m.pasteIDs()[m.side.paste]
}

func (m *model) askLabel(d *diffPanel, f *diffFile) string {
	if m.askedAbout(d, f) {
		return i18n.T("asked ✓")
	}
	return i18n.T("ask")
}

func (d *diffPanel) title() string {
	if d.turn >= 0 {
		return i18n.T("Changes of one turn")
	}
	switch d.base {
	case diffSession:
		return i18n.T("Changes since this conversation began")
	case diffBranch:
		return i18n.T("Changes of this branch")
	case diffUncommitted:
		return i18n.T("Uncommitted changes")
	}
	return i18n.T("Changes")
}

func (m *model) renderDiffPanel(width int) string {
	st, d := m.styles, m.diff
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	line := cutLines(&b, "  ", max(10, width-4))
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	line(m.diffTitle(d))
	if len(d.repos) > 1 {
		line(m.diffRepos(d))
	}
	if len(d.turns) > 0 {
		m.renderDiffSource(line)
	}
	b.WriteString("\n")
	f := d.file()
	open := d.focus == diffOnFile || d.focus == diffOnAsk
	switch {
	case d.focus == diffOnSource && !d.loading && d.err == "":
	case m.diffInstead(d) != "":
		line(m.diffInstead(d))
	case open && f != nil:
		m.renderDiffFile(line, f, max(10, width-4))
	default:
		m.renderDiffList(line)
	}
	b.WriteString("\n")
	for l := range strings.SplitSeq(ansi.Wordwrap(d.hint(), max(10, width-4), ""), "\n") {
		line(st.dim.Render(strings.TrimSpace(l)))
	}
	return b.String()
}

func (m *model) diffTitle(d *diffPanel) string {
	title := m.styles.bold.Render(d.title())
	if d.note != "" && len(d.files) > 0 {
		title += m.styles.dim.Render(" · " + termtext.Printable(d.note))
	}
	return title
}

func (m *model) diffRepos(d *diffPanel) string {
	names := make([]string, len(d.repos))
	for i, r := range d.repos {
		names[i] = " " + showPath(filepath.Base(r)) + " "
		if i == d.tab {
			names[i] = m.styles.bold.Render("[" + showPath(filepath.Base(r)) + "]")
		}
	}
	return strings.Join(names, " ")
}

// diffInstead is what stands in place of the files, "" when they do.
func (m *model) diffInstead(d *diffPanel) string {
	switch {
	case d.loading:
		return m.styles.dim.Render(i18n.T("Reading the changes…"))
	case d.err != "":
		return m.styles.red.Render(d.err)
	case len(d.files) > 0:
		return ""
	case strings.HasSuffix(d.note, "."), strings.HasPrefix(d.note, i18n.T("Not known: ")):
		return termtext.Printable(d.note)
	}
	return i18n.T("No changes.")
}

func (d *diffPanel) hint() string {
	switch d.focus {
	case diffOnSource:
		return i18n.T("↑/↓ to choose · enter to show · esc to go back")
	case diffOnAsk:
		return i18n.T("enter to put these changes into your prompt · tab to go back")
	case diffOnFile:
		if d.turn < 0 {
			return i18n.T("↑/↓ to scroll · tab to ask about it · esc to go back")
		}
		return i18n.T("↑/↓ to scroll · esc to go back")
	}
	hint := i18n.T("enter to open")
	if len(d.repos) > 1 {
		hint += i18n.T(" · ←/→ repository")
	}
	if len(d.turns) > 0 {
		hint += i18n.T(" · tab for a turn")
	}
	if d.turn < 0 {
		hint += i18n.T(" · ctrl+x b to compare")
	}
	return hint + i18n.T(" · esc to close")
}

func (d *diffPanel) turnName(i int) string {
	if i < 0 || i >= len(d.turns) {
		return i18n.T("Current")
	}
	return fmt.Sprintf("T%d %s", i+1, termtext.Printable(d.turns[i].text))
}

// turnRow is row i of the open picker.
func (m *model) turnRow(d *diffPanel, i int) string {
	if i == d.source {
		return "❯ " + m.styles.bold.Render(d.turnName(i-1))
	}
	return "  " + d.turnName(i-1)
}

func (m *model) renderDiffSource(line func(string)) {
	st, d := m.styles, m.diff
	if d.focus != diffOnSource {
		line(st.dim.Render(i18n.T("source ")) + d.turnName(d.turn))
		return
	}
	line(st.dim.Render(i18n.T("source")))
	from, to := window(d.source, len(d.turns)+1, m.diffRoom())
	for i := from; i < to; i++ {
		line(st.hit(hitEnter, i, i == d.source) + m.turnRow(d, i))
	}
}

// window is the part of n rows that shows row sel in room rows.
func window(sel, n, room int) (from, to int) {
	from = max(0, min(sel-room/2, n-room))
	return from, min(n, from+room)
}

func (m *model) diffCounts(d *diffPanel) string {
	add, del := 0, 0
	for i := range d.files {
		if f := &d.files[i]; !f.before {
			add, del = add+f.add, del+f.del
		}
	}
	return i18n.F("%s changed", countFiles(len(d.files)-d.folded(diffBeforeRow))) + "  " + m.styles.green.Render(fmt.Sprintf("+%d", add)) + " " + m.styles.red.Render(fmt.Sprintf("-%d", del))
}

// folded is how many files a line stands for.
func (d *diffPanel) folded(row int) (n int) {
	for i := range d.files {
		if f := &d.files[i]; f.before && row == diffBeforeRow || !f.before && row == diffNoiseRow && diffNoise(f.path) {
			n++
		}
	}
	return n
}

// diffFold is that line.
func (m *model) diffFold(d *diffPanel, row int, how string) string {
	text, title, open := i18n.F("%s of tests or generated", countFiles(d.folded(row))), i18n.T("Tests and generated files"), d.noise
	if row == diffBeforeRow {
		text, title, open = i18n.F("%s from before this conversation", countFiles(d.folded(row))), i18n.T("From before this conversation"), d.before
	}
	if open {
		return m.styles.dim.Render(title + " · " + i18n.F("%s to hide", how))
	}
	return m.styles.dim.Render(text + " · " + i18n.F("%s to show", how))
}

func (m *model) diffFileRow(f *diffFile, chosen bool) string {
	st := m.styles
	name := showPath(f.path)
	if chosen {
		name = st.bold.Render(name)
	}
	text := fmt.Sprintf("%s %s %s", st.green.Render(fmt.Sprintf("%5s", fmt.Sprintf("+%d", f.add))), st.red.Render(fmt.Sprintf("%-5s", fmt.Sprintf("-%d", f.del))), name)
	if f.was != "" {
		text += st.dim.Render(i18n.T(" · was ") + showPath(f.was))
	} else if f.state != "" {
		text += st.dim.Render(" · " + i18n.Look(f.state))
	}
	return text
}

func (m *model) renderDiffList(line func(string)) {
	st, d := m.styles, m.diff
	rows := d.rows()
	line(m.diffCounts(d))
	from, to := window(d.sel, len(rows), m.diffRoom())
	if from > 0 {
		line(st.hit(hitMove, 0, false) + st.dim.Render(i18n.F("  ↑ %d more", from)))
	}
	for i := from; i < to; i++ {
		mark := "  "
		if i == d.sel {
			mark = "❯ "
		}
		mark = st.hit(hitEnter, i, i == d.sel) + mark
		if rows[i] < 0 {
			line(mark + m.diffFold(d, rows[i], "enter"))
		} else {
			line(mark + m.diffFileRow(&d.files[rows[i]], i == d.sel))
		}
	}
	if to < len(rows) {
		line(st.hit(hitMove, len(rows)-1, false) + st.dim.Render(i18n.F("  ↓ %d more", len(rows)-to)))
	}
	if d.cut {
		line(st.yellow.Render(i18n.Look(diffCutNote)))
	}
}

func (m *model) diffHead(f *diffFile) string {
	return m.styles.bold.Render(showPath(f.path)) + "  " + m.styles.green.Render(fmt.Sprintf("+%d", f.add)) + " " + m.styles.red.Render(fmt.Sprintf("-%d", f.del))
}

// noText says why a changed file has no lines.
func (f *diffFile) noText() string {
	return i18n.T("No text to show") + strings.TrimSuffix(" ("+i18n.Look(f.state)+")", " ()") + "."
}

func (m *model) renderDiffFile(line func(string), f *diffFile, width int) {
	st, d := m.styles, m.diff
	head := m.diffHead(f)
	if d.turn < 0 {
		ask := m.askLabel(d, f)
		if d.focus == diffOnAsk {
			ask = st.bold.Render("❯ [" + ask + "]")
		} else {
			ask = st.dim.Render("  [" + ask + "]")
		}
		head = ansi.Truncate(head, max(5, width-ansi.StringWidth(ask)), "…") + ask
	}
	line(head)
	if len(f.lines) == 0 {
		line(st.dim.Render(f.noText()))
		return
	}
	to := min(len(f.lines), d.scroll+m.diffRoom())
	for i := min(d.scroll, to); i < to; i++ {
		line(m.diffLine(f, i))
	}
	if n := len(f.lines) - to; n > 0 {
		line(st.dim.Render(i18n.N(n, "↓ %d more line", "↓ %d more lines")))
	}
}
