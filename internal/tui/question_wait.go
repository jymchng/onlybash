package tui

// A permission prompt or question never takes the keys of a person who is
// typing something else (card #276). Claude Code 2.1.339: "permission prompts
// and questions … wait while you have an unsent message: send, clear or stash
// it (Ctrl+S) to answer".

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// questionPause is how long a prompt that has just come up takes only esc:
// a key pressed then was meant for the prompt line. Text typed at a prompt
// that takes none starts it again, so the Enter after it is no answer.
const questionPause = 700 * time.Millisecond

// questionWaits reports an open question that takes no key, because the
// person is writing: they answer once the draft is sent, cleared or stashed.
func (m model) questionWaits() bool {
	return m.question != nil && (m.hasDraft() || m.searchTyping())
}

func (m model) hasDraft() bool {
	return m.input.Value() != "" || len(m.pasteHead) > 0 || len(m.pasteTail) > 0 || m.shellMode
}

// searchTyping reports a search whose text is being typed.
func (m model) searchTyping() bool {
	return m.histSearch != nil || m.find != nil && m.find.active
}

// questionReady reports a question that is in view and takes the keys.
func (m model) questionReady() bool {
	return m.question != nil && !m.questionWaits() && m.overlay == nil && m.picker == nil && m.autocompact == nil
}

// settleQuestion starts the pause when the question starts to take keys: it
// opened, the draft before it is gone, or what covered it was closed. A
// question with a time limit waits for a person who is writing.
func (m *model) settleQuestion() (hold tea.Cmd) {
	s := m.question
	if s == nil {
		return nil
	}
	if s.counting() && m.questionWaits() {
		hold = m.holdQuestion()
	}
	ready := m.questionReady()
	if ready && !s.ready {
		s.pauseEnds = time.Now().Add(questionPause)
	}
	s.ready = ready
	return hold
}

// questionKey gives a key to the question, unless it was meant for the
// prompt line.
func (m *model) questionKey(msg tea.KeyMsg) tea.Cmd {
	s := m.question
	text := msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace
	if msg.String() != "esc" && time.Now().Before(s.pauseEnds) {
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
