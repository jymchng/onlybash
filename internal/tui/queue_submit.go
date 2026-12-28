package tui

import tea "github.com/charmbracelet/bubbletea"

// queueSubmit is Claude Code's chat:queueSubmit (ctrl+x enter): the draft is
// sent as it stands, also with a menu open, and while a turn runs it waits
// for the turn's end, a command that Enter would run at once too. ok is false
// when nothing has to wait: then it is Enter.
func (m *model) queueSubmit() (cmd tea.Cmd, ok bool) {
	m.menuOpen, m.mentionOpen = false, false
	if !m.running && !m.compacting || m.viewKey != "" || m.confirmRestart || m.confirmSchedule != nil || m.flow != nil && m.flow.confirmCancel {
		return nil, false
	}
	if m.cleanDraft() {
		return nil, true
	}
	raw := m.composedInput()
	text := m.expandPastes(raw)
	if text == "" {
		return nil, true
	}
	m.scroll = 0
	m.keepKeyword(text)
	if m.shellMode {
		raw, text = "!"+raw, "!"+text
		m.leaveShellMode()
	}
	m.recordInput(raw)
	m.enqueue(text)
	return nil, true
}
