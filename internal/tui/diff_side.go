package tui

// /diff beside the conversation, in a wide window: the changed files over
// their changes, read again after each command. After Claude Code's diff
// panel. What it reads and how a file looks is the dialog's, diff_panel.go.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	sideFits  = 110 // columns the panel needs
	sideOpens = 144 // and to open by itself, before the first /diff
	sidePause = 5 * time.Second

	// diffPanelKept is where diff-bases.json says how the panel was left.
	diffPanelKept          = "panel"
	panelOpen, panelClosed = "open", "closed"
)

// diffSide is the panel. model.width is what the conversation gets beside it.
type diffSide struct {
	_       [0]func()
	d       *diffPanel // nil: closed
	file    *fileView  // a file in its place
	plan    *planView  // a plan in the place of both (plan_panel.go)
	askPlan bool       // the next prompt gets a plan first (plan_beside.go)
	paths   map[string]pathHit
	window  int  // the terminal's width
	seq     int  // of the last read, the dialog's too
	paste   int  // the paste that holds a file's changes
	reading bool // one at a time
	stale   bool // something ended since the last read began
	shut    bool // does not open by itself
	tell    bool // /diff opened it: keep that for later conversations
	took    time.Duration
	list    []int // rows of the files
	top     int   // the first of them on the screen
	topMax  int
	max     int // the last place d.scroll can have
}

// What a click on a row of the panel does.
const (
	sideNothing = iota
	sideClose
	sideRepo
	sideSource
	sideTurn
	sideFile
	sideNoise
	sideBefore
	sideAsk
	sidePlanLine
)

type sideRow struct {
	_      [0]func()
	text   string
	do, at int
}

// sidePage is the panel as it is drawn. Its methods are not inlined: a copy
// at each call made the binary larger (PRD-036).
type sidePage struct {
	_             [0]func()
	rows          []sideRow
	width, height int
}

//go:noinline
func (p *sidePage) add(text string, do, at int) {
	if len(p.rows) < p.height {
		p.rows = append(p.rows, sideRow{text: ansi.Truncate(text, p.width, "…"), do: do, at: at})
	}
}

//go:noinline
func (p *sidePage) say(text string) { p.add(text, sideNothing, 0) }

// spread puts right at the end of the row.
//
//go:noinline
func (p *sidePage) spread(left, right string, do, at int) {
	left = ansi.Truncate(left, max(1, p.width-ansi.StringWidth(right)-1), "…")
	p.add(left+strings.Repeat(" ", max(1, p.width-ansi.StringWidth(left)-ansi.StringWidth(right)))+right, do, at)
}

func (s *diffSide) fits() bool { return s.any() && s.window >= sideFits }

// any reports that there is something to show beside the conversation.
func (s *diffSide) any() bool {
	return s.d != nil || s.file != nil || s.plan != nil && s.plan.open && s.plan.roomy
}

// sideShown reports a panel beside the conversation.
func (m *model) sideShown() bool {
	return m.side.any() && m.width < m.side.window
}

// screenWidth is the width of the whole window.
func (m *model) screenWidth() int { return max(m.contentWidth(), m.side.window) }

// fitWindow shares the window's width between the conversation and the panel.
func (m *model) fitWindow(width, height int) tea.Cmd {
	m.side.window = width
	if m.side.fits() {
		width -= min(width*2/5, 100)
	}
	m.input.Width = width
	if width > 4 {
		m.input.Width = width - 4
	}
	return m.resizeConversation(width, height)
}

// toggleSide opens or closes the panel; false: the window is too narrow.
func (m *model) toggleSide() (tea.Cmd, bool) {
	s := m.side
	if s.window < sideFits || m.opts.ScreenReader != "" {
		return nil, false
	}
	plan := s.plan != nil && s.plan.open
	behind := (s.file != nil || plan) && s.d != nil // the file goes, and the changes are there
	if plan {
		s.plan.open, s.plan.focus = false, false
	}
	if s.file = nil; behind {
		return nil, true
	}
	if s.d != nil {
		s.d, s.shut, s.stale = nil, true, false
		m.keepSide(panelClosed)
	} else {
		s.d, s.shut, s.tell = &diffPanel{turn: -1}, false, true
		s.list, s.top = nil, 0
	}
	fit := m.fitWindow(s.window, m.height)
	if s.d == nil {
		return fit, true
	}
	return tea.Batch(fit, m.showSide()), true
}

