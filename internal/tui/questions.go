package tui

// The ask_user_question dialog, after Claude Code's AskUserQuestion
// (research/claude-code-agent-ux/screenshots/cc-44..47):
//
//	──────────────────────────────────────────
//	  Ask  Library ✔   Features   Submit          (one question: "  Ask · Name")
//
//	  Which features do you want?
//
//	  ❯ 1. [✔] Auth
//	           User sign-up, login, and session management.
//	    2. [ ] Search
//	    3. [ ] Type something else
//	       Next
//
//	  ↑/↓ to navigate · ←/→ to switch · space to toggle · esc to cancel
//
// The dialog takes the prompt box's place. Several questions end on a review
// tab ("Library:   React" … "❯ 1. Submit answers / 2. Cancel"); one question
// is answered by picking. The last row of every question takes free text.
// Esc declines: the server is told, and the turn ends, as in Claude Code.
// The transcript then shows "● Answered OnlyBash's questions:" with
// "· question → answer" lines, or "● Declined to answer …".

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/termtext"
)

// questionSheet is an open dialog.
type questionSheet struct {
	approvalID string
	// agent names the subagent asking ("" for main); its prompt is titled
	// with it, and declining it does not stop main's turn.
	agent     string
	taskID    string
	questions []core.Question
	tab       int // len(questions) is the review tab
	cursor    []int
	picked    []map[int]bool // chosen option indices; other row = len(options)
	other     []string       // free text per question
	vim       *vimOther      // vim mode on the free-text row, nil elsewhere
	comments  map[int]string // typed comment by row of a permission prompt
	comment   bool           // the comment field is open on the cursor's row
	noComment bool           // Tab was pressed where no comment can be given
	reviewSel int
	deadline  time.Time                             // the answer is due by then; zero: no limit
	waited    bool                                  // something else had the keys when it came
	ready     bool                                  // it takes keys (question_wait.go)
	pauseEnds time.Time                             // until then only esc counts
	early     string                                // digits typed until then: text may follow
	scroll    int                                   // the first line shown of a workflow's script
	page      int                                   // how far pgdown goes there; 0: all of it is shown
	idle      time.Duration                         // askUserQuestionTimeout, 0: it waits for ever
	idleSince time.Time                             // the last sign of the person
	away      bool                                  // it was up
	plan      *planSheet                            // of a question about a plan (plan_question.go)
	choose    func(m *model, answer string) tea.Cmd // of a menu of this window (local_menu.go)
}

// questionAnsweredMsg reports the server's reply to an answer or decline.
type questionAnsweredMsg struct {
	declined bool
	err      error
}

// openQuestions starts a dialog from a question.asked event.
func (m *model) openQuestions(ev *core.Event) {
	id, _ := ev.Data["approval_id"].(string)
	raw, _ := json.Marshal(ev.Data["questions"])
	var qs []core.Question
	if id == "" || json.Unmarshal(raw, &qs) != nil || len(qs) == 0 {
		return
	}
	s := &questionSheet{approvalID: id, taskID: ev.TaskID, questions: qs, agent: m.askingAgent(ev.TaskID),
		cursor: make([]int, len(qs)), picked: make([]map[int]bool, len(qs)), other: make([]string, len(qs))}
	for i := range qs {
		s.picked[i] = map[int]bool{}
		for j := range qs[i].Options {
			if qs[i].MultiSelect && qs[i].Options[j].Selected {
				s.picked[i][j] = true
			}
		}
	}
	if n := qs[0].TimeoutSeconds; n > 0 {
		// The daemon keeps the time; this only shows it.
		asked := ev.At
		if asked.IsZero() {
			asked = time.Now()
		}
		s.deadline = asked.Add(time.Duration(n) * time.Second)
	}
	m.openPlan(s)
	s.idle, s.idleSince = m.questionIdle(qs), time.Now()
	m.question = s
	if !m.questionWaits() {
		m.menuOpen, m.mentionOpen = false, false
	}
}

func (s *questionSheet) single() bool { return len(s.questions) == 1 }

