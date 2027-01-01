package tui

// Screen reader mode, as Claude Code's (docs/tui.md, Accessibility): the
// conversation is printed once, as labelled lines of plain text, below what
// is there; only the prompt line is ever changed. The model is the same as
// on the full screen. readerModel wraps it and, after every update, prints
// what is new of what the full screen would have drawn.

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	readerQuiet    = 3 * time.Second // after the first line, before the rest
	readerMaxQuiet = 10 * time.Minute
	readerSettle   = 400 * time.Millisecond // no key for this long: say what a list shows
	readerLongTool = 5 * time.Second        // one that ran longer rings the bell
	// The lists are drawn this wide and high: the terminal breaks the lines.
	readerWidth, readerHeight = 1000, 40
	replyLabel                = "onlybash: "
)

// mutedFile is the terminal as Bubble Tea sees it: it switches the modes and
// sets the title, but its frames go nowhere.
type mutedFile struct{ f *os.File }

func (f *mutedFile) Fd() uintptr                { return f.f.Fd() }
func (f *mutedFile) Read(p []byte) (int, error) { return f.f.Read(p) }
func (f *mutedFile) Close() error               { return f.f.Close() }

func (f *mutedFile) Write(p []byte) (int, error) {
	if s := string(p); strings.HasPrefix(s, "\x1b[?2004") || strings.HasPrefix(s, "\x1b]") {
		return f.f.Write(p)
	}
	return len(p), nil
}

type (
	readerQuietMsg  struct{}
	readerSettleMsg struct{ keys int }
)

// The model is a named field: embedded, each of its methods would be compiled
// again for this type (70 KB).
type readerModel struct {
	m *model
	r *reader
}

// reader is what has been printed.
type reader struct {
	out       io.Writer
	width     int
	marks     bool              // OSC 133: the terminal jumps between turns
	quiet     bool              // waiting before the first prompt
	history   []string          // the entries printed
	drawn     map[string]string // a marker entry → its text as printed
	extras    []string          // the lines of lists, sheets and notes last seen
	keys      int               // counts the keys; the newest readerSettleMsg counts
	typing    bool              // text goes into a list's filter: wait for a pause
	moved     bool              // an arrow key in the menu above the prompt
	perm      core.PermissionMode
	running   bool
	asked     string // the question that rang the bell
	started   map[string]time.Time
	bell      bool
	say       []string // lines to print before all others
	typed     string   // the number typed for a question
	prefix    string   // the prompt line as printed: its label, text and cursor
	text      string
	caret     int // in cells, from the start of the label
	prompting bool
	buf       []byte // what the next write sends
}

//go:noinline
func (o *reader) put(s string) { o.buf = append(o.buf, s...) }

// step moves the cursor n rows or cells the way the letter says.
func (o *reader) step(n int, way string) {
	if n > 0 {
		o.put("\x1b[" + strconv.Itoa(n) + way)
	}
}

func newReaderModel(m *model, out io.Writer) *readerModel {
	r := &reader{out: out, width: m.contentWidth(), quiet: true, perm: m.opts.Permission,
		drawn: map[string]string{}, started: map[string]time.Time{}, marks: os.Getenv("TERM_PROGRAM") != "WezTerm"}
	m.width, m.height = readerWidth, readerHeight
	if m.notify.channel == "terminal_bell" {
		m.notify = &notifier{} // the reader rings it itself
	}
	return &readerModel{m, r}
}

func (r *readerModel) Init() tea.Cmd {
	wait := readerQuiet
	if d, ok := envvar.Millis(envvar.ScreenReaderQuiet); ok {
		wait = min(d, readerMaxQuiet)
	}
	// Not before the terminal is read key by key: an Enter that is typed on
	// this line would else come as a line's end and only begin a new line.
	fmt.Fprint(r.r.out, i18n.F("[Screen Reader Mode: on via %s]", r.m.opts.ScreenReader)+"\r\n")
	return tea.Batch(r.m.Init(), tea.Tick(wait, func(time.Time) tea.Msg { return readerQuietMsg{} }))
}

func (r *readerModel) View() string { return "" }

