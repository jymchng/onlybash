package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
)

func TestGermanCommands(t *testing.T) {
	inGerman(t)
	i18n.Use("en")
	english := slashCommandsWith("")
	i18n.Use("de")
	german := slashCommandsWith("", slashCommand{Name: "/mine", Description: "Exit OnlyBash", Skill: true})
	for i := range english {
		e, g := &english[i], &german[i]
		if e.Name != g.Name || e.Hint != g.Hint {
			t.Errorf("%s %s became %s %s: names and arguments are the same in every language", e.Name, e.Hint, g.Name, g.Hint)
		}
		if e.Description == g.Description {
			t.Errorf("%s: %q is not translated", e.Name, e.Description)
		}
		// What fits beside a long name in 100 columns, or what the English one takes.
		if w := lipgloss.Width(g.Description); w > max(72, lipgloss.Width(e.Description)) {
			t.Errorf("%s: %q is %d columns wide", e.Name, g.Description, w)
		}
		for _, alias := range []string{"/cost", "/settings", "/reset", "/bg", "/bashes", "/peers", "/undo", "/continue", "/allowed-tools"} {
			if strings.Contains(e.Description, alias) != strings.Contains(g.Description, alias) {
				t.Errorf("%s: %s is not in both descriptions", e.Name, alias)
			}
		}
	}
	if mine := german[len(german)-1]; mine.Description != "Exit OnlyBash" {
		t.Errorf("a skill's own words became %q", mine.Description)
	}
	if c, ok := selectedSlash("/hel", 0); !ok || c.Name != "/help" {
		t.Errorf("/hel found %q", c.Name)
	}
}

func TestGermanHelp(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	for _, width := range []int{60, 100} {
		m.width, m.height = width, 40
		for i, row := range strings.Split(m.shortcutGuide(width), "\n") {
			if lipgloss.Width(row) > width {
				t.Errorf("%d columns: row %d is wider: %q", width, i, row)
			}
		}
		fitsAsEnglish(t, "?", width, func() string { return m.shortcutGuide(width) })
		m.openHelpForTest()
		for tab := range 3 {
			m.info.tab = tab
			if v := stripANSI(m.renderHelpSheet(width)); !strings.Contains(v, "Hilfe") || !strings.Contains(v, "Eigene Befehle") {
				t.Errorf("%d columns, tab %d:\n%s", width, tab, v)
			}
		}
	}
}

func (m *model) openHelpForTest() { m.execCommandArgs("/help", "") }
