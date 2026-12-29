package tui

// A permission prompt or question never takes the keys of a person who is
// doing something else (cards #276, #312). Claude Code 2.1.339: "permission prompts
// and questions … wait while you have an unsent message: send, clear or stash
// it (Ctrl+S) to answer".

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

// questionPause is how long a prompt that has just come up takes only esc
// (not even that when it waited for something to be closed):
// a key pressed then was meant for the prompt line.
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
	return m.menuOpen || m.mentionOpen || m.panelFocus || m.bgFocus || m.sideFocused()
}

// sideFocused reports that what is beside the conversation has ↑, ↓ and esc:
// a file that is read, or the list of turns.
func (m *model) sideFocused() bool {
	if m.side == nil || !m.sideShown() {
		return false
	}
	if m.planBeside() {
		return m.side.plan.focus
	}
	if f := m.side.file; f != nil {
		return f.focus
	}
	return m.side.d.focus == diffOnSource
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
	return "  " + m.styles.yellow.Render(i18n.T("A question is waiting · close this to answer"))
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
		s.pauseEnds, s.early, m.stray = time.Now().Add(questionPause), "", false
	}
	s.ready = !waits
	return hold
}

// questionKey gives a key to the question, unless it was meant for the
// prompt line: text that is no answer goes on to the draft (done is false),
// and the question then waits for that like for any draft.
func (m *model) questionKey(msg tea.KeyMsg) (cmd tea.Cmd, done bool) {
	s := m.question
	if s.page > 0 && (msg.Type == tea.KeyPgUp || msg.Type == tea.KeyPgDown) { // more of a script or command
		by := s.page
		if msg.Type == tea.KeyPgDown {
			by = -by
		}
		s.scroll -= by
		return nil, true
	}
	if m.planScrolls(msg) {
		return nil, true
	}
	if cmd, done := m.scrollKey(msg); done { // reading answers nothing
		return cmd, true
	}
	text := msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace
	early := time.Now().Before(s.pauseEnds)
	// Tab only opens the comment field, and what is typed there is no answer:
	// neither is lost. The Enter that sends it waits for the pause.
	comment := s.takesComment() && (msg.Type == tea.KeyTab || s.comment && text)
	if comment && text && early {
		s.pauseEnds = time.Now().Add(questionPause)
	}
	means := text && s.takesText(msg)
	if text && !means {
		return nil, m.strayText(msg)
	}
	// The esc after the one that closed a panel is not a "No" either.
	if !comment && early && (msg.String() != "esc" || s.waited) {
		if _, number := questionNumber(msg); number {
			s.early += string(msg.Runes)
		}
		if msg.Type == tea.KeyEnter {
			s.early, m.stray = "", false
		}
		if text || msg.Type == tea.KeyEnter {
			s.pauseEnds = time.Now().Add(questionPause) // still typing
		}
		return nil, true
	}
	s.early = ""
	if m.stray && msg.Type == tea.KeyEnter {
		m.stray = false
		return nil, true
	}
	m.stray = false
	return m.handleQuestionKey(msg), true
}

// strayText gives text that is no answer to the prompt line, with the digits
// typed just before it. Where the prompt line would not show it, it is
// dropped (true), and the next Enter is no answer.
func (m *model) strayText(msg tea.KeyMsg) (dropped bool) {
	s := m.question
	key := string(msg.Runes)
	command := m.vim != nil && m.vim.mode != vimInsert && !msg.Paste
	if msg.Alt || key == " " && s.early == "" || command && !strings.Contains("iIaAoO", key) {
		s.pauseEnds, m.stray = time.Now().Add(questionPause), true
		return true
	}
	if key == "?" { // the prompt line's own key, for the help
		s.early += key
	}
	if s.early != "" && !command {
		m.input.SetValue(s.early)
		m.input.CursorEnd()
	}
	s.early = ""
	return key == "?"
}

// strayInPanel reports a key to drop in a panel that approves something or
// asks: text that means nothing there, and the first Enter after it.
func (m *model) strayInPanel(msg tea.KeyMsg) bool {
	means := " "
	switch {
	case m.switchAsk != nil, m.hooksPanel != nil && m.hooksPanel.page != nil, m.mcpPanel != nil && m.mcpPanel.page != "":
	case m.pluginPanel != nil && m.pluginPanel.staged != nil:
		if means = " jkyn"; m.stray { // a "y" in a sentence
			means = " "
		}
	default:
		m.stray = false
		return false
	}
	switch msg.Type {
	case tea.KeyPgUp, tea.KeyPgDown:
		return false
	case tea.KeyRunes, tea.KeySpace:
		if key := string(msg.Runes); msg.Paste || !strings.Contains(means, key) {
			m.stray = true
			if m.switchAsk != nil {
				m.switchAsk.pauseEnds = time.Now().Add(questionPause)
			}
			return true
		}
		return false
	}
	was := m.stray
	m.stray = false
	return was && msg.Type == tea.KeyEnter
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
