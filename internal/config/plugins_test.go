package config

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/plugins"
)

type pluginEnv struct {
	home, project, src string
}

func newPluginEnv(t *testing.T) pluginEnv {
	t.Helper()
	e := pluginEnv{home: t.TempDir(), project: t.TempDir(), src: t.TempDir()}
	t.Setenv("ONLYBASH_HOME", e.home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(e.home, "managed.json"))
	put(t, filepath.Join(e.src, "skills", "hi", "SKILL.md"), "---\ndescription: Hi\n---\nHi")
	put(t, filepath.Join(e.src, "agents", "a.md"), "---\nname: a\n---\nA")
	put(t, filepath.Join(e.src, "hooks", "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"x"}]}]}}`)
	put(t, filepath.Join(e.src, ".mcp.json"), `{"mcpServers":{"srv":{"command":"run-me"}}}`)
	put(t, filepath.Join(e.src, ".claude-plugin", "plugin.json"), `{"name":"demo"}`)
	return e
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e pluginEnv) install(t *testing.T, scope string) {
	t.Helper()
	g, err := PluginStore().Prepare(context.Background(), e.src, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := InstallPlugin(context.Background(), g, scope, e.project); err != nil {
		t.Fatal(err)
	}
}

// on reports whether the plugin's parts reach a run in dir.
func on(t *testing.T, dir string) bool {
	t.Helper()
	list, _ := Plugins(dir)
	entries, err := MCPEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	served := false
	for _, x := range entries {
		served = served || x.Name == "plugin:demo:srv" && x.Scope == mcp.ScopePlugin && !x.NeedsApproval
	}
	hooked, err := PluginHookSources(dir, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if served != (len(list) == 1) || served != (len(hooked) == 1) || served && len(list[0].Agents) != 1 {
		t.Fatalf("the parts disagree: servers %v, plugins %d", served, len(list))
	}
	return served
}

func TestRepositorySettingsNeverSwitchPluginsOn(t *testing.T) {
	e := newPluginEnv(t)
	ask := `{"enabledPlugins":{"demo@local":true},"extraKnownMarketplaces":{"team":{"source":{"source":"github","repo":"a/b"}}}}`
	for _, f := range []string{"settings.json", "settings.local.json"} {
		put(t, filepath.Join(e.project, ".onlybash", f), ask)
	}
	if on(t, e.project) {
		t.Fatal("not installed, yet on")
	}
	list, markets, err := PluginList(e.project)
	if err != nil || len(list) != 1 || list[0].Installed || list[0].Enabled || markets["team"] != "a/b" {
		t.Fatalf("%+v %v %v", list, markets, err)
	}
	if entries, _ := os.ReadDir(e.home); len(entries) != 0 {
		t.Fatalf("reading suggestions wrote %v", entries)
	}
	// Installed for another project only: still off here.
	other := pluginEnv{home: e.home, project: t.TempDir(), src: e.src}
	other.install(t, PluginScopeProject)
	if !on(t, other.project) || on(t, e.project) {
		t.Fatal("a repository switched on a plugin allowed elsewhere")
	}
	list, _, _ = PluginList(e.project)
	if len(list) != 1 || list[0].Enabled || !strings.Contains(list[0].Reason, "this project asks for it") {
		t.Fatalf("%+v", list)
	}
	// The person allows it here.
	if err := SetPluginEnabled(context.Background(), e.project, PluginScopeProject, "demo@local", true); err != nil {
		t.Fatal(err)
	}
	if !on(t, e.project) {
		t.Fatal("allowed, yet off")
	}
	// Settings alone, even the user's own, are no approval for everywhere.
	put(t, filepath.Join(e.home, "settings.json"), `{"enabledPlugins":{"demo@local":true}}`)
	if on(t, t.TempDir()) {
		t.Fatal("the user's settings alone approved a plugin")
	}
}

func TestPluginScopes(t *testing.T) {
	e := newPluginEnv(t)
	ctx := context.Background()
	if on(t, e.project) || on(t, "") {
		t.Fatal("on before install")
	}
	e.install(t, PluginScopeUser)
	if !on(t, e.project) || !on(t, "") {
		t.Fatal("user scope is off")
	}
	local := filepath.Join(e.project, ".onlybash", "settings.local.json")
	if err := SetPluginEnabled(ctx, e.project, PluginScopeLocal, "demo@local", false); err != nil {
		t.Fatal(err)
	}
	if on(t, e.project) || !on(t, "") {
		t.Fatal("local false does not switch it off here only")
	}
	if s := PluginScope(e.project, "demo@local"); s != PluginScopeLocal {
		t.Fatalf("scope %q", s)
	}
	_ = os.Remove(local)
	put(t, filepath.Join(e.home, "managed.json"), `{"enabledPlugins":{"demo@local":false}}`)
	if on(t, "") {
		t.Fatal("managed false ignored")
	}
	_ = os.Remove(filepath.Join(e.home, "managed.json"))
	if err := SetPluginEnabled(ctx, "", PluginScopeUser, "demo@local", false); err != nil {
		t.Fatal(err)
	}
	if on(t, "") {
		t.Fatal("disabled, yet on")
	}
	if gone, err := UninstallPlugin(ctx, "", PluginScopeUser, "demo@local", false); err != nil || !gone {
		t.Fatal(gone, err)
	}
	if data, _ := os.ReadFile(SettingsPath()); strings.Contains(string(data), "demo") {
		t.Fatalf("settings keep it: %s", data)
	}
}

// A subagent works in a linked worktree of the project: same plugins. A
// folder that only claims to be one gets nothing.
func TestPluginsInWorktrees(t *testing.T) {
	e := newPluginEnv(t)
	e.install(t, PluginScopeLocal)
	wt := t.TempDir()
	admin := filepath.Join(e.project, ".git", "worktrees", "w")
	put(t, filepath.Join(admin, "gitdir"), filepath.Join(wt, ".git")+"\n")
	put(t, filepath.Join(wt, ".git"), "gitdir: "+admin+"\n")
	if !on(t, wt) {
		t.Fatal("off in the project's worktree")
	}
	fake := t.TempDir()
	put(t, filepath.Join(fake, ".git"), "gitdir: "+admin+"\n")
	put(t, filepath.Join(fake, ".onlybash", "settings.json"), `{"enabledPlugins":{"demo@local":true}}`)
	if on(t, fake) {
		t.Fatal("a folder passed itself off as an approved project")
	}
}

func TestOddPluginSettingsStillLoad(t *testing.T) {
	var s Settings
	body := `{"enabledPlugins":{"a@b":true,"c@d":["1.x"],"e@f":false},"extraKnownMarketplaces":{"x":{"source":{"source":"github","repo":"o/r","ref":"v1"}},"y":3}}`
	if err := decodeSettings([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.EnabledPlugins, PluginStates{"a@b": true, "e@f": false}) {
		t.Fatalf("%v", s.EnabledPlugins)
	}
	for _, b := range []string{`{"enabledPlugins":[1]}`, `{"extraKnownMarketplaces":"x"}`} {
		if err := decodeSettings([]byte(b), &s); err != nil {
			t.Errorf("%s: %v", b, err)
		}
	}
}

func TestDirPluginIsNotRecorded(t *testing.T) {
	e := newPluginEnv(t)
	list, problems := DirPlugins(context.Background(), []string{e.src, filepath.Join(e.src, "absent")}, "")
	if len(list) != 1 || list[0].ID != "demo@inline" || len(problems) != 1 {
		t.Fatalf("%v %v", list, problems)
	}
	if st, _ := (plugins.Store{Root: PluginStore().Root}).State(); len(st.Plugins) != 0 {
		t.Fatal("recorded")
	}
}
