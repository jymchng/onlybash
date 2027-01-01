package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/changelog"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/plugins"
)

// Every field of a list or sheet has each key that was typed in it, once and
// in order, however many of them one read brings.
func TestTypedLettersReachTheirField(t *testing.T) {
	const typed = "aab cä/d 2b.j"
	ask := func(m *model, q core.Question) *questionSheet {
		m.question = &questionSheet{approvalID: "apr_1", taskID: "tsk_1", ready: true, questions: []core.Question{q},
			cursor: make([]int, 1), picked: []map[int]bool{{}}, other: make([]string, 1), comments: map[int]string{}}
		return m.question
	}
	for name, open := range map[string]func(*model) func(*model) string{
		"the prompt": func(m *model) func(*model) string { return (*model).composedInput },
		"/model": func(m *model) func(*model) string {
			m.picker = &modelPicker{}
			return func(m *model) string { return m.picker.filter }
		},
		"/resume": func(m *model) func(*model) string {
			m.resumePanel = newResumePicker(nil, "", nil, m.styles, m.errTextLater())
			return func(m *model) string { return m.resumePanel.query }
		},
		"/resume, a name": func(m *model) func(*model) string {
			m.resumePanel = newResumePicker(nil, "", nil, m.styles, m.errTextLater())
			m.resumePanel.look.name = new(string)
			return func(m *model) string { return *m.resumePanel.look.name }
		},
		"/search": func(m *model) func(*model) string {
			m.openSearch("")
			return func(m *model) string { return m.find.query }
		},
		"ctrl+r": func(m *model) func(*model) string {
			m.openHistorySearch()
			return func(m *model) string { return m.histSearch.query }
		},
		"/permissions": func(m *model) func(*model) string {
			m.permPanel = &permSheet{tab: permTabAllow}
			return func(m *model) string { return m.permPanel.search }
		},
		"/permissions, a rule": func(m *model) func(*model) string {
			m.permPanel = &permSheet{tab: permTabAllow, form: &permForm{list: "allow"}}
			return func(m *model) string { return m.permPanel.form.input }
		},
		"/plugin": func(m *model) func(*model) string {
			m.pluginPanel = &pluginSheet{tab: tabDiscover}
			return func(m *model) string { return m.pluginPanel.query }
		},
		"/plugin, a marketplace": func(m *model) func(*model) string {
			m.pluginPanel = &pluginSheet{adding: true}
			return func(m *model) string { return string(m.pluginPanel.text) }
		},
		"/plugin, an option": func(m *model) func(*model) string {
			m.pluginPanel = &pluginSheet{form: &pluginForm{ids: []string{"a"}, options: []plugins.Option{{Key: "a"}}}}
			return func(m *model) string { return string(m.pluginPanel.form.text) }
		},
		"/skills": func(m *model) func(*model) string {
			m.skillsPanel = &skillsSheet{searching: true}
			return func(m *model) string { return m.skillsPanel.query }
		},
		"/theme, a name": func(m *model) func(*model) string {
			m.themes = m.themeList()
			m.themes.edit = &themeEditor{naming: true}
			return func(m *model) string { return m.themes.edit.text }
		},
		"/changelog": func(m *model) func(*model) string {
			m.info = &infoSheet{tabs: []string{"Changelog"}, log: &changelogView{all: changelog.Releases()}}
			return func(m *model) string { return m.info.log.query }
		},
		"/export": func(m *model) func(*model) string {
			m.info = &infoSheet{tabs: []string{"Export"}, export: &exportView{naming: true}}
			return func(m *model) string { return m.info.export.name }
		},
		"/config": func(m *model) func(*model) string {
			m.openInfo("Config")
			return func(m *model) string { return m.info.config.query }
		},
		"/rewind, a wish": func(m *model) func(*model) string {
			m.rewindPanel = &rewindSheet{menu: &rewindMenu{rows: []rewindRow{{"a", "from"}}, wish: "a"}}
			return func(m *model) string { return m.rewindPanel.menu.wish[1:] }
		},
		"the plan": func(m *model) func(*model) string {
			m.lastPlan = "one\ntwo"
			m.openLastPlan()
			return func(m *model) string { return m.side.plan.draft }
		},
		"/agents": func(m *model) func(*model) string {
			m.overlay = &overlayState{loaded: true}
			return func(m *model) string { return m.overlay.input }
		},
		"/agents, a search": func(m *model) func(*model) string {
			m.overlay = &overlayState{loaded: true, searching: true}
			return func(m *model) string { return m.overlay.query }
		},
		"/agents, a name": func(m *model) func(*model) string {
			m.overlay = &overlayState{loaded: true, renaming: true}
			return func(m *model) string { return m.overlay.renameText }
		},
		"/agents, a reply": func(m *model) func(*model) string {
			m.overlay = &overlayState{loaded: true, replying: true}
			return func(m *model) string { return m.overlay.replyText }
		},
		"a question's own answer": func(m *model) func(*model) string {
			s := ask(m, core.Question{Options: []core.QuestionOption{{Label: "One"}, {Label: "Two"}}})
			s.cursor[0] = s.otherRow(0)
			return func(m *model) string { return m.question.other[0] }
		},
		"a comment": func(m *model) func(*model) string {
			s := ask(m, core.Question{Kind: core.QuestionPermission, Options: []core.QuestionOption{{Label: "Yes", Comment: true}, {Label: "No", Comment: true}}})
			s.comment = true
			return func(m *model) string { return m.question.comments[0] }
		},
	} {
		for _, burst := range []int{1, 2, 3, 5} {
			m := waitingModel()
			field := open(&m)
			_ = m.View() // Bubble Tea draws after each message
			for rest := []rune(typed); len(rest) > 0; {
				n := min(burst, len(rest))
				k := tea.KeyMsg{Type: tea.KeyRunes, Runes: rest[:n]}
				if n == 1 && rest[0] == ' ' {
					k.Type = tea.KeySpace // as Bubble Tea reads one that comes alone
				}
				if m.question != nil {
					m.question.pauseEnds = time.Time{}
				}
				next, _ := m.Update(k)
				m, rest = next.(model), rest[n:]
				_ = m.View()
			}
			if got := field(&m); got != typed {
				t.Errorf("%s, %d at a time: %q was typed and there is %q", name, burst, typed, got)
				break
			}
		}
	}
}