func (r *readerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	o := r.r
	draft := strings.Join(r.m.inputLines(), "\n")
	key, isKey := msg.(tea.KeyMsg)
	var settle, cmd tea.Cmd
	switch x := msg.(type) {
	case readerQuietMsg:
		o.quiet = false
		o.show(r.m, false)
		return r, nil
	case readerSettleMsg:
		if x.keys == o.keys {
			o.typing = false
			o.show(r.m, true)
		}
		return r, nil
	case tea.WindowSizeMsg:
		if x.Width > 0 {
			o.width = x.Width
		}
		msg = tea.WindowSizeMsg{Width: readerWidth, Height: readerHeight}
	case eventMsg:
		o.toolTime(x.ev)
	case tea.KeyMsg:
		o.quiet = false
		o.keys++
		if key.Type == tea.KeyPgUp && r.m.earlier != nil && r.m.question == nil {
			return r, r.m.loadEarlier(false)
		}
		if cmd, done := o.questionKey(r.m, x); done {
			o.show(r.m, true)
			return r, cmd
		}
		o.moved = key.Type == tea.KeyUp || key.Type == tea.KeyDown
		_, panel := r.m.openPanel()
		if o.typing = (panel || r.m.overlay != nil) && (key.Type == tea.KeyRunes || key.Type == tea.KeyBackspace); o.typing {
			keys := o.keys
			settle = tea.Tick(readerSettle, func(time.Time) tea.Msg { return readerSettleMsg{keys} })
		}
	}
	cmd = r.pass(msg)
	r.m.scroll = 0
	if isKey && key.Type != tea.KeyEnter && key.Type != tea.KeyBackspace && key.Type != tea.KeyUp && key.Type != tea.KeyDown {
		if gone := deleted(draft, strings.Join(r.m.inputLines(), "\n")); len([]rune(gone)) > 1 {
			o.say = append(o.say, i18n.T("deleted: ")+strings.TrimSpace(gone))
		}
	}
	o.show(r.m, isKey)
	return r, tea.Batch(cmd, settle)
}

// pass gives msg to the model and keeps what comes back.
func (r *readerModel) pass(msg tea.Msg) tea.Cmd {
	next, cmd := r.m.Update(msg)
	m := next.(model)
	r.m = &m
	return cmd
}

// deleted is what one deletion took out of before, "" for another change.
func deleted(before, after string) string {
	a, b := []rune(before), []rune(after)
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	if n := len(a) - len(b); n > 0 && string(a[i+n:]) == string(b[i:]) {
		return string(a[i : i+n])
	}
	return ""
}

func (o *reader) toolTime(ev *core.Event) {
	if ev == nil {
		return
	}
	id, _ := ev.Data["tool_call_id"].(string)
	switch ev.Type {
	case "tool.start":
		o.started[id] = time.Now()
	case "tool.end":
		if at, ok := o.started[id]; ok && time.Since(at) > readerLongTool {
			o.bell = true
		}
		delete(o.started, id)
	}
}

// show prints what is new since the last time. byKey says that the person
// caused it: then a line whose numbers alone changed is new too.
func (o *reader) show(m *model, byKey bool) {
	if o.quiet {
		return
	}
	lines := o.say
	o.say = nil
	lines = append(lines, o.newHistory(m)...)
	marks := ""
	if m.running != o.running {
		if o.running = m.running; m.running {
			marks = "\x1b]133;C\a"
			lines = append(lines, i18n.T("OnlyBash is working…"))
		} else {
			marks, o.bell = "\x1b]133;D\a\x1b]133;A\a", true
		}
	}
	if m.opts.Permission != o.perm {
		o.perm = m.opts.Permission
		label, _ := permLabel(o.perm)
		lines = append(lines, "["+strings.TrimLeft(label, "⏵⏸ ")+"]")
	}
	if !o.typing {
		lines = append(lines, o.newExtras(m, byKey)...)
	}
	if q := m.question; q == nil {
		o.asked, o.typed = "", ""
	} else if q.approvalID != o.asked && !m.questionWaits() {
		o.asked, o.typed, o.bell = q.approvalID, "", true
	}
	prefix, text, before := o.promptLine(m)
	if len(lines) > 0 || marks != "" {
		o.erase()
		for _, l := range lines {
			o.put(termtext.Filter(l) + "\r\n")
		}
	}
	if o.marks {
		o.put(marks)
	}
	o.draw(prefix, text, before)
	if o.bell {
		o.put("\a")
		o.bell = false
	}
	if len(o.buf) > 0 {
		_, _ = o.out.Write(o.buf)
		o.buf = o.buf[:0]
	}
}

