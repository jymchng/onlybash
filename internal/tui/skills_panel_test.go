package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestSkillsPanel(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir := t.TempDir()
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 100, 40
	list := &client.SkillList{Skills: []skills.Skill{
		{Name: "hello", Description: "Greet the user in French.", Scope: skills.ScopeProject, ModelInvocable: true, UserInvocable: true},
		{Name: "release-notes", Description: strings.Repeat("Write release notes from the git log. ", 4), Scope: skills.ScopeUser, ModelInvocable: true, UserInvocable: true},
	}}
	m.execCommand("/skills")
	m.applySkills(skillsLoadedMsg{list: list, show: true})
	if m.skillsPanel == nil {
		t.Fatal("panel did not open")
	}
	v := m.View()
	for _, w := range []string{"Skills", "2 skills", "⌕ Search skills…", "❯ ✔ hello           project · < 20 tokens", "✔ release-notes   user · ~40 tokens", "space to change · / to search · t to sort · esc to close"} {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kSpace)
	if v := m.View(); !strings.Contains(v, "hello           name-only · project") {
		t.Fatalf("space:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("t"))
	if v := m.View(); !strings.Contains(v, "2 skills · sorted by tokens") || strings.Index(v, "release-notes") > strings.Index(v, "hello ") {
		t.Fatalf("sort:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("/"), keyRunes("fren"))
	if v := m.View(); !strings.Contains(v, "1 of 2 skills") || strings.Contains(v, "release-notes ") || !strings.Contains(v, "esc to clear") {
		t.Fatalf("search:\n%s", v)
	}
	m = pressKeys(t, m, kEsc, kEsc)
	if m.skillsPanel != nil {
		t.Fatal("still open")
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "⎿  Updated 1 skill in this project") {
		t.Fatalf("history:\n%s", h)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".onlybash", "settings.local.json"))
	if !strings.Contains(string(data), `"hello": "name-only"`) && !strings.Contains(string(data), `"hello":"name-only"`) {
		t.Fatalf("settings: %s", data)
	}
	m.execCommand("/skills")
	m.applySkills(skillsLoadedMsg{list: list, show: true})
	m = pressKeys(t, m, kEsc)
	if h := strings.Join(m.history, ""); !strings.Contains(h, "⎿  No changes") {
		t.Fatalf("history:\n%s", h)
	}
}