// hasOther reports whether question i has the free-text row. Permission
// prompts do not: their Yes and No take a comment (question_comment.go).
func (s *questionSheet) hasOther(i int) bool {
	return s.questions[i].Kind != core.QuestionPermission && !s.questions[i].Closed
}

// otherRow is the free-text row's index on tab i, -1 without one.
//
//go:noinline
func (s *questionSheet) otherRow(i int) int {
	if !s.hasOther(i) {
		return -1
	}
	return len(s.questions[i].Options)
}

// rows is the number of selectable rows on the current question tab.
//
//go:noinline
func (s *questionSheet) rows() int {
	q := s.questions[s.tab]
	n := s.nextRow()
	if q.MultiSelect {
		n++
	}
	return n
}

// nextRow is the row "Next" of a question with several answers: behind the
// options and the free text.
func (s *questionSheet) nextRow() int {
	n := len(s.questions[s.tab].Options)
	if s.hasOther(s.tab) {
		n++
	}
	return n
}

// answer is question i's answer, "" when unanswered.
func (s *questionSheet) answer(i int) string {
	q := s.questions[i]
	var parts []string
	for j, o := range q.Options {
		if s.picked[i][j] {
			parts = append(parts, o.Label)
		}
	}
	if s.picked[i][len(q.Options)] && strings.TrimSpace(s.other[i]) != "" {
		parts = append(parts, strings.TrimSpace(s.other[i]))
	}
	return strings.Join(parts, ", ")
}

func (s *questionSheet) answers() map[string]string {
	out := make(map[string]string, len(s.questions))
	for i, q := range s.questions {
		out[q.Question] = s.answer(i)
	}
	return out
}

// advance moves past an answered question: the next tab, the review tab, or
// (one question) done.
func (s *questionSheet) advance() (done bool) {
	if s.single() {
		return true
	}
	s.tab++
	return false
}

// handleQuestionKey drives the dialog.
func (m *model) handleQuestionKey(msg tea.KeyMsg) tea.Cmd {
	s := m.question
	key := msg.String()
	if s.counting() && (key == "up" || key == "down") {
		return tea.Batch(m.holdQuestion(), m.handleQuestionKey(msg))
	}
	if s.comment {
		return m.commentKey(msg)
	}
	if key == "tab" && s.single() && s.questions[0].Kind == core.QuestionPermission {
		if s.takesComment() {
			return m.toggleComment()
		}
		s.noComment = true
		return nil
	}
	if key == "shift+tab" {
		// Keep the footer's permission cycle reachable while a goal-max
		// phase waits on a question.
		return m.cyclePermission()
	}
	if key == "ctrl+g" && s.plan != nil {
		return m.editPlan()
	}
	if key == "right" && m.askedPlan() != nil && (s.vim == nil || s.cursor[0] != s.otherRow(0)) {
		m.focusPlan()
		return nil
	}
	if m.vimOtherKey(msg) {
		return nil
	}
	if key == "esc" || key == "ctrl+c" {
		if q := s.questions[0]; s.single() && q.Kind == core.QuestionPermission && len(q.Options) > 0 {
			// Esc is the prompt's "No": the model is told and the turn
			// ends, as in Claude Code.
			s.picked[0] = map[int]bool{len(q.Options) - 1: true}
			return m.submitAnswers()
		}
		return m.declineQuestions()
	}
	if s.tab == len(s.questions) { // review
		switch key {
		case "up":
			s.reviewSel = 0
		case "down":
			s.reviewSel = 1
		case "left":
			s.tab--
		case "enter":
			if s.reviewSel == 1 {
				return m.declineQuestions()
			}
			for i := range s.questions {
				if s.answer(i) == "" {
					s.tab = i // an unanswered question: go back to it
					return nil
				}
			}
			return m.submitAnswers()
		}
		return nil
	}
	q := s.questions[s.tab]
	cur := s.cursor[s.tab]
	otherRow := s.otherRow(s.tab)
	// A number key picks its numbered row: an option is selected as with
	// Enter, and the free-text row's number only moves the cursor there so
	// typing starts (while the cursor is on that row, digits are text). The
	// unnumbered Next row (multi-select) is not a number target.
	if r, ok := questionNumber(msg); ok && cur != otherRow {
		numbered := len(q.Options)
		if otherRow >= 0 {
			numbered++ // the free-text row is numbered too
		}
		if r < 0 || r >= numbered {
			return nil // a number past the numbered rows: ignore
		}
		if r == otherRow {
			s.cursor[s.tab] = r
			return nil
		}
		s.cursor[s.tab] = r
		return m.selectQuestionRow()
	}
	switch key {
	case "up":
		if cur > 0 {
			s.cursor[s.tab]--
		}
		return nil
	case "down":
		if cur < s.rows()-1 {
			s.cursor[s.tab]++
		}
		return nil
	case "left":
		if !s.single() && s.tab > 0 {
			s.tab--
		}
		return nil
	case "right", "tab":
		if !s.single() {
			s.tab++
		}
		return nil
	case "enter":
		return m.selectQuestionRow()
	case " ":
		if q.MultiSelect && cur != otherRow {
			if cur < len(q.Options) {
				s.picked[s.tab][cur] = !s.picked[s.tab][cur]
			}
			return nil
		}
	}
	// Typing on the free-text row.
	if cur == otherRow {
		switch msg.Type {
		case tea.KeyBackspace:
			if r := []rune(s.other[s.tab]); len(r) > 0 {
				s.other[s.tab] = string(r[:len(r)-1])
			}
		case tea.KeyRunes, tea.KeySpace:
			s.other[s.tab] += normalizePaste(string(msg.Runes))
			if msg.Type == tea.KeySpace && len(msg.Runes) == 0 {
				s.other[s.tab] += " "
			}
		default:
			return nil
		}
		if q.MultiSelect {
			s.picked[s.tab][otherRow] = strings.TrimSpace(s.other[s.tab]) != ""
		}
	}
	return nil
}