// newHistory are the lines of the entries that were not printed yet. An
// entry drawn from live state is printed again when it says something else.
func (o *reader) newHistory(m *model) []string {
	same := 0
	for same < len(o.history) && same < len(m.history) && o.history[same] == m.history[same] {
		same++
	}
	had := map[string]int{}
	for _, raw := range o.history[same:] {
		had[raw]++
	}
	var out []string
	for i, raw := range m.history {
		dynamic := markerEntry(raw) && raw != headerMarker
		if old := i < same || had[raw] > 0; old && !dynamic {
			if i >= same {
				had[raw]--
			}
			continue
		}
		text := raw
		if markerEntry(raw) {
			header := false
			text = m.expandEntry(raw, &header)
		}
		was, seen := o.drawn[raw]
		if seen && maskDigits(was) == maskDigits(text) {
			continue
		}
		lines := flatLines(text)
		if dynamic {
			o.drawn[raw] = text
			if seen { // the first line names it, the rest is news
				fresh := newLines(flatLines(was), lines, false)
				if len(fresh) == 0 || len(lines) == 0 {
					continue
				}
				for j, l := range fresh {
					fresh[j] = strings.TrimSpace(l)
				}
				lines = []string{lines[0] + ": " + strings.Join(fresh, ", ")}
			}
		}
		out = append(out, lines...)
	}
	o.history = append(o.history[:same], m.history[same:]...)
	return out
}

// newExtras are the new lines of everything around the conversation.
func (o *reader) newExtras(m *model, byKey bool) []string {
	var t [12]string
	exact := false // each space counts
	p, panel := m.openPanel()
	switch {
	case m.overlay != nil:
		t[0] = m.renderAgentHub(readerWidth, readerHeight)
	case panel:
		if t[0] = p.view(m, readerWidth); m.transcript != nil {
			t[0] = strings.Join(m.displayLines(), "\n") + "\n" + t[0]
		}
	case m.question != nil && !m.questionWaits():
		exact = true
		m.height = 1 << 20 // all of what is asked
		t[0] = m.renderQuestionSheet(readerWidth)
		m.height = readerHeight
	default:
		if m.question != nil {
			t[0] = i18n.T("A question is waiting:") + m.questionHint("")
		}
		t[1] = m.todoBlock()
		t[2] = m.stoppedLines(readerWidth)
		t[3] = m.notesLine(readerWidth)
		if m.running && (m.retry != nil || m.hooksOf != "") {
			t[4] = m.liveView()
		}
		if m.panelFocus || m.bgFocus {
			t[5], _ = m.renderAgentPanel(readerWidth)
		}
		if o.moved && m.argumentsOpen() {
			t[6] = m.drawArguments(readerWidth)
		} else if o.moved && m.menuOpen {
			t[6] = slashMenu(m.menuFilter(), m.menuSel, readerWidth, m.styles, m.currentModelName(), m.skillCmds...)
		}
		if o.moved && m.mentionOpen {
			t[6] = mentionMenu(m.mentionTargets(m.mentionToken()), m.mentionSel, readerWidth, m.styles)
		}
		if o.moved && m.shellAid.open() {
			t[6] = m.shellPathMenu(readerWidth)
		}
		if m.showHelp {
			t[7] = m.shortcutGuide(readerWidth) + "\n"
		}
		if m.histSearch != nil {
			t[8] = m.historySearchLine(readerWidth)
		}
		if m.find != nil && m.find.active {
			t[8] = m.renderSearchPrompt(readerWidth) + "\n" + m.find.selLine + "\n"
		}
		if len(m.queued) > 0 {
			t[9] = i18n.T("queued: ") + strings.Join(m.queued, "\n"+i18n.T("queued: ")) + "\n"
		}
		if !m.exitArmed.IsZero() {
			t[10] = m.exitHint() + "\n"
		}
		t[11] = m.vimIndicator()
	}
	text := strings.Join(t[:], "")
	if m.viewKey != "" && m.overlay == nil {
		text = strings.Join(m.displayLines(), "\n") + "\n" + text
	}
	lines := flatLines(text)
	say := m.question.tongue()
	keys := say.say(i18n.Mark("↑/↓ to navigate · "))
	asked := exact && m.question.questions[0].Kind == core.QuestionPermission
	if asked {
		lines = askedLines(text, keys)
	}
	for i, l := range lines {
		if asked {
			break
		} else if exact {
			l = strings.Replace(l, i18n.T("selected:")+" ", "  ", 1) // its number is typed
			l = strings.ReplaceAll(l, keys, "")
			lines[i] = strings.TrimPrefix(l, "  ")
		} else {
			lines[i] = tightLine(l)
		}
	}
	if asked && len(lines) > 0 {
		lines[0] = say.say(i18n.Mark("Permission Required: ")) + strings.TrimSpace(lines[0])
	}
	news := newLines(o.extras, lines, byKey)
	if o.moved && (m.menuOpen || m.mentionOpen || m.shellAid.open()) {
		news = slices.DeleteFunc(news, func(l string) bool { return !strings.Contains(l, i18n.T("selected:")+" ") })
	}
	o.extras, o.moved = lines, false
	return news
}

