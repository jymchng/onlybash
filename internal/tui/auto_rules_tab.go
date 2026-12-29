package tui

// The "Auto mode" tab of /permissions: the person's rules for auto mode's
// judge (settings autoMode), and an allow rule from a blocked command.

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

var autoTabText = i18n.Mark("In auto mode a model checks calls against these entries. Your changes are saved in your user settings and count from the next message.")

// autoListText says what a list of autoMode does.
var autoListText = map[string]string{
	"hard_deny":   i18n.Mark("always block, also when you ask for it"),
	"soft_deny":   i18n.Mark("block, unless you ask for exactly it"),
	"allow":       i18n.Mark("exceptions to soft_deny"),
	"environment": i18n.Mark("what is yours and trusted, and what is sensitive"),
}

// permTabs are the tabs there are: the last one only where auto mode is.
func (m *model) permTabs() []string {
	if m.opts.NoAuto {
		return allPermTabs[:permTabAuto]
	}
	return allPermTabs
}

func (m *model) autoEntries() []config.PermissionRule {
	entries := config.AutoModeEntries(m.ruleSources())
	for i := range entries {
		if entries[i].Scope == config.ScopeFlag {
			entries[i].Scope = scopeCLI
		}
	}
	return entries
}

func autoEntryText(r config.PermissionRule) string {
	if r.Rule == core.AutoModeDefaults {
		return i18n.F("the built-in entries (%s)", r.Rule)
	}
	return oneLine(r.Rule)
}

func autoEntryLabel(r config.PermissionRule) string {
	return fmt.Sprintf("%-11s  %s", r.List, autoEntryText(r))
}

// autoListKey chooses the list of a new entry.
func (m *model) autoListKey(key string) {
	f := m.permPanel.form
	switch key {
	case "esc":
		m.permPanel.form = nil
	case "up":
		f.choice = max(0, f.choice-1)
	case "down":
		f.choice = min(len(config.AutoModeLists)-1, f.choice+1)
	case "1", "2", "3", "4":
		f.choice = int(key[0] - '1')
		f.list = config.AutoModeLists[f.choice]
	case "enter":
		f.list = config.AutoModeLists[f.choice]
	}
}

func (m *model) saveAutoEntry(text string) {
	s := m.permPanel
	changed, err := config.EditAutoModeEntry(s.form.list, text, true)
	if err != nil {
		s.form.err = i18n.T("Not saved. ") + m.errText(err, i18n.T("press enter."))
		return
	}
	if changed {
		s.changes = append(s.changes, i18n.F("Added auto mode %s entry %s", s.form.list, text))
	}
	s.form = nil
}

func (m *model) renderAutoForm(width int, line func(string), pointer func(bool, string) string) {
	f, st := m.permPanel.form, m.styles
	line(st.bold.Render(i18n.T("Add an entry for auto mode")))
	if f.list == "" {
		for i, l := range config.AutoModeLists {
			line(pointer(i == f.choice, fitWidth(fmt.Sprintf("%d. %-11s  %s", i+1, l, i18n.Look(autoListText[l])), max(10, width-6))))
		}
		line(st.dim.Render(i18n.T("↑/↓ to navigate · enter to select · esc to cancel")))
		return
	}
	line(st.dim.Render(f.list + ": " + i18n.Look(autoListText[f.list])))
	line(i18n.T("In your own words"))
	in := wrapText(f.input, max(10, width-6))
	for i, l := range in {
		line(map[bool]string{true: "> ", false: "  "}[i == 0] + l)
	}
	if len(in) == 0 {
		line("> " + st.dim.Render(i18n.T("Database migrations without the migrations tool")))
	}
	if f.err != "" {
		line(st.red.Render(f.err))
	}
	line(st.dim.Render(i18n.T("enter to save · esc to cancel")))
}

func (m *model) renderAutoConfirm(width int, line func(string), pointer func(bool, string) string) {
	c, st := m.permPanel.confirm, m.styles
	fixed := c.rule.Scope != config.ScopeUser
	title := i18n.F("Delete this %s entry?", c.rule.List)
	if fixed {
		title = i18n.F("An entry of %s", c.rule.List)
	}
	line(st.bold.Render(title))
	text := autoEntryText(c.rule)
	for _, l := range wrapText(text, max(10, width-6)) {
		line("  " + l)
	}
	line("  " + st.dim.Render(scopeFrom(c.rule.Scope)))
	if fixed {
		line(i18n.T("It can't be deleted here."))
		line(st.dim.Render(i18n.T("esc to go back")))
		return
	}
	if c.rule.Rule == core.AutoModeDefaults {
		line(i18n.T("Only your own entries of this list count then, if there are any."))
	}
	line(pointer(c.yes, i18n.T("Yes, delete")))
	line(pointer(!c.yes, i18n.T("No, cancel")))
	line(st.dim.Render(i18n.T("enter to confirm · esc to cancel")))
}

// blockedRule is the allow rule for exactly the blocked command, "" when a
// rule cannot say that: a * would stand for anything, and of a line with
// several commands each needs its own.
func blockedRule(r blockRow) string {
	if r.auto == nil || !r.auto.Approvable || r.auto.Tool != "bash" || strings.ContainsAny(r.auto.Detail, "*&|;<>`$()\\\n") {
		return ""
	}
	return "Bash(" + r.auto.Detail + ")"
}

// ruleFromBlock asks where to save an allow rule for the selected command.
func (m *model) ruleFromBlock() {
	s := m.permPanel
	rows := m.blockRows()
	if !s.focus || s.sel >= len(rows) {
		return
	}
	if _, whole := m.blockText(rows[s.sel]); !whole {
		return
	}
	if rule := blockedRule(rows[s.sel]); rule != "" {
		s.form = &permForm{list: "allow", rule: rule}
	}
}
