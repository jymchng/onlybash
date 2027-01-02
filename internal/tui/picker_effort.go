package tui

// The effort in the list of /model: ←/→ choose it for the marked model, and
// what applies the model applies it, as in Claude Code.

import (
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

// pickerLevels are the levels to choose from for a model, none when it takes
// none, when the variable has set it, and for another conversation than this.
func (m *model) pickerLevels(provider, id string) (levels []string) {
	p := m.picker
	if p == nil || p.targetSession != "" && p.targetSession != m.sessionID || m.opts.effortFor(id).from == envvar.EffortLevel {
		return nil
	}
	for _, l := range config.EffortLevels {
		if m.opts.SavedEffort.Taken(provider, id, l) == l {
			levels = append(levels, l)
		}
	}
	if len(levels) < 2 {
		return nil
	}
	return levels
}

// pickerEffort is the level a model would run at: the chosen one as far as it
// takes it, else its own.
func (m *model) pickerEffort(provider, id string) string {
	level := m.picker.effort
	if level == "" {
		level = m.opts.effortFor(id).level
	}
	return m.opts.SavedEffort.Taken(provider, id, level)
}

func (m *model) slidePickerEffort(rows []pickerRow, up bool) {
	p := m.picker
	if p.sel >= len(rows) {
		return
	}
	r := rows[p.sel]
	levels := m.pickerLevels(r.provider.Name, r.model)
	if levels == nil {
		return
	}
	by := -1
	if up {
		by = 1
	}
	now := slices.Index(levels, firstNonEmptyStr(m.pickerEffort(r.provider.Name, r.model), defaultEffort(r.model), "medium"))
	if now < 0 { // a level of one's own has no place among them
		now = max(0, slices.Index(levels, "medium"))
	}
	p.effort = levels[min(max(0, now+by), len(levels)-1)]
}

// pickerEffortLine says the marked model's effort.
func (m *model) pickerEffortLine(b *textBuilder) {
	p, st := m.picker, m.styles
	rows := m.selectableRows()
	if p.sel >= len(rows) {
		return
	}
	r := rows[p.sel]
	if m.pickerLevels(r.provider.Name, r.model) == nil {
		return
	}
	level := firstNonEmptyStr(m.pickerEffort(r.provider.Name, r.model), "auto")
	if level == "max" {
		level += i18n.T(", this session only")
	}
	pickerLine(b, st.accent.Render(i18n.T("Effort: ")+level)+st.dim.Render(i18n.T(" · ←/→ to adjust")))
}

// pickedEffort is the level chosen for a model that was just applied, or "".
func (p *modelPicker) pickedEffort(m *model, provider, id string) string {
	if p == nil || p.effort == "" || m.pickerLevels(provider, id) == nil {
		return ""
	}
	return m.pickerEffort(provider, id)
}

// pickerEffortAsk is the question before a new effort for the model in use,
// when the provider would read a long conversation again.
func (m *model) pickerEffortAsk(provider, id, scope string) *switchAsk {
	level := m.picker.pickedEffort(m, provider, id)
	if level == "" || provider != m.provider || id != m.opts.Model {
		return nil
	}
	text := m.effortSwitchCost(level, scope == modelScopeSession)
	if text == "" {
		return nil
	}
	return &switchAsk{title: i18n.F("Change the effort to %s?", level), text: text, keep: firstNonEmptyStr(m.opts.effortFor(id).level, "auto"),
		yes: func(m *model) tea.Cmd { return m.setModel(provider, id, scope, "", false) },
		no:  func(*model) tea.Cmd { return nil }} // back to the list
}

// takeEffort applies the level chosen with the model in use, and returns what
// to say of it. max is never saved, as with /effort.
func (m *model) takeEffort(level, scope string) string {
	if level == "" {
		return ""
	}
	m.opts.Effort, m.opts.EffortPicked = level, true
	said := i18n.F(" · effort %s", level)
	if scope == modelScopeSession || level == "max" {
		if scope != modelScopeSession {
			said += i18n.T(" (this session only)")
		}
		return said
	}
	next, err := m.opts.SavedEffort.Save(m.currentModelName(), level)
	if err != nil {
		m.history = append(m.history, m.errorLine(i18n.T("Could not save the effort for new conversations: ")+err.Error()))
		return said
	}
	m.opts.SavedEffort = next
	return said
}
