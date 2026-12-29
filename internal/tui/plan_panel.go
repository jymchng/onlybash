package tui

// The plan beside the conversation, or on the whole screen where there is no
// room beside it, after Claude Code's plan sidebar: lines are chosen and
// commented on, and the comments go to the model as one answer. It opens with
// the question about a plan, and with /plan open for the last one.

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// planView is the plan as it is looked at. It is kept while it is closed, so
// that /plan open brings the comments back.
type planView struct {
	text     string
	lines    []string
	edited   bool               // changed by the person, and not sent yet
	notes    []core.PlanComment // in the order of the lines
	at       int                // the chosen line
	top      int                // the first row on the screen
	follow   bool               // the chosen line comes into view
	typing   bool               // the field for a comment is open
	draft    string
	open     bool
	focus    bool   // it has the keys
	roomy    bool   // it may stand beside the conversation
	question string // the approval it is asked about, "" for /plan open
}

func newPlanView(m *model, text string) *planView {
	v := &planView{roomy: m.opts.ScreenReader == ""}
	v.setText(text)
	return v
}

// setText shows a changed plan. A comment stays with its line where that is
// still there, and keeps its number and its quote where it is not.
func (v *planView) setText(text string) {
	v.text, v.lines = text, strings.Split(text, "\n")
	for i := range v.notes {
		n := &v.notes[i]
		best := -1
		for j, l := range v.lines {
			if l == n.Quote && (best < 0 || abs(j+1-n.Line) < abs(best+1-n.Line)) {
				best = j
			}
		}
		if best >= 0 {
			n.Line = best + 1
		}
	}
	v.at = min(v.at, len(v.lines)-1)
	v.follow = true
}

func abs(n int) int { return max(n, -n) }

// note is the comment on a line, -1 without one.
func (v *planView) note(line int) int {
	for i := range v.notes {
		if min(v.notes[i].Line, len(v.lines)) == line+1 {
			return i
		}
	}
	return -1
}

// keepNote closes the field and takes over what is in it; an empty one removes
// the comment.
func (v *planView) keepNote() {
	if !v.typing {
		return
	}
	text, _ := termtext.Visible(v.draft)
	text = strings.TrimSpace(text)
	v.typing, v.draft = false, ""
	i := v.note(v.at)
	switch {
	case text == "" && i >= 0:
		v.notes = append(v.notes[:i:i], v.notes[i+1:]...)
	case text == "":
	case i >= 0:
		v.notes[i].Text = text
	default:
		n := core.PlanComment{Line: v.at + 1, Quote: v.lines[v.at], Text: text}
		for i = 0; i < len(v.notes) && v.notes[i].Line < n.Line; i++ {
		}
		v.notes = append(v.notes[:i:i], append([]core.PlanComment{n}, v.notes[i:]...)...)
	}
}

// planBeside reports the plan beside the conversation.
func (m *model) planBeside() bool {
	return m.side != nil && m.side.plan != nil && m.side.plan.open && m.side.plan.roomy && m.sideShown()
}

// planFull reports the plan in the place of everything else. Only a plan that
// has the keys takes it: a window made narrow does not hide the conversation.
func (m *model) planFull() bool {
	return m.side != nil && m.side.plan != nil && m.side.plan.open && m.side.plan.focus && !m.planBeside()
}

// askedPlan is the plan of the question that is open, nil without one.
func (m *model) askedPlan() *planView {
	if m.question == nil || m.question.plan == nil || m.side == nil {
		return nil
	}
	if v := m.side.plan; v != nil && v.question == m.question.approvalID {
		return v
	}
	return nil
}

// syncPlan follows the question: a plan that is no longer asked about closes.
// It also gives the panel its room, or gives that back.
func (m *model) syncPlan() tea.Cmd {
	s := m.side
	if s == nil {
		return nil
	}
	if v := s.plan; v != nil {
		if v.question != "" && m.askedPlan() == nil {
			v.question, v.open, v.focus = "", false, false
		}
		if m.lastPlan == "" { // another conversation
			s.plan = nil
		}
	}
	if s.window == 0 || s.fits() == (m.width < s.window) {
		return nil
	}
	return m.fitWindow(s.window, m.height)
}

// focusPlan gives the keys to the plan.
func (m *model) focusPlan() {
	v := m.side.plan
	v.open, v.focus, v.follow = true, true, true
	m.panelFocus, m.bgFocus, m.menuOpen, m.mentionOpen = false, false, false, false
}

// leavePlan gives the keys back to the question, or closes the plan. After
// comments the question stands on "No", so that Enter sends them.
func (m *model) leavePlan() {
	v := m.side.plan
	v.focus = false
	if m.askedPlan() == nil {
		v.open = false
		return
	}
	m.question.standOnNo(v)
}

// standOnNo puts the cursor on "No" when there are comments.
func (s *questionSheet) standOnNo(v *planView) {
	for i, o := range s.questions[0].Options {
		if len(v.notes) > 0 && strings.HasPrefix(o.Label, "No") {
			s.cursor[0] = i
		}
	}
}

