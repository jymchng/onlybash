package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// panel is what takes the keys and the prompt box's place while it is open.
type panel struct {
	key  func(*model, tea.KeyMsg) tea.Cmd
	view func(m *model, width int) string
}

// indentedLines writes a sheet's lines. Not inlined, and so neither is what it
// returns: a copy at each call made the binary 20 KB larger (PRD-036).
//
//go:noinline
func indentedLines(b *textBuilder) func(string) {
	return func(text string) { b.WriteString("  " + text + "\n") }
}

// cutLines writes lines that end at width cells, after indent.
//
//go:noinline
func cutLines(b *textBuilder, indent string, width int) func(string) {
	return func(text string) { b.WriteString(indent + ansi.Truncate(text, width, "…") + "\n") }
}

// openPanel is the open panel. A panel gets its keys and is drawn only
// through here, so everything that has to know of an open one (a permission
// question that must wait, text typed in a burst) asks this and no list.
func (m *model) openPanel() (panel, bool) {
	switch {
	case m.leaving != nil:
		return panel{(*model).handleLeaveKey, (*model).renderLeaveSheet}, true
	case m.transcript != nil:
		return panel{(*model).handleTranscriptKey, (*model).renderTranscriptBar}, true
	case m.switchAsk != nil: // over the /model list
		return panel{(*model).handleSwitchKey, (*model).renderSwitchAsk}, true
	case m.picker != nil:
		return panel{(*model).handlePickerKey, func(m *model, width int) string { return m.renderModelPicker(width, m.height) }}, true
	case m.autocompact != nil:
		return panel{(*model).handleAutocompactKey, (*model).renderAutocompactSheet}, true
	case m.memoryPanel != nil:
		return panel{(*model).handleMemoryKey, (*model).renderMemorySheet}, true
	case m.pluginPanel != nil:
		return panel{(*model).handlePluginKey, (*model).renderPluginSheet}, true
	case m.skillsPanel != nil:
		return panel{(*model).handleSkillsKey, (*model).renderSkillsSheet}, true
	case m.runs != nil:
		return panel{(*model).handleRunsKey, (*model).renderRunsSheet}, true
	case m.bg != nil:
		return panel{(*model).handleBackgroundKey, (*model).renderBackgroundSheet}, true
	case m.info != nil:
		return panel{(*model).handleInfoKey, (*model).renderInfoSheet}, true
	case m.mcpPanel != nil:
		return panel{(*model).handleMCPKey, (*model).renderMCPSheet}, true
	case m.login != nil:
		return panel{(*model).handleLoginKey, (*model).renderLogin}, true
	case m.hooksPanel != nil:
		return panel{(*model).handleHooksKey, (*model).renderHooksSheet}, true
	case m.permPanel != nil:
		return panel{(*model).permissionsKey, (*model).renderPermissionsSheet}, true
	case m.themes != nil:
		return panel{(*model).handleThemeKey, (*model).renderThemePicker}, true
	case m.rewindPanel != nil:
		return panel{(*model).handleRewindKey, (*model).renderRewindSheet}, true
	case m.planFull():
		return panel{(*model).handlePlanKey, (*model).renderPlanScreen}, true
	case m.diff != nil:
		return panel{(*model).handleDiffKey, (*model).renderDiffPanel}, true
	case m.resumePanel != nil:
		return panel{
			func(m *model, k tea.KeyMsg) tea.Cmd { return m.updateResumePicker(k) },
			func(m *model, width int) string {
				return m.styles.dim.Render(strings.Repeat("▔", width)) + "\n" + m.resumePanel.View(width, m.height)
			},
		}, true
	}
	return panel{}, false
}
