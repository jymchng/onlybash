package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestPluginOnly(t *testing.T) {
	for value, want := range map[string]string{
		`false`: "", `null`: "", `[]`: "", `true`: "skills agents hooks mcp", `"yes"`: "skills agents hooks mcp", `{}`: "skills agents hooks mcp",
		`["hooks","mcp","themes",3]`: "hooks mcp",
	} {
		limitsHome(t, `{"strictPluginOnlyCustomization":true}`, "", `{"strictPluginOnlyCustomization":`+value+`}`)
		var got []string
		for _, w := range locks {
			if PluginOnly(w) {
				got = append(got, w)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s locks %v", value, got)
		}
		said := strings.Join(Limits(true, nil), "\n")
		if !strings.Contains(said, "strictPluginOnlyCustomization in "+SettingsPath()) || strings.Contains(said, `"themes"`) != strings.Contains(value, "themes") {
			t.Errorf("%s: the start says\n%s", value, said)
		}
	}
	limitsHome(t, "", "", `{broken`)
	if !PluginOnly(LockHooks) {
		t.Error("a managed file that cannot be read locks nothing")
	}
}

func TestPluginOnlyFiles(t *testing.T) {
	dir := limitsHome(t, `{"mcpServers":{"mine":{"command":"no-such-program"}}}`, "", "")
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, top := range []string{user, dir} {
		name := "n" + filepath.Base(filepath.Dir(top)) + filepath.Base(top)
		put(filepath.Join(top, ".claude", "skills", name, "SKILL.md"), "---\ndescription: d\n---\nx")
		put(filepath.Join(top, ".claude", "commands", name+"c.md"), "x")
		put(filepath.Join(top, ".claude", "agents", name+".md"), "---\nname: "+strings.ToLower(name)+"\ndescription: d\n---\nx")
	}
	put(filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"shared":{"command":"no-such-program"}}}`)
	for managed, want := range map[string][3]int{ // skills and commands, agents, servers that may start
		`{}`: {4, 2, 3},
		`{"strictPluginOnlyCustomization":["skills"]}`: {0, 2, 3},
		`{"strictPluginOnlyCustomization":["agents"]}`: {4, 0, 3},
		`{"strictPluginOnlyCustomization":["mcp"]}`:    {4, 2, 1},
		`{"strictPluginOnlyCustomization":true}`:       {0, 0, 1},
	} {
		put(ManagedSettingsPath(), strings.Replace(managed, "{", `{"mcpServers":{"theirs":{"command":"no-such-program"}},`, 1))
		if managed == "{}" {
			put(ManagedSettingsPath(), `{"mcpServers":{"theirs":{"command":"no-such-program"}}}`)
		}
		found, _ := skills.Discover(SkillRoots(dir))
		set := agentdefs.Discover(AgentRoots(dir))
		entries, err := MCPEntries(dir)
		if err != nil {
			t.Fatal(err)
		}
		free := 0
		for _, e := range entries {
			if e.Blocked == "" {
				free++
			} else if e.Name == "theirs" || !strings.Contains(e.Blocked, "strictPluginOnlyCustomization") {
				t.Errorf("%s: %s is %s", managed, e.Name, e.Blocked)
			}
		}
		if got := [3]int{len(found), len(set.Definitions), free}; got != want {
			t.Errorf("%s: %v, not %v", managed, got, want)
		}
	}
	// --mcp-config and plugins stay, a server written out in an agent file not.
	list := []mcp.Entry{{Name: "a", Scope: mcp.ScopeDynamic}, {Name: "b", Scope: mcp.ScopePlugin}, {Name: "c", Scope: mcp.ScopeProject}}
	put(ManagedSettingsPath(), `{"strictPluginOnlyCustomization":true}`)
	if BlockMCP(dir, list); list[0].Blocked+list[1].Blocked != "" || list[2].Blocked == "" {
		t.Errorf("%+v", list)
	}
}