func (m *model) keepSide(how string) {
	if err := keepDiffBase(diffPanelKept, how); err != nil {
		m.say(i18n.T("Not kept for later conversations: ") + err.Error())
	}
}

// showSide reads what the panel was just set to show.
func (m *model) showSide() tea.Cmd {
	s := m.side
	s.d.loading, s.d.err, s.d.scroll = true, "", 0
	s.stale = true
	s.seq++
	s.d.seq = s.seq // what is being read is no longer wanted
	return m.sideDue(m)
}

// sideDue reads the changes after an update that may have made some. With
// the panel closed it looks whether there are any, to open it.
func (m *model) sideDue(was *model) tea.Cmd {
	s := m.side
	if was.running && !m.running || was.shellRunning && !m.shellRunning || was.sessionID != m.sessionID {
		s.stale = true
	}
	if !s.stale || s.reading {
		return nil
	}
	d, probe := s.d, s.d == nil
	switch {
	case probe && (s.shut || s.window < sideFits || m.sessionID == "" || m.opts.RemoteServer || m.opts.ScreenReader != ""):
		s.stale = false
		return nil
	case probe:
		d = &diffPanel{turn: -1}
	case !s.fits():
		return nil // once it is back
	}
	s.reading, s.stale = true, false
	auto, pause, window := !d.loading, min(s.took, sidePause), s.window
	read := m.diffReader(d, true, auto)
	return func() tea.Msg {
		if auto {
			time.Sleep(pause) // a slow git gets no more than half of the time
		}
		if probe {
			kept := readDiffBases()[diffPanelKept]
			if kept == panelClosed || kept != panelOpen && window < sideOpens {
				return diffReadMsg{side: true, skip: true, shut: kept == panelClosed}
			}
		}
		start := time.Now()
		msg := read()
		msg.took = time.Since(start)
		return *msg
	}
}

// sideRead takes over what was read for the panel.
func (m *model) sideRead(msg *diffReadMsg) tea.Cmd {
	s := m.side
	s.reading, s.took = false, msg.took
	if s.d == nil {
		s.shut = s.shut || msg.shut || msg.err == nil && !msg.skip && len(msg.repos) == 0
		now := 0 // files that the conversation changed
		for i := range msg.files {
			if !msg.files[i].before {
				now++
			}
		}
		if s.shut || now == 0 {
			return nil
		}
		s.d = &diffPanel{turn: -1, seq: msg.seq}
		s.list, s.top = nil, 0
		m.takeSide(msg)
		return m.fitWindow(s.window, m.height)
	}
	if msg.seq != s.d.seq || msg.skip {
		return nil // showSide has asked for another one, or git is in the middle of something
	}
	if msg.err == nil && len(msg.repos) == 0 {
		s.d, s.shut = nil, true
		m.sessionReply("/diff", i18n.Look(notInGit), false)
		return m.fitWindow(s.window, m.height)
	}
	if s.tell {
		s.tell = false
		m.keepSide(panelOpen)
	}
	m.takeSide(msg)
	return nil
}

// takeSide shows other files. What is at the top of the changes stays there.
func (m *model) takeSide(msg *diffReadMsg) {
	s, d := m.side, m.side.d
	top, into := "", d.scroll
	for _, i := range s.list {
		if into == 0 {
			break // from the first file on, whichever that is
		}
		if i < 0 {
			continue
		}
		if n := d.files[i].rows(); into >= n && n > 0 {
			into -= n
			continue
		}
		top = d.files[i].path
		break
	}
	m.takeDiff(d, msg)
	if d.turn >= len(d.turns) { // rewound
		d.turn = -1
		s.stale = true
	}
	s.list = d.rows()
	if at, f := s.start(top); f != nil {
		d.scroll = at + min(into, f.rows()-1)
	}
}

// rows is how many the file takes among the changes: name, lines, a gap.
func (f *diffFile) rows() int { return max(1, len(f.lines)) + 2 }

// start is where the changes of a file begin.
func (s *diffSide) start(path string) (at int, f *diffFile) {
	for _, i := range s.list {
		if i < 0 {
			continue
		}
		if f = &s.d.files[i]; f.path == path {
			return at, f
		}
		at += f.rows()
	}
	return 0, nil
}

