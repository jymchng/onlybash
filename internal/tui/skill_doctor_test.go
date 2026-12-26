package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #426: /skill-doctor opens the Stats tab of /plugin, and enter leads to
// the place where the skill is turned off.
func TestSkillDoctor(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	o := plainOpts()
	o.Workspace = t.TempDir()
	m := newModel(o)
	m.width, m.height = 100, 40
	list := &client.SkillList{Uses: &skills.Uses{Since: time.Now(), Count: map[string]int{"alpha": 3}}, Skills: skills.WithBundled([]skills.Skill{
		{Name: "alpha", Description: strings.Repeat("much ", 60), Scope: skills.ScopeUser, Dir: "/x/alpha", UserInvocable: true, ModelInvocable: true},
		{Name: "beta", Description: strings.Repeat("words ", 40), Scope: skills.ScopeUser, Dir: "/x/beta", UserInvocable: true, ModelInvocable: true},
	}, nil)}
	see := func(wants ...string) {
		t.Helper()
		for _, w := range wants {
			if v := m.View(); !strings.Contains(v, w) {
				t.Fatalf("no %q in\n%s", w, v)
			}
		}
	}
	m = finish(t, m, m.execCommandArgs("/skill-doctor", ""))
	see("[Stats]", "Reading…")
	next, _ := m.Update(skillsLoadedMsg{list: list})
	m = next.(model)
	see("Skills: 2.", "Never used but listed: 1", "❯ beta · ~60 tokens · never used", "alpha · ~80 tokens · used 3 times", "Enter to turn it off")
	if v := m.View(); strings.Index(v, "beta") > strings.Index(v, "alpha") || strings.Contains(v, "code-review") {
		t.Errorf("order:\n%s", v)
	}
	m.width = 60
	for _, l := range strings.Split(m.renderPluginSheet(60), "\n") {
		if n := len([]rune(l)); n > 60 {
			t.Errorf("%d columns: %s", n, l)
		}
	}
	m = pressKeys(t, m, kEnter)
	if m.pluginPanel != nil || m.skillsPanel == nil {
		t.Fatal("enter does not open /skills")
	}
	next, _ = m.Update(skillsLoadedMsg{show: true, list: list})
	m = next.(model)
	see("❯ ✔ beta")

	m = finish(t, m, m.execCommandArgs("/skill-doctor", ""))
	next, _ = m.Update(skillsLoadedMsg{err: errClosed{}})
	m = next.(model)
	see("Could not read the skills.")
}

type errClosed struct{}

func (errClosed) Error() string { return "closed" }