// selectQuestionRow commits the current question row as Enter does: in
// multi-select it toggles the option (Next advances); in single-select it
// picks the row and advances (or submits), except on an empty free-text row,
// where Enter waits for text.
func (m *model) selectQuestionRow() tea.Cmd {
	s := m.question
	q := s.questions[s.tab]
	cur := s.cursor[s.tab]
	otherRow := s.otherRow(s.tab)
	switch {
	case q.MultiSelect && cur == s.nextRow():
		if s.advance() {
			return m.submitAnswers()
		}
	case q.MultiSelect:
		s.picked[s.tab][cur] = !s.picked[s.tab][cur]
	case cur == otherRow && strings.TrimSpace(s.other[s.tab]) == "":
		// Nothing typed yet: Enter waits for text.
	default:
		s.picked[s.tab] = map[int]bool{cur: true}
		if s.advance() {
			return m.submitAnswers()
		}
	}
	return nil
}

// questionNumber reports the zero-based row a digit key names (1 → row 0),
// for a single typed rune '1'..'9'. Paste and bracketed input are not keys.
func questionNumber(msg tea.KeyMsg) (int, bool) {
	if msg.Type != tea.KeyRunes || msg.Paste || len(msg.Runes) != 1 {
		return 0, false
	}
	r := msg.Runes[0]
	if r < '1' || r > '9' {
		return 0, false
	}
	return int(r - '1'), true
}

// submitAnswers sends the answers and writes the transcript block.
func (m *model) submitAnswers() tea.Cmd {
	s := m.question
	m.question = nil
	if s.choose != nil {
		return s.choose(m, s.answer(0))
	}
	if s.plan != nil && s.plan.modes != nil {
		return m.goOnWithPlan(s)
	}
	m.history = append(m.history, renderAnswered(m.styles, s.questions, s.answers(), flowWidth))
	m.markAnswered(s)
	if s.plan != nil {
		return m.submitPlan(s)
	}
	if s.questions[0].Action == actionAutoBlock {
		m.turnBlocked = false // they have just decided: do not offer it again
	}
	if q := &s.questions[0]; q.Kind == core.QuestionServer && q.URL != "" && s.answer(0) == core.AnswerOpenLink {
		m.openLink(q.URL)
	}
	c, id, answers, comment := m.opts.Client, s.approvalID, s.answers(), s.givenComment()
	if s.away {
		comment = core.AwayAnswer
	}
	if c == nil {
		return nil
	}
	if q := &s.questions[0]; asksSignIn(q) && s.answer(0) == core.AnswerSignIn && m.signInPlace() == "" {
		return m.signInForCall(q, id, answers)
	}
	return m.sendAnswer(false, func(ctx context.Context) error { return c.AnswerQuestions(ctx, id, answers, comment) })
}