// markBefore finds the changes from before the conversation: of files that
// no turn of it changed and that were last written before it began.
func (r *diffReadMsg) markBefore(ctx context.Context, c *client.Client, session, root string, first bool) {
	var began time.Time
	did := map[string]bool{}
	if session != "" && c != nil {
		info, err := c.GetSession(ctx, session)
		if err != nil {
			return
		}
		began = info.CreatedAt
		if got, err := c.SessionDiff(ctx, session, ""); err == nil && first {
			for _, f := range parsePatch(got.Patch) {
				did[f.path] = true
			}
		}
	}
	for i := range r.files {
		f := &r.files[i]
		if did[f.path] {
			continue
		}
		name := filepath.Join(root, filepath.FromSlash(f.path))
		info, err := os.Lstat(name)
		if err != nil { // deleted: when its folder was written
			info, err = os.Stat(filepath.Dir(name))
		}
		f.before = began.IsZero() || err == nil && info.ModTime().Before(began)
	}
}

// gitUnfinished reports a merge, rebase, cherry-pick or revert that waits for
// the person: the working tree is full of what others changed.
func gitUnfinished(ctx context.Context, root string) bool {
	dir := diffGitLine(ctx, root, "rev-parse", "--absolute-git-dir")
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply"} {
		if _, err := os.Lstat(filepath.Join(filepath.FromSlash(dir), name)); dir != "" && err == nil {
			return true
		}
	}
	return false
}

// sideKey runs the few keys that are the panel's while the prompt has the
// others: all of them only while a turn is chosen.
func (m *model) sideKey(key string, chord bool) (tea.Cmd, bool) {
	if m.side.file != nil {
		if chord {
			return nil, false
		}
		return m.fileKey(key)
	}
	s, d := m.side, m.side.d
	if d.focus == diffOnSource {
		switch key {
		case "up", "down", "esc":
			m.sourceKey(d, key)
			return nil, true
		case "enter":
			m.sourceKey(d, key)
			return m.showSide(), true
		}
		d.focus = diffOnList
	}
	switch {
	case chord && (key == "b" || key == "ctrl+b"):
		if d.turn >= 0 || len(d.repos) == 0 {
			return nil, true
		}
		m.nextDiffBase(d)
		return m.showSide(), true
	case key == "ctrl+up" || key == "alt+up":
		s.top = max(0, s.top-1)
	case key == "ctrl+down" || key == "alt+down":
		m.sideRows()
		s.top = min(s.topMax, s.top+1)
	default:
		return nil, false
	}
	return nil, true
}

// sideMouse takes the mouse over the panel.
func (m *model) sideMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	if !m.sideShown() || m.overlay != nil || msg.X < m.width {
		return nil, false
	}
	if msg.Action != tea.MouseActionPress {
		return nil, true
	}
	if m.planBeside() {
		return m.planMouse(msg), true
	}
	if m.side.file != nil {
		return m.fileMouse(msg), true
	}
	s, d, rows := m.side, m.side.d, m.sideRows()
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		d.scroll = max(0, d.scroll-m.wheelLines())
	case tea.MouseButtonWheelDown:
		d.scroll = min(s.max, d.scroll+m.wheelLines())
	case tea.MouseButtonLeft:
		if msg.Y < len(rows) {
			return m.sideClick(rows[msg.Y], s.window-msg.X), true
		}
	}
	return nil, true
}

// sideClick does what a row says; right is how far from the edge it was hit.
func (m *model) sideClick(r sideRow, right int) tea.Cmd {
	s, d := m.side, m.side.d
	switch r.do {
	case sideClose:
		if right <= 3 {
			cmd, _ := m.toggleSide()
			return cmd
		}
	case sideRepo:
		d.tab, d.base, d.turn = (d.tab+1)%len(d.repos), "", -1
		return m.showSide()
	case sideSource:
		d.focus, d.source = diffOnSource, d.turn+1
	case sideTurn:
		d.source = r.at
		m.sourceKey(d, "enter")
		return m.showSide()
	case sideFile:
		at, _ := s.start(d.files[r.at].path)
		d.scroll = min(at, s.max)
	case sideNoise, sideBefore:
		if r.do == sideNoise {
			d.noise = !d.noise
		} else {
			d.before = !d.before
		}
		s.list = d.rows()
	case sideAsk:
		if right <= 10 {
			m.askAboutDiff(d, &d.files[r.at])
		}
	}
	return nil
}

