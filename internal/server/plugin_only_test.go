package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// What strictPluginOnlyCustomization locks is not in a run either by way of
// --add-dir, of a folder below, or of a server that the person added.
func TestPluginOnlyInRuns(t *testing.T) {
	home, project, added := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(added, ".claude", "skills", "more", "SKILL.md"), "---\ndescription: d\n---\nx")
	put(filepath.Join(added, ".claude", "agents", "helper.md"), "---\nname: helper\ndescription: d\n---\nx")
	put(filepath.Join(project, "web", ".claude", "skills", "below", "SKILL.md"), "---\ndescription: d\n---\nx")
	trustRepository(t, project)
	x := newExtensions("test", true)
	defer func() { _ = x.close() }()
	md := map[string]string{addDirsKey: added}
	for _, locked := range []bool{false, true} {
		if locked {
			put(config.ManagedSettingsPath(), `{"strictPluginOnlyCustomization":["skills","agents"]}`)
		}
		found, _ := x.skills(project, nil, md)
		if _, ok := skills.Find(found, "more"); ok == locked {
			t.Errorf("locked %v: the skill of --add-dir is there: %v", locked, ok)
		}
		if _, ok := skills.Find(found, "code-review"); !ok {
			t.Errorf("locked %v: no skills of OnlyBash", locked)
		}
		if b := x.skillsBelow(project, "", nil, nil, []string{filepath.Join(project, "web")}); (b == nil) != locked {
			t.Errorf("locked %v: folders below: %v", locked, b)
		}
		set := x.agentDefs(project, "", nil, agentdefs.AddedRoots([]string{added})...)
		if (len(set.Definitions) == 0) != locked {
			t.Errorf("locked %v: agents %+v", locked, set.Definitions)
		}
		list := serverSkills(project, nil, []mcp.Status{
			{Name: "mine", Scope: mcp.ScopeUser, Skills: []skills.Skill{{Name: "mine:a"}}},
			{Name: "flag", Scope: mcp.ScopeDynamic, Skills: []skills.Skill{{Name: "flag:a"}}},
			{Name: "plugin", Scope: mcp.ScopePlugin, Skills: []skills.Skill{{Name: "plugin:a"}}},
			{Name: "admin", Scope: mcp.ScopeUser, Managed: true, Skills: []skills.Skill{{Name: "admin:a"}}},
		})
		for i, s := range list {
			if (len(s.Skills) == 0) != (locked && i < 2) {
				t.Errorf("locked %v: the skills of %s: %v", locked, s.Name, s.Skills)
			}
		}
	}
}
