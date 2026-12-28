package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
)

func pluginFixture(t *testing.T) (project, src string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	src = t.TempDir()
	for p, b := range map[string]string{
		".claude-plugin/plugin.json": `{"name":"demo"}`,
		"commands/go.md":             "Go ${CLAUDE_PLUGIN_ROOT}",
		".mcp.json":                  `{"mcpServers":{"srv":{"command":"definitely-not-a-binary"}}}`,
	} {
		full := filepath.Join(src, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return t.TempDir(), src
}

func TestRunGetsOnlyApprovedPlugins(t *testing.T) {
	project, src := pluginFixture(t)
	x := newExtensions("t", true)
	defer x.close()
	ctx := context.Background()
	// The repository asks for it, as a clone would.
	_ = os.MkdirAll(filepath.Join(project, ".onlybash"), 0o755)
	_ = os.WriteFile(filepath.Join(project, ".onlybash", "settings.json"), []byte(`{"enabledPlugins":{"demo@local":true}}`), 0o644)
	notBundled := func(s skills.Skill) bool { return s.Scope != skills.ScopeBundled }
	if sk, tools, _, _ := x.forRun(ctx, project, nil); slices.ContainsFunc(sk, notBundled) || len(tools) != 0 || len(x.MCP(ctx, project, "", nil).Servers) != 0 {
		t.Fatalf("a repository's settings gave the run %v", sk)
	}
	if _, err := os.Stat(filepath.Join(config.Home(), "plugins")); err == nil {
		t.Fatal("a run created the plugin store")
	}
	g, err := config.PluginStore().Prepare(ctx, src, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.InstallPlugin(ctx, g, config.PluginScopeUser, ""); err != nil {
		t.Fatal(err)
	}
	sk, _, _, _ := x.forRun(ctx, project, nil)
	c, ok := skills.Find(sk, "demo:go")
	if !ok {
		t.Fatalf("skills %v", sk)
	}
	if body, _ := c.Body(); body != "Go "+c.Dir[:len(c.Dir)-len("/commands")] {
		t.Fatalf("body %q", body)
	}
	if st := x.MCP(ctx, project, "", nil).Servers; len(st) != 1 || st[0].Name != "plugin:demo:srv" {
		t.Fatalf("servers %+v", st)
	}
	if e := runEntries(project, map[string]string{"strict_mcp_config": "true"}); len(e) != 0 {
		t.Fatalf("--strict-mcp-config kept %v", e)
	}
}

func TestPluginDirIsForTheLocalPersonOnly(t *testing.T) {
	project, src := pluginFixture(t)
	md := map[string]string{"plugin_dirs": src}
	for _, local := range []bool{true, false} {
		x := newExtensions("t", local)
		sk, _, _, _ := x.forRun(context.Background(), project, md)
		if _, ok := skills.Find(sk, "demo:go"); ok != local {
			t.Errorf("local=%v: skills %v", local, sk)
		}
		_ = x.close()
	}
}

// A run has the language servers of the plugins it has, and a turn that asks
// for less has none.
func TestRunGetsLanguageServers(t *testing.T) {
	project, src := pluginFixture(t)
	if err := os.WriteFile(filepath.Join(src, ".lsp.json"), []byte(`{"go":{"command":"gopls","extensionToLanguage":{".go":"go"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	x := newExtensions("t", true)
	defer x.close()
	ctx := context.Background()
	if l, _ := x.pluginParts(ctx, project, map[string]string{"plugin_dirs": src}); len(l.Servers) != 1 || l.Servers[0].Command != "gopls" {
		t.Errorf("%+v", l)
	}
	if l, _ := x.pluginParts(ctx, project, nil); len(l.Servers) != 0 {
		t.Errorf("without the plugin: %+v", l.Servers)
	}
	if l, _ := x.pluginParts(ctx, project, map[string]string{"plugin_dirs": src, "bare": "true"}); l != nil {
		t.Errorf("--bare: %+v", l.Servers)
	}
}