// beside puts the panel to the right of the drawn conversation.
func (m *model) beside(left string) string {
	rows, lines := m.sideRows(), strings.Split(left, "\n")
	lines = lines[max(0, len(lines)-m.height):]
	edge, column := m.styles.dim.Render("│")+" ", "\x1b["+strconv.Itoa(m.width+1)+"G"
	var b textBuilder
	for i := range rows {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		if i > 0 {
			b.WriteString("\n")
		}
		n := ansi.StringWidth(l)
		if n > m.width {
			l, n = ansi.Truncate(l, m.width, ""), m.width
		}
		b.WriteString(l + strings.Repeat(" ", m.width-n))
		if strings.Contains(l, "\x1b[?7l") {
			b.WriteString(column) // its width is not sure: termtext.NoWrap
		}
		b.WriteString(edge + termtext.NoWrap(termtext.Filter(rows[i].text)))
	}
	return b.String()
}

// sideRows draws the panel: a row for each of the window.
func (m *model) sideRows() []sideRow {
	p := sidePage{width: max(1, m.side.window-m.width-2), height: max(0, m.height)}
	if m.planBeside() {
		m.drawPlan(&p)
	} else if m.side.file != nil {
		m.drawFile(&p)
	} else {
		m.drawSide(&p)
	}
	for len(p.rows) < p.height {
		p.rows = append(p.rows, sideRow{})
	}
	return p.rows
}

func (m *model) drawSide(p *sidePage) {
	dim, s, d := m.styles.dim, m.side, m.side.d
	s.max, s.topMax = 0, 0
	p.spread(m.diffTitle(d), "✕", sideClose, 0)
	p.say(dim.Render(i18n.T("/diff to close · ctrl+x b to compare")))
	if len(d.repos) > 1 {
		p.add(m.diffRepos(d), sideRepo, 0)
	}
	if d.focus == diffOnSource {
		p.say(dim.Render(i18n.T("source · ↑/↓ and enter to choose")))
		from, to := window(d.source, len(d.turns)+1, max(3, m.height/2))
		for i := from; i < to; i++ {
			p.add(m.turnRow(d, i), sideTurn, i)
		}
	} else if len(d.turns) > 0 {
		p.add(dim.Render(i18n.T("source "))+d.turnName(d.turn)+dim.Render(" ▾"), sideSource, 0)
	}
	if text := m.diffInstead(d); text != "" {
		p.say("")
		for l := range strings.SplitSeq(ansi.Wordwrap(text, p.width, ""), "\n") {
			p.say(l)
		}
		return
	}
	n := len(s.list)
	room := min(n, max(3, (m.height-len(p.rows)-2)/3))
	s.topMax = n - room
	top := min(s.top, s.topMax)
	counts := m.diffCounts(d)
	if room < n {
		counts += dim.Render(i18n.F("  %d-%d of %d · ctrl+↑/↓", top+1, top+room, n))
	}
	p.say(counts)
	for _, i := range s.list[top : top+room] {
		switch i {
		case diffNoiseRow:
			p.add("  "+m.diffFold(d, i, "click"), sideNoise, 0)
		case diffBeforeRow:
			p.add("  "+m.diffFold(d, i, "click"), sideBefore, 0)
		default:
			p.add(m.diffFileRow(&d.files[i], false), sideFile, i)
		}
	}
	p.say(dim.Render(strings.Repeat("─", p.width)))
	if d.cut {
		p.say(m.styles.yellow.Render(i18n.Look(diffCutNote)))
	}
	m.sideChanges(p)
}

// sideChanges draws the files' changes one after the other, from d.scroll on.
func (m *model) sideChanges(p *sidePage) {
	s, d := m.side, m.side.d
	total, last := 0, 0
	for _, i := range s.list {
		if i >= 0 {
			last = total
			total += d.files[i].rows()
		}
	}
	s.max = max(last, total-(p.height-len(p.rows)), 0)
	skip := min(d.scroll, s.max)
	for _, i := range s.list {
		if i < 0 {
			continue
		}
		f := &d.files[i]
		n := f.rows()
		for at := skip; at < n; at++ {
			if len(p.rows) >= p.height {
				return
			}
			switch {
			case at == 0 && d.turn < 0:
				p.spread(m.diffHead(f), "["+m.askLabel(d, f)+"]", sideAsk, i)
			case at == 0:
				p.say(m.diffHead(f))
			case at == n-1:
				p.say("")
			case len(f.lines) == 0:
				p.say(m.styles.dim.Render(f.noText()))
			default:
				p.say(m.diffLine(f, at-1))
			}
		}
		skip = max(0, skip-n)
	}
}