// newLines are the lines of now that were not in was. A row that is no longer
// the selected one is not new; numbers count only when exact.
func newLines(was, now []string, exact bool) []string {
	key := func(l string) string {
		if !exact {
			l = maskDigits(l)
		}
		return strings.TrimSpace(l)
	}
	had := map[string]bool{}
	for _, l := range was {
		had[key(l)] = true
		had[key(strings.Replace(l, i18n.T("selected:")+" ", "", 1))] = true
	}
	var out []string
	for _, l := range now {
		if !had[key(l)] {
			out = append(out, l)
		}
	}
	return out
}

//go:noinline
func maskDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '0'
		}
		return r
	}, s)
}

// rowLabels are the signs at the start of a line and what is read for them.
var rowLabels = []struct{ sign, label string }{
	{"●", ""}, {"✻", ""}, {"⎿", ""}, {"✗", i18n.Mark("error:")}, {"⚠", i18n.Mark("warning:")},
	{"■", i18n.Mark("done:")}, {"▸", i18n.Mark("in progress:")}, {"□", i18n.Mark("to do:")},
}

// flatLines are the lines of a rendered text without colours, boxes and
// signs. Blank lines stay only within a reply.
func flatLines(text string) []string {
	text = strings.NewReplacer(clipMark, "", sideMark, " ").Replace(stripANSI(text))
	// A prompt in the conversation, and the chosen row of a list.
	arrow := i18n.T("selected:")
	if strings.HasPrefix(text, "❯ ") {
		arrow = i18n.T("you:")
	}
	reply := strings.HasPrefix(text, replyLabel)
	var out []string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if reply {
			out = append(out, l)
			continue
		}
		l = strings.TrimRight(strings.Map(func(r rune) rune {
			if r >= 0x2500 && r <= 0x259f { // box drawing and block elements
				return -1
			}
			return r
		}, l), " ")
		body := strings.TrimLeft(l, " ")
		indent := l[:len(l)-len(body)]
		if len(indent) >= 5 { // under the sign of a tool's result
			indent = indent[3:]
		}
		if rest, ok := strings.CutPrefix(body, "❯"); ok {
			body = arrow + " " + strings.TrimLeft(rest, " ")
		}
		if rest, ok := strings.CutPrefix(body, "■ "+i18n.T("Interrupted")); ok {
			body = i18n.T("Interrupted") + rest
		}
		for _, r := range rowLabels {
			if rest, ok := strings.CutPrefix(body, r.sign); ok {
				body = strings.TrimSpace(i18n.Look(r.label) + " " + strings.TrimLeft(rest, " "))
			}
		}
		if strings.TrimSpace(body) != "" {
			out = append(out, indent+body)
		}
	}
	return out
}

// askedLines are the lines of a permission question, with what is asked about
// as it is: no sign, space or word of it is taken for the dialog's own.
func askedLines(text, keys string) []string {
	var out []string
	for _, l := range strings.Split(stripANSI(text), "\n") {
		l = strings.TrimRight(l, " ")
		if strings.Trim(l, " ─") == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(l, "  ❯ "); ok && rest[0] >= '1' && rest[0] <= '9' {
			l = "    " + rest // its number is typed
		}
		out = append(out, strings.TrimPrefix(strings.Replace(l, "  "+keys, "  ", 1), "  "))
	}
	return out
}