// planKey takes the keys of a plan beside the conversation: all while it has
// them, else the few that lead to it.
func (m *model) planKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	v := m.side.plan
	if v.focus {
		return m.handlePlanKey(msg), true
	}
	if m.planScrolls(msg) {
		return nil, true
	}
	if m.hasDraft() || m.listFocused() || m.searching() || m.confirming() || msg.Paste {
		return nil, false
	}
	switch msg.Type {
	case tea.KeyRight:
		m.focusPlan()
		return nil, true
	case tea.KeyEnter:
		if m.pasting || m.question != nil {
			return nil, false
		}
		return nil, m.askAboutPlan()
	}
	return nil, false
}

// planScrolls moves the plan while something else has the keys.
func (m *model) planScrolls(msg tea.KeyMsg) bool {
	if !m.planBeside() {
		return false
	}
	switch msg.String() {
	case "ctrl+up", "alt+up":
		m.scrollPlan(-1)
	case "ctrl+down", "alt+down":
		m.scrollPlan(1)
	default:
		return false
	}
	return true
}

func (m *model) scrollPlan(by int) {
	v := m.side.plan
	v.follow, v.top = false, max(0, v.top+by) // drawing stops it at the end
}

// handlePlanKey takes a key while the plan has them. What is typed is a
// comment on the chosen line, so no letter does anything else here.
func (m *model) handlePlanKey(msg tea.KeyMsg) tea.Cmd {
	v := m.side.plan
	page := max(1, m.height-6)
	if text := msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace; text {
		if msg.Alt {
			return nil
		}
		typed := string(msg.Runes)
		if typed == "" {
			typed = " "
		}
		if !v.typing {
			if strings.TrimSpace(typed) == "" {
				return nil
			}
			m.openNote()
			if v.draft != "" {
				v.draft += " "
			}
		}
		v.draft, v.follow = v.draft+vimOneLine(typed), true
		return nil
	}
	if v.typing {
		switch msg.Type {
		case tea.KeyEnter:
			v.keepNote()
		case tea.KeyEsc, tea.KeyCtrlC:
			v.typing, v.draft = false, ""
		case tea.KeyBackspace:
			if r := []rune(v.draft); len(r) > 0 {
				v.draft = string(r[:len(r)-1])
			}
		case tea.KeyCtrlU:
			v.draft = ""
		case tea.KeyTab, tea.KeyUp, tea.KeyDown:
			v.keepNote()
			return m.handlePlanKey(msg)
		}
		return nil
	}
	if m.planScrolls(msg) {
		return nil
	}
	switch msg.String() {
	case "up":
		v.at--
	case "down":
		v.at++
	case "pgup":
		v.at -= page
	case "pgdown":
		v.at += page
	case "home", "ctrl+home":
		v.at = 0
	case "end", "ctrl+end":
		v.at = len(v.lines) - 1
	case "enter":
		m.openNote()
	case "ctrl+g":
		return m.editPlan()
	case "shift+tab":
		return m.cyclePermission()
	case "tab":
		if m.askedPlan() == nil {
			m.askAboutPlan()
			return nil
		}
		m.leavePlan()
	case "left":
		if m.askedPlan() != nil {
			m.leavePlan()
		} else if m.planBeside() {
			v.focus = false // it stays, and the prompt has the keys
		}
	case "esc", "ctrl+c":
		m.leavePlan()
	default:
		return nil
	}
	v.at, v.follow = min(max(0, v.at), len(v.lines)-1), true
	return nil
}

// openNote opens the field for a comment on the chosen line, with the one that
// is there.
func (m *model) openNote() {
	v := m.side.plan
	v.typing, v.draft, v.follow = true, "", true
	if i := v.note(v.at); i >= 0 {
		v.draft = v.notes[i].Text
	}
}

// planMouse takes the mouse over the plan.
func (m *model) planMouse(msg tea.MouseMsg) tea.Cmd {
	v := m.side.plan
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.scrollPlan(-scrollLines)
	case tea.MouseButtonWheelDown:
		m.scrollPlan(scrollLines)
	case tea.MouseButtonLeft:
		rows := m.sideRows()
		if msg.Y >= len(rows) {
			return nil
		}
		switch r := rows[msg.Y]; {
		case r.do == sideClose && m.side.window-msg.X <= 3:
			v.keepNote()
			v.open, v.focus = false, false
			return m.fitWindow(m.side.window, m.height)
		case r.do == sidePlanLine:
			v.keepNote()
			top := v.top
			m.focusPlan()
			v.at, v.follow, v.top = r.at, false, top
		default:
			m.focusPlan()
		}
	}
	return nil
}

// planState says what the head of the panel has besides the name.
func (v *planView) state() string {
	var s string
	if len(v.notes) > 0 {
		s += " · " + i18n.N(len(v.notes), "%d comment", "%d comments")
	}
	if v.edited {
		s += " · " + i18n.T("changed by you")
	}
	return s
}