var openLinkWith = openInBrowser // tests replace it

// openLink opens the address a server asked for, which the person has seen and
// agreed to. It checks the address itself: the daemon can be another one.
func (m *model) openLink(address string) {
	said := i18n.T("Opened in your browser. If nothing shows, open it yourself:")
	if _, err := mcp.CheckLink(address); err != nil {
		said = i18n.F("Not opened: %s.", err)
	} else if openLinkWith(address) != nil {
		said = i18n.T("No browser could be started here. Open it yourself:")
	}
	m.history = append(m.history, "  "+m.styles.dim.Render(said)+"\n  "+shownText(address)+"\n\n")
}

// declineQuestions tells the server and ends the turn, as Claude Code does.
func (m *model) declineQuestions() tea.Cmd {
	s := m.question
	m.question = nil
	if s.choose != nil || s.plan != nil && s.plan.modes != nil {
		return nil // nobody waits for the answer
	}
	m.history = append(m.history, renderDeclined(m.styles, s.questions, flowWidth))
	m.markAnswered(s)
	c, id, taskID := m.opts.Client, s.approvalID, s.taskID
	if s.agent != "" || s.questions[0].Kind == core.QuestionServer {
		// A subagent's prompt: refuse that action; main and the agent go on.
		// So does the turn when an MCP server gets no answer.
		if c == nil {
			return nil
		}
		return m.sendAnswer(true, func(ctx context.Context) error { return c.DecideApproval(ctx, id, core.ApprovalDenied, "user") })
	}
	if taskID == "" {
		taskID = m.taskID
	}
	if m.running {
		m.closeStream()
		m.running = false
		m.notify.turnEnd = turnStopped
	}
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := c.DecideApproval(ctx, id, core.ApprovalDenied, "user")
		if taskID != "" {
			_ = c.Interrupt(ctx, taskID, "permission_denied")
		}
		return questionAnsweredMsg{declined: true, err: err}
	}
}

// shownText is what the person decides on: anything hidden in it, such as a
// command written in invisible colours, is written out.
func shownText(s string) string {
	return termtext.Printable(strings.ReplaceAll(s, "\t", "    "))
}