// tightLine closes the gaps between a list's columns.
func tightLine(l string) string {
	var out []string
	for _, part := range strings.Split(strings.ReplaceAll(l, " · ", ", "), "   ") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return strings.ReplaceAll(strings.Join(out, ", "), ":, ", ": ")
}

// promptLine is the line the person types on: its label, the text, and how
// many cells of the text are before the cursor.
func (o *reader) promptLine(m *model) (prefix, text string, before int) {
	end := func(prefix, text string) (string, string, int) {
		text = termtext.Printable(text)
		return prefix, text, lipgloss.Width(text)
	}
	if m.questionReady() {
		s, say := m.question, m.question.tongue()
		switch {
		case s.comment:
			return end(say.say(i18n.Mark("Your comment, then Enter: ")), s.comments[s.cursor[0]])
		case s.onText():
			return end(say.say(i18n.Mark("Your answer, then Enter: ")), s.other[s.tab])
		}
		yes := ""
		if y, _ := s.yesNo(); y >= 0 {
			yes = say.say(i18n.Mark(", or y or n"))
		}
		return end(say.sayf(i18n.Mark("Select with numbers 1 to %d%s, then Enter, or Escape to cancel: "), s.numbers(), yes), o.typed)
	}
	if m.planFull() && m.side.plan.typing {
		return end(i18n.T("Your comment, then Enter: "), m.side.plan.draft)
	}
	if _, panel := m.openPanel(); panel || m.overlay != nil || m.histSearch != nil || m.find != nil && m.find.active {
		return end(i18n.T("Arrow keys move, Enter chooses, Escape closes: "), "")
	}
	prefix = "> "
	if m.shellMode {
		prefix = "! "
	}
	if n := len(m.pasteHead) + len(m.pasteTail); n > 0 {
		prefix = i18n.F("line %d of %d %s", len(m.pasteHead)+1, n+1, prefix)
	}
	value := []rune(m.input.Value())
	at := min(m.input.Position(), len(value))
	return prefix, termtext.Printable(string(value)), lipgloss.Width(termtext.Printable(string(value[:at])))
}

// erase takes the prompt line off the screen.
func (o *reader) erase() {
	if o.prompting {
		o.step(o.caret/o.width, "A")
		o.put("\r\x1b[J")
		o.prompting = false
	}
}

// draw brings the prompt line up to date, writing only what changed at its
// end, so that a screen reader says no more than that.
func (o *reader) draw(prefix, text string, before int) {
	lead := lipgloss.Width(prefix)
	caret, end := lead+before, lead+lipgloss.Width(text)
	was := lead + lipgloss.Width(o.text)
	same := o.prompting && prefix == o.prefix
	atEnd := same && o.caret == was && caret == end && end%o.width != 0 && was%o.width != 0 && was/o.width == end/o.width
	switch {
	case same && text == o.text:
		o.move(o.caret, caret)
	case atEnd && strings.HasPrefix(text, o.text):
		o.put(text[len(o.text):])
	case atEnd && strings.HasPrefix(o.text, text):
		back := strings.Repeat("\b", was-end)
		o.put(back + strings.Repeat(" ", was-end) + back)
	default:
		o.erase()
		o.put(prefix + text)
		if end%o.width == 0 {
			o.put(" \b") // the cursor goes on to the next row
		}
		o.move(end, caret)
	}
	o.prefix, o.text, o.caret, o.prompting = prefix, text, caret, true
}

func (o *reader) move(from, to int) {
	rows, cells := to/o.width-from/o.width, to%o.width-from%o.width
	o.step(-rows, "A")
	o.step(rows, "B")
	o.step(-cells, "D")
	o.step(cells, "C")
}

// onText reports the cursor on the row that takes free text.
func (s *questionSheet) onText() bool {
	return s.tab < len(s.questions) && s.cursor[s.tab] == s.otherRow(s.tab)
}

// numbers is how many rows can be chosen by number.
//
//go:noinline
func (s *questionSheet) numbers() int {
	if s.tab == len(s.questions) {
		return 2
	}
	return s.rows()
}

// yesNo are the rows y and n stand for, -1 without them.
func (s *questionSheet) yesNo() (yes, no int) {
	yes, no = -1, -1
	if s.tab < len(s.questions) {
		for i, o := range s.questions[s.tab].Options {
			if strings.HasPrefix(o.Label, "Yes") && yes < 0 {
				yes = i
			}
			if strings.HasPrefix(o.Label, "No") {
				no = i
			}
		}
	}
	if yes < 0 || no < 0 {
		return -1, -1
	}
	return yes, no
}

