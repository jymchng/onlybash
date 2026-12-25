package tui

// A permission prompt or question never takes the keys of a person who is
// doing something else (cards #276, #312). Claude Code 2.1.339: "permission prompts
// and questions … wait while you have an unsent message: send, clear or stash
// it (Ctrl+S) to answer".

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// questionPause is how long a prompt that has just come up takes only esc
// (not even that when it waited for something to be closed):
// a key pressed then was meant for the prompt line. Text typed at a prompt
// that takes none starts it again, so the Enter after it is no answer.
const questionPause = 700 * time.Millisecond

// questionWaits reports an open question that takes no key, because
// something else does: it is answered once that is closed. It holds for every
// panel, since openPanel is what gives a panel its keys and its place.
func (m *model) questionWaits() bool {
	if m.question == nil {
		return false
	}
	_, panel := m.openPanel()
	return panel || m.overlay != nil || m.hasDraft() || m.searching() || m.listFocused() || m.confirming()
}

func (m *model) hasDraft() bool {
	return m.input.Value() != "" || len(m.pasteHead) > 0 || len(m.pasteTail) > 0 || m.shellMode
}

// searching reports an open search, of the history or the conversation.
func (m *model) searching() bool { return m.histSearch != nil || m.find != nil }

// listFocused reports that the keys move in a list around the prompt line.
func (m *model) listFocused() bool {
	return m.menuOpen || m.mentionOpen || m.panelFocus || m.bgFocus
}

// confirming reports that the next line answers a (y/n) of a command.
func (m *model) confirming() bool {
	return m.confirmRestart || m.confirmSchedule != nil || m.flow != nil && m.flow.confirmCancel
}

// questionReady reports a question that is in view and takes the keys.
//
//go:noinline
func (m *model) questionReady() bool { return m.question != nil && !m.questionWaits() }

// questionBehind says that a question waits behind the panel or the hub.
func (m *model) questionBehind() string {
	if m.question == nil {
		return ""
	}
	return "  " + m.styles.yellow.Render("A question is waiting · close this to answer")
}

// settleQuestion starts the pause when the question starts to take keys: it
// opened, or what it waited for is gone. A question with a time limit waits
// for a person who is busy here.
func (m *model) settleQuestion() (hold tea.Cmd) {
	s := m.question
	if s == nil {
		return nil
	}
	waits := m.questionWaits()
	if s.counting() && waits {
		hold = m.holdQuestion()
	}
	if waits {
		s.waited = true
	} else if !s.ready {
		s.pauseEnds = time.Now().Add(questionPause)
	}
	s.ready = !waits
	return hold
}

// questionKey gives a key to the question, unless it was meant for the
// prompt line.
func (m *model) questionKey(msg tea.KeyMsg) tea.Cmd {
	s := m.question
	switch msg.String() { // reading answers nothing
	case "pgup", "pgdown":
		if s.page > 0 { // more of a script or command
			if s.scroll += s.page; msg.String() == "pgup" {
				s.scroll -= 2 * s.page
			}
			return nil
		}
	}
	switch msg.String() {
	case "pgup":
		m.scrollBy(m.page())
		return m.maybeLoadEarlier()
	case "pgdown":
		m.scrollBy(-m.page())
		return nil
	}
	text := msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace
	// Tab only opens the comment field, and what is typed there is no answer:
	// neither is lost. The Enter that sends it waits for the pause.
	comment := s.takesComment() && (msg.Type == tea.KeyTab || s.comment && text)
	if comment && text && time.Now().Before(s.pauseEnds) {
		s.pauseEnds = time.Now().Add(questionPause)
	}
	// The esc after the one that closed a panel is not a "No" either.
	if !comment && (msg.String() != "esc" || s.waited) && time.Now().Before(s.pauseEnds) {
		if text || msg.Type == tea.KeyEnter {
			s.pauseEnds = time.Now().Add(questionPause) // still typing
		}
		return nil
	}
	if text && !s.takesText(msg) {
		s.pauseEnds = time.Now().Add(questionPause)
		return nil
	}
	return m.handleQuestionKey(msg)
}

// takesText reports whether typed text means something to the question here:
// on the free-text row, a row's number, or space on a box.
func (s *questionSheet) takesText(msg tea.KeyMsg) bool {
	if s.tab == len(s.questions) {
		return false
	}
	if s.comment {
		return true
	}
	if s.cursor[s.tab] == s.otherRow(s.tab) {
		return true
	}
	_, number := questionNumber(msg)
	return number || msg.String() == " " && !msg.Paste && s.questions[s.tab].MultiSelect
}

// clearDraft empties the prompt line; ↑ brings the text back.
func (m *model) clearDraft() {
	if raw := m.composedInput(); raw != "" {
		if m.shellMode {
			raw = "!" + raw
		}
		m.recordInput(raw)
	}
	m.leaveShellMode()
	m.input.Reset()
	m.pasteHead, m.pasteTail = nil, nil
	m.menuOpen, m.mentionOpen = false, false
	if m.vim != nil { // as after sending
		m.vim.forget()
		m.vim.seen = ""
	}
}

// dropQuestion closes the prompt of a task that was stopped from the prompt
// line: nobody waits for its answer.
func (m *model) dropQuestion(taskID string) {
	if s := m.question; s != nil && (s.taskID == taskID || s.taskID == "" && s.agent == "") {
		m.question = nil
		m.markAnswered(s)
	}
}