// renderQuestionSheet draws the dialog in the prompt box's place.
func (m *model) renderQuestionSheet(width int) string {
	s, st := m.question, m.styles
	waits := m.questionWaits()
	said := m.saidQuestion(s)
	say := s.tongue()
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("─", max(1, width))) + "\n")
	// Tab bar.
	ask, ofServer := st.bold.Render(say.say(i18n.Mark("Ask"))), s.questions[0].Kind == core.QuestionServer
	if ofServer {
		ask = say.sayf(i18n.Mark("MCP server %s asks"), shownText(s.questions[0].From))
		if asksSignIn(&s.questions[0]) {
			ask = say.sayf(i18n.Mark("MCP server %s needs you to sign in"), shownText(s.questions[0].From))
		}
		ask = st.yellow.Render(ask)
		if s.agent != "" {
			ask += st.dim.Render(" · ") + st.cyan.Render("@"+shownText(s.agent))
		}
		b.WriteString("  " + ask + "\n")
		if s.questions[0].URL == "" {
			b.WriteString("  " + st.dim.Render(say.say(i18n.Mark("Answers go to this server. Do not enter passwords."))) + "\n")
		}
		ask = ""
	}
	if s.single() && s.questions[0].Kind != "" && !ofServer {
		// Permission and plan prompts are titled by what they are about,
		// and by the agent that asks when it is not main.
		title := st.bold.Render(said.header)
		if s.agent != "" {
			title += st.dim.Render(" · ") + st.cyan.Render("@"+shownText(s.agent))
		}
		b.WriteString("  " + title + "\n\n")
	} else if s.single() && ofServer {
		b.WriteString("\n")
	} else if s.single() {
		b.WriteString("  " + ask + st.dim.Render(" · ") + s.questions[0].Header + "\n\n")
	} else {
		bar := "  " + ask + " "
		for i, q := range s.questions {
			label := q.Header
			if s.answer(i) != "" {
				label += " ✔"
			}
			bar += tabLabel(st, label, i == s.tab) + " "
		}
		bar += tabLabel(st, say.say(i18n.Mark("Submit")), s.tab == len(s.questions))
		b.WriteString(bar + "\n\n")
	}
	selected := func(on bool, text string) string {
		if on {
			return st.cyan.Render(text)
		}
		return text
	}
	cursor := func(on bool) string {
		if on && !waits {
			return "  " + st.cyan.Render("❯") + " "
		}
		return "    "
	}
	hit := func(kind, i int, on bool) string {
		if waits {
			return ""
		}
		return st.hit(kind, i, on)
	}
	if s.tab == len(s.questions) { // review
		w := 0
		for _, q := range s.questions {
			w = max(w, lipgloss.Width(q.Header)+1)
		}
		for i, q := range s.questions {
			label := q.Header + ":"
			a := s.answer(i)
			if a == "" {
				a = st.dim.Render(say.say(i18n.Mark("(not answered)")))
			}
			b.WriteString("  " + st.bold.Render(label) + strings.Repeat(" ", w-lipgloss.Width(label)+2) + a + "\n")
		}
		b.WriteString("\n")
		for i, l := range []string{say.say(i18n.Mark("Submit answers")), say.say(i18n.Mark("Cancel"))} {
			b.WriteString(hit(hitEnter, i, s.reviewSel == i) + cursor(s.reviewSel == i) + st.dim.Render(fmt.Sprintf("%d. ", i+1)) + selected(s.reviewSel == i, l) + "\n")
		}
		b.WriteString("\n" + m.questionHint(say.say(i18n.Mark("↑/↓ to navigate · ←/→ to switch · enter to select · esc to cancel"))))
		return b.String()
	}
	q := s.questions[s.tab]
	cur := s.cursor[s.tab]
	var text []string
	inScript := false // of a workflow: from the first empty line on
	for _, para := range strings.Split(said.text, "\n") {
		if q.Action == actionWorkflow {
			para = shownText(para)
			inScript = inScript || para == ""
		}
		if q.Action == actionAutoBlock || inScript || q.URL != "" && para == q.URL {
			// Every space of a command counts.
			for _, line := range commandLines(para, width-4) {
				text = append(text, "  "+line)
			}
			continue
		}
		if strings.TrimSpace(para) == "" {
			text = append(text, "")
			continue
		}
		for _, line := range wrapExact(shownText(para), max(10, width-4)) {
			text = append(text, "  "+line)
		}
	}
	comment := s.commentLines(st, width, say)
	room := max(12, m.height-12-len(comment))
	if waits {
		room = max(12, room-4) // the prompt line is drawn too
	}
	if q.Kind == core.QuestionPermission { // rows that take more than a line
		for i, o := range q.Options {
			room -= len(wrapExact(shownText(said.labels[i]), max(10, width-7))) - 1
			if o.Description != "" {
				room -= len(wrapExact(shownText(said.about[i]), max(10, width-9)))
			}
		}
		room = max(5, room)
	}
	s.page = 0
	if (q.Action == actionWorkflow || q.Kind == core.QuestionPermission && q.Action == "") && m.height > 0 && len(text) > room {
		text = s.scriptWindow(st, text, room)
	} else if (q.Action != "" || q.URL != "" || s.plan != nil) && m.height > 0 && len(text) > room {
		// The command pages; the reason and the question under it stay, if they are short (PRD-061).
		end := len(text)
		for i, n := len(text)-1, 0; i >= len(text)-min(8, room-5) && n < 2; i-- {
			if text[i] == "" {
				end, n = i, n+1
			}
		}
		text = append(s.scriptWindow(st, text[:end], room-len(text)+end), text[end:]...)
	}
	b.WriteString(strings.Join(text, "\n") + "\n")
	if note := m.signInNote(&q); note != "" {
		b.WriteString("\n  " + strings.Join(wrapExact(note, max(10, width-4)), "\n  ") + "\n")
	}
	b.WriteString("\n")
	box := func(i int) string {
		if !q.MultiSelect {
			return ""
		}
		if s.picked[s.tab][i] {
			return "[✔] "
		}
		return "[ ] "
	}
	descIndent := "       "
	if q.MultiSelect {
		descIndent = "           "
	}
	for i, o := range q.Options {
		on := cur == i
		label := shownText(m.signInLabel(&q, o.Label, said.labels[i], say))
		if !q.MultiSelect && s.picked[s.tab][i] {
			label += " ✔"
		}
		head := cursor(on) + st.dim.Render(fmt.Sprintf("%d. ", i+1)) + box(i)
		for _, line := range wrapExact(label, max(10, width-lipgloss.Width(head))) {
			b.WriteString(hit(hitEnter, i, on) + head + selected(on, line) + "\n")
			head = strings.Repeat(" ", lipgloss.Width(head))
		}
		if o.Description != "" {
			desc := shownText(said.about[i])
			lines := []string{truncate(desc, max(10, width-len(descIndent)-2))}
			if q.Kind == core.QuestionPermission { // the rule it saves: all of it
				lines = wrapExact(desc, max(10, width-len(descIndent)-2))
			}
			for _, l := range lines {
				b.WriteString(hit(hitEnter, i, on) + descIndent + st.dim.Render(l) + "\n")
			}
		}
		if on {
			for _, l := range comment {
				b.WriteString(descIndent + l + "\n")
			}
		}
	}
	otherRow := s.otherRow(s.tab)
	otherText := s.other[s.tab]
	esc := say.say(i18n.Mark("esc to cancel"))
	if otherRow < 0 {
		// No free-text row (permission prompt).
	} else if cur == otherRow && s.vim != nil && otherText != "" {
		otherText, esc = s.vimOtherText(say)
	} else if otherText == "" {
		otherText = say.say(i18n.Mark("Type something else"))
		if cur == otherRow {
			// The typing cursor sits on the free-text row as soon as it is
			// selected, even before anything is typed.
			otherText = st.dim.Render(otherText) + "█"
		}
	} else if cur == otherRow {
		otherText += "█"
	}
	if s.other[s.tab] != "" && otherRow >= 0 {
		otherText = strings.Join(fieldLines(otherText, max(10, width-9)), "\n"+descIndent)
	}
	if otherRow >= 0 {
		b.WriteString(hit(hitMove, otherRow, cur == otherRow) + cursor(cur == otherRow) + st.dim.Render(fmt.Sprintf("%d. ", otherRow+1)) + box(otherRow) + otherText + "\n")
	}
	if q.MultiSelect {
		number := "   "
		if m.opts.ScreenReader != "" {
			number = fmt.Sprintf("%d. ", s.nextRow()+1) // chosen by it (screen_reader.go)
		}
		b.WriteString(hit(hitEnter, s.nextRow(), cur == s.nextRow()) + cursor(cur == s.nextRow()) + number + selected(cur == s.nextRow(), say.say(i18n.Mark("Next"))) + "\n")
	}
	if s.counting() {
		b.WriteString("\n")
		for _, line := range wrapText(s.countdown(time.Now(), say), max(10, width-2)) {
			b.WriteString("  " + st.yellow.Render(line) + "\n")
		}
	}
	hint := say.say(i18n.Mark("↑/↓ to navigate · "))
	if !s.single() {
		hint += say.say(i18n.Mark("←/→ to switch · "))
	}
	switch {
	case q.MultiSelect:
		hint += say.say(i18n.Mark("space to toggle · "))
	case s.single():
		hint += say.say(i18n.Mark("enter to submit · "))
	default:
		hint += say.say(i18n.Mark("enter to select · "))
	}
	hint += s.planHint(say) + esc
	if s.takesComment() {
		hint = s.commentHint(width, say)
	} else if s.noComment {
		hint = s.whyNoComment(say)
	}
	b.WriteString("\n" + m.questionHint(hint))
	return b.String()
}