// planKeys names the keys that count now.
func (m *model) planKeys(v *planView) string {
	switch {
	case v.typing:
		return i18n.T("enter to keep the comment · esc to drop it")
	case v.focus && m.askedPlan() != nil:
		return i18n.T("↑/↓ choose a line, type a comment · tab to answer · ctrl+g to edit")
	case v.focus:
		return i18n.T("↑/↓ choose a line, type a comment · tab to go on · ctrl+g to edit · esc to close")
	case m.askedPlan() != nil:
		return i18n.T("→ to comment on a line · ctrl+↑/↓ to scroll")
	case len(v.notes) > 0 || v.edited:
		return i18n.T("enter to go on · → to comment on a line · ctrl+↑/↓ to scroll")
	}
	return i18n.T("enter to carry it out · → to comment on a line · ctrl+↑/↓ to scroll")
}

// drawPlan draws the panel, beside the conversation or on the whole screen.
func (m *model) drawPlan(p *sidePage) {
	v, st := m.side.plan, m.styles
	close := "✕"
	if !m.planBeside() {
		close = ""
	}
	p.spread(st.bold.Render(i18n.T("Plan"))+st.dim.Render(v.state()), close, sideClose, 0)
	for l := range strings.SplitSeq(ansi.Wordwrap(m.planKeys(v), p.width, ""), "\n") {
		p.say(st.dim.Render(l))
	}
	p.say("")
	rows, from, to := m.planRows(p.width)
	room := max(1, p.height-len(p.rows))
	if len(rows) > room {
		room = max(1, room-1) // where one is
	}
	if v.follow {
		v.top = max(min(v.top, from), min(to-room, from))
	}
	v.top = max(0, min(v.top, len(rows)-room))
	end := min(len(rows), v.top+room)
	for _, r := range rows[v.top:end] {
		p.add(r.text, r.do, r.at)
	}
	if end-v.top < len(rows) {
		p.say(st.dim.Render(i18n.F("lines %d-%d of %d", rows[v.top].at+1, rows[end-1].at+1, len(v.lines))))
	}
}

// planRows are the rows of the whole plan with its comments; those of the
// chosen line go from from to to.
func (m *model) planRows(width int) (rows []sideRow, from, to int) {
	v, st := m.side.plan, m.styles
	digits := len(strconv.Itoa(len(v.lines)))
	gap := strings.Repeat(" ", digits+3)
	room := max(8, width-digits-3)
	fenced := false
	for i, l := range v.lines {
		if i == v.at {
			from = len(rows)
		}
		add := func(text string) { rows = append(rows, sideRow{text: text, do: sidePlanLine, at: i}) }
		number := strconv.Itoa(i + 1)
		head := "  " + st.dim.Render(strings.Repeat(" ", digits-len(number))+number) + " "
		if v.focus && i == v.at {
			head = st.accent.Render("❯ ") + st.accent.Render(strings.Repeat(" ", digits-len(number))+number) + " "
		}
		fence := strings.HasPrefix(strings.TrimSpace(l), "```")
		if fence {
			fenced = !fenced
		}
		for _, part := range planWrap(l, room) {
			if !fenced && !fence && strings.HasPrefix(l, "#") {
				part = st.bold.Render(part)
			}
			add(head + part)
			head = gap
		}
		text, open := "", v.typing && i == v.at
		if open && m.opts.ScreenReader != "" {
			text = "" // it is typed on the line at the bottom
		} else if open {
			text = v.draft + "█"
		} else if n := v.note(i); n >= 0 {
			text = v.notes[n].Text
		}
		if text != "" {
			for k, part := range planWrap(i18n.F("Comment: %s", text), max(8, room-2)) {
				if k > 0 {
					part = "  " + part
				}
				add(gap + st.yellow.Render(part))
			}
		}
		if i == v.at {
			to = len(rows)
		}
	}
	return rows, from, to
}

// planWrap lays a line out as it is, its indent under it too.
func planWrap(l string, width int) []string {
	l = strings.TrimRight(shownText(strings.TrimSuffix(l, "\r")), " ")
	if len(l) > mdLine {
		l = strings.ToValidUTF8(l[:mdLine], "") + "…"
	}
	body := strings.TrimLeft(l, " ")
	indent := l[:min(len(l)-len(body), width/2)]
	parts := strings.Split(ansi.Wrap(body, max(4, width-len(indent)), ""), "\n")
	for i := range parts {
		parts[i] = indent + parts[i]
	}
	return parts
}

// renderPlanScreen is the plan on the whole screen.
func (m *model) renderPlanScreen(width int) string {
	p := sidePage{width: max(20, width-1), height: max(5, m.height)}
	if m.question != nil {
		p.height-- // the line that says so
	}
	if m.opts.ScreenReader != "" {
		p.height = 1 << 20 // what is new of it is read, not a window
	}
	m.drawPlan(&p)
	var b textBuilder
	for _, r := range p.rows {
		b.WriteString(termtext.NoWrap(r.text) + "\n")
	}
	for n := len(p.rows); n < p.height && m.opts.ScreenReader == ""; n++ {
		b.WriteString("\n")
	}
	return b.String()
}
