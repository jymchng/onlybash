package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/skills"
)

// Card #487: /skills lists the bundled skills in a closed group at the end.
func TestSkillsPanelBundledGroup(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	right, left, down := tea.KeyMsg{Type: tea.KeyRight}, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyDown}
	open := func(own ...skills.Skill) model {
		o := plainOpts()
		o.Workspace = t.TempDir()
		m := newModel(o)
		m.width, m.height = 100, 50
		m.openSkillsSheet(skills.WithBundled(own, nil), nil)
		return m
	}
	view := func(m model) string { return stripANSI(m.renderSkillsSheet(100)) }

	m := open()
	if v := view(m); !strings.Contains(v, "No skills. Add") || !strings.Contains(v, "0 skills") || !strings.Contains(v, "bundled skills · → to open") || strings.Contains(v, "code-review") {
		t.Fatalf("none of one's own:\n%s", v)
	}

	m = open(skills.Skill{Name: "hello", Scope: skills.ScopeUser, UserInvocable: true, ModelInvocable: true})
	m = pressKeys(t, m, down, right)
	if v := view(m); !strings.Contains(v, "1 skill\n") || !strings.Contains(v, "· ← to close") || strings.Index(v, "code-review") < strings.Index(v, "hello") {
		t.Fatalf("open:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("t"))
	if v := view(m); strings.Index(v, "code-review") < strings.Index(v, "hello") {
		t.Fatalf("sorted by tokens:\n%s", v)
	}
	m = pressKeys(t, m, down, down, left)
	if v := view(m); strings.Contains(v, "code-review") || m.skillsPanel.cursor != 1 {
		t.Fatalf("closed again:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("/"), keyRunes("simplify"), tea.KeyMsg{Type: tea.KeyEnter}, kSpace, kSpace, kSpace)
	if v := view(m); !strings.Contains(v, "❯ ◯ simplify") {
		t.Fatalf("found and switched off:\n%s", v)
	}
	dir := projectDir(&m.opts)
	m = pressKeys(t, m, kEsc)
	data, _ := os.ReadFile(filepath.Join(dir, ".onlybash", "settings.local.json"))
	if !strings.Contains(string(data), "simplify") || strings.Contains(string(data), "code-review") {
		t.Fatalf("settings: %s", data)
	}

	m = newModel(plainOpts())
	m.width, m.height = 100, 50
	m.openSkillsSheet([]skills.Skill{{Name: "hello"}}, nil) // disableBundledSkills
	if v := view(m); strings.Contains(v, "bundled") {
		t.Errorf("a group of nothing:\n%s", v)
	}
	for mode, l := range map[string]string{skills.ModeUserOnly: "user-only", skills.ModeOff: "◯"} {
		m.openSkillsSheet(skills.WithBundled(nil, map[string]string{skills.Run: mode}), nil)
		m = pressKeys(t, m, right)
		if v := view(m); !strings.Contains(v, l) {
			t.Errorf("%s is not shown:\n%s", mode, v)
		}
	}
}