// questionKey takes the keys that choose a row of a question by its number.
func (o *reader) questionKey(m *model, msg tea.KeyMsg) (tea.Cmd, bool) {
	s := m.question
	if !m.questionReady() || s.comment {
		return nil, false
	}
	if s.onText() {
		if msg.Type == tea.KeyEnter && s.questions[s.tab].MultiSelect {
			s.cursor[s.tab] = 0 // the text counts already; on to the numbers
			o.extras = nil
			return nil, true
		}
		return nil, false
	}
	if msg.Paste {
		return nil, false // no answer: it goes to the prompt line, as in the window
	}
	row := -1
	yes, no := s.yesNo()
	switch strings.ToLower(o.typed) {
	case "y", "yes", "j", "ja":
		if saidYes(o.typed) {
			row = yes
		}
	case "n", "no":
		row = no
	default:
		if n, err := strconv.Atoi(o.typed); err == nil && n <= s.numbers() {
			row = n - 1
		}
	}
	switch msg.Type {
	case tea.KeyRunes, tea.KeySpace, tea.KeyEnter:
		if time.Now().Before(s.pauseEnds) { // meant for the prompt line
			s.pauseEnds = time.Now().Add(questionPause)
			return nil, true
		}
	}
	switch msg.Type {
	case tea.KeyRunes:
		if len(o.typed)+len(msg.Runes) <= 4 {
			o.typed += string(msg.Runes)
		}
	case tea.KeySpace, tea.KeyUp, tea.KeyDown:
		if s.counting() {
			return m.holdQuestion(), true
		}
	case tea.KeyBackspace:
		if r := []rune(o.typed); len(r) > 0 {
			o.typed = string(r[:len(r)-1])
		}
	case tea.KeyTab:
		if row >= 0 && s.tab < len(s.questions) {
			s.cursor[s.tab] = row // the comment goes with this answer
		}
		o.typed = ""
		return nil, false
	case tea.KeyEnter:
		if row < 0 {
			o.say = append(o.say, s.tongue().sayf(i18n.Mark("%q is not on the list. Type a number from 1 to %d."), o.typed, s.numbers()))
			o.typed = ""
			return nil, true
		}
		o.typed = ""
		if s.tab == len(s.questions) {
			s.reviewSel = row
			return m.handleQuestionKey(msg), true
		}
		s.cursor[s.tab] = row
		if row == s.otherRow(s.tab) {
			return nil, true // its text comes next
		}
		return m.selectQuestionRow(), true
	default:
		return nil, false
	}
	return nil, true
}

// flatTables writes the tables of a Markdown text as "Header: value." lines.
func flatTables(text string) string {
	if !strings.Contains(text, "|") {
		return text
	}
	lines := strings.Split(text, "\n")
	var out, heads []string
	fenced := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
		}
		if !strings.Contains(l, "|") || fenced {
			heads = nil
		} else if heads != nil {
			var row []string
			for j, c := range mdCells(l, 0) {
				if c != "" && j < len(heads) && heads[j] != "" {
					c = heads[j] + ": " + c
				}
				if c != "" {
					row = append(row, c)
				}
			}
			out = append(out, strings.Join(row, ". ")+".")
			continue
		} else if i+1 < len(lines) && strings.Contains(lines[i+1], "|") && strings.Contains(lines[i+1], "-") && strings.Trim(lines[i+1], " |:-\t") == "" {
			heads = mdCells(l, 0)
			i++
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// runScreenReader is Run's program in screen reader mode.
func runScreenReader(ctx context.Context, m *model, file *os.File, opts []tea.ProgramOption) (*model, error) {
	p := tea.NewProgram(newReaderModel(m, file), append(opts, tea.WithContext(ctx), tea.WithOutput(&mutedFile{file}))...)
	final, err := p.Run()
	fm, _ := final.(*readerModel)
	fmt.Fprint(file, "\r\n")
	if fm == nil {
		return nil, err
	}
	if cost, _ := conversationCost(fm.m); cost > 0 {
		fmt.Fprintln(file, i18n.F("Cost: %s", costText(cost, 0)))
	}
	return fm.m, err
}