// questionHint is the sheet's last line: its keys, or how to get to them
// while the person is writing something else.
func (m *model) questionHint(keys string) string {
	say := m.question.tongue()
	if s := m.question; s.idle > 0 {
		if left := time.Until(s.idleSince.Add(s.idle)).Round(time.Second); left <= idleShown {
			return m.styles.yellow.Render("  "+say.sayf(i18n.Mark("OnlyBash goes on without an answer in 0:%02d · any key to wait"), max(0, int(left.Seconds())))) + "\n"
		}
	}
	switch {
	case !m.questionWaits() && m.clickWaits(m.question):
		return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Click it once more, or press Enter, to answer"))) + "\n"
	case !m.questionWaits() && m.stray:
		return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Enter once more to answer · esc to cancel"))) + "\n"
	case !m.questionWaits():
		return "  " + m.styles.dim.Render(keys) + "\n"
	case m.searching():
		return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Close the search to answer"))) + "\n"
	case m.confirming():
		return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Answer the (y/n) above first"))) + "\n"
	case !m.hasDraft(): // a list has the focus
		return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Press esc to answer"))) + "\n"
	}
	return "  " + m.styles.yellow.Render(say.say(i18n.Mark("Send, clear or stash your draft (ctrl+s) to answer"))) + "\n"
}

func tabLabel(st *styles, label string, active bool) string {
	if active && st.plain {
		return "[" + label + "]" // no colour to tell it by
	}
	if active {
		return st.bold.lipgloss().Reverse(true).Render(" " + label + " ")
	}
	return " " + label + " "
}

//go:noinline
func whoAsked(qs []core.Question) string {
	if qs[0].Kind == core.QuestionServer {
		return i18n.F("the MCP server %s", shownText(qs[0].From))
	}
	if qs[0].Kind == core.QuestionPlan {
		return i18n.T("OnlyBash's plan")
	}
	return i18n.T("OnlyBash's questions")
}

// renderAnswered is the transcript block after the user answers.
func renderAnswered(st *styles, qs []core.Question, answers map[string]string, width int) string {
	var b textBuilder
	if len(qs) == 1 && qs[0].Kind == core.QuestionPermission {
		// The tool row shows what ran; a "No" shows as its result.
		return ""
	}
	if len(qs) == 1 && qs[0].Kind == core.QuestionPlan && strings.HasPrefix(answers[qs[0].Question], "Yes") {
		return st.accent.Render("●") + " " + i18n.T("User approved OnlyBash's plan") + " " + st.dim.Render("("+saidAnswer(&qs[0], answers[qs[0].Question])+")") + "\n\n"
	}
	if asksSignIn(&qs[0]) {
		return "" // what follows says it
	}
	b.WriteString(st.accent.Render("●") + " " + i18n.F("Answered %s:", whoAsked(qs)) + "\n")
	for i, q := range qs {
		asked := "· " + oneLine(q.Question) + " → "
		if q.Kind == core.QuestionPlan {
			asked = "" // not the whole plan again, on one line
		}
		prefix := "     "
		if i == 0 {
			prefix = "  " + st.dim.Render("⎿ ") + " "
		}
		b.WriteString(prefix + st.dim.Render(truncate(asked+saidAnswer(&q, answers[q.Question]), max(10, width-6))) + "\n")
	}
	return b.String() + "\n"
}

// renderDeclined is the transcript block after the user declines.
func renderDeclined(st *styles, qs []core.Question, width int) string {
	if qs[0].Kind == core.QuestionPlan {
		return st.accent.Render("●") + " " + i18n.T("User rejected OnlyBash's plan") + "\n\n"
	}
	var b textBuilder
	b.WriteString(st.accent.Render("●") + " " + i18n.F("Declined to answer %s:", whoAsked(qs)) + "\n")
	for i, q := range qs {
		prefix := "     "
		if i == 0 {
			prefix = "  " + st.dim.Render("⎿ ") + " "
		}
		labels := make([]string, len(q.Options))
		for j, o := range q.Options {
			labels[j] = saidAnswer(&q, o.Label)
		}
		b.WriteString(prefix + st.dim.Render(truncate("· "+oneLine(q.Question)+" ("+strings.Join(labels, " / ")+")", max(10, width-6))) + "\n")
	}
	return b.String() + "\n"
}

// wrapText breaks s into lines of at most width cells at spaces.
func wrapText(s string, width int) []string {
	var lines []string
	line := ""
	var words []string
	for _, w := range strings.Fields(s) {
		// The terminal would cut a longer word, hiding part of a command.
		if lipgloss.Width(w) > width {
			n, start := 0, 0
			for i, r := range w {
				rw := lipgloss.Width(string(r))
				if n+rw > width {
					words, n, start = append(words, w[start:i]), 0, i
				}
				n += rw
			}
			w = w[start:]
		}
		words = append(words, w)
	}
	for _, w := range words {
		if line != "" && lipgloss.Width(line+" "+w) > width {
			lines = append(lines, line)
			line = w
			continue
		}
		if line == "" {
			line = w
		} else {
			line += " " + w
		}
	}
	return append(lines, line)
}

// wrapExact is wrapText for what a person decides about: where wrapping at
// spaces would drop some, the lines are cut at the width instead.
func wrapExact(s string, width int) []string {
	if oneLine(s) == s {
		return wrapText(s, width)
	}
	return commandLines(s, width)
}

// oneLine collapses a multi-line question for the transcript summary.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// openAgentQuestion shows a subagent's pending permission prompt when no
// other dialog is open. Subagents of an interactive conversation ask the
// person (the server records the question on the agent's own task); the
// subagent poll finds it, and this puts it in front of the user.
func (m *model) openAgentQuestion() {
	if q := m.question; q != nil && q.agent != "" {
		for _, e := range m.subagents {
			if (e.TaskID == q.taskID || e.activeTask() == q.taskID) && e.Asking == nil && q.counting() {
				m.question = nil // its time ran out
			}
		}
	}
	if m.question != nil || m.overlay != nil {
		return
	}
	for _, e := range m.subagents {
		if e.Asking == nil || !e.live() {
			continue
		}
		id, _ := e.Asking.Data["approval_id"].(string)
		if id == "" || m.answeredApprovals[id] {
			continue
		}
		ev := *e.Asking
		if ev.TaskID == "" {
			ev.TaskID = e.activeTask()
		}
		m.openQuestions(&ev)
		return
	}
}

// askingAgent names the subagent whose task asks, or "" for main.
func (m *model) askingAgent(taskID string) string {
	if taskID == "" || taskID == m.taskID {
		return ""
	}
	for _, e := range m.subagents {
		if e.TaskID == taskID || e.activeTask() == taskID {
			if e.Teammate != "" || e.Name != "" {
				return e.displayName()
			}
			return i18n.T("agent")
		}
	}
	return ""
}

// markAnswered remembers a prompt the user dealt with, so the poll does not
// reopen it before the agent's question.answered event arrives.
func (m *model) markAnswered(s *questionSheet) {
	if s == nil || s.approvalID == "" {
		return
	}
	if m.answeredApprovals == nil {
		m.answeredApprovals = map[string]bool{}
	}
	m.answeredApprovals[s.approvalID] = true
}

// renderRuleSaved says that a rule was saved from the permission prompt, or
// why not (PRD-074).
func renderRuleSaved(st *styles, ev *core.Event) string {
	rule, _ := ev.Data["rule"].(string)
	file, _ := ev.Data["file"].(string)
	if why, _ := ev.Data["error"].(string); why != "" {
		return st.yellow.Render("⚠ "+i18n.F("%s was not saved, so you will be asked again: %s", plainLine(rule), plainLine(why))) + "\n"
	}
	return st.dim.Render("  "+i18n.F("Saved %s in %s · /permissions to remove it", plainLine(rule), plainLine(file))) + "\n"
}
