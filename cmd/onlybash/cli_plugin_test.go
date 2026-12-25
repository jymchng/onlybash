package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestPluginCLI(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	wd := t.TempDir()
	for p, b := range map[string]string{
		"src/.claude-plugin/plugin.json":  `{"name":"demo","version":"1.0"}`,
		"src/commands/go.md":              "Go",
		"src/.mcp.json":                   `{"mcpServers":{"srv":{"command":"run-me","args":["--now"]}}}`,
		".claude-plugin/marketplace.json": `{"name":"team","owner":{"name":"x"},"plugins":[{"name":"demo","source":"./src","description":"A demo"}]}`,
	} {
		full := filepath.Join(wd, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	do := func(answer string, args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		c := pluginCLI{wd: wd, in: strings.NewReader(answer), interactive: answer != "", out: &out, err: &errb}
		return c.run(context.Background(), args), out.String(), errb.String()
	}
	installed := func() int {
		st, err := config.PluginStore().State()
		if err != nil {
			t.Fatal(err)
		}
		return len(st.Plugins)
	}
	// Nobody to ask, or a person who says no: shown, not installed.
	for _, answer := range []string{"", "n\n", "\n"} {
		code, out, _ := do(answer, "install", "./src")
		if code != exitError || !strings.Contains(out, "MCP server srv: runs run-me --now") || installed() != 0 {
			t.Fatalf("answer %q: exit %d, installed %d\n%s", answer, code, installed(), out)
		}
	}
	if code, out, errs := do("", "marketplace", "add", "./"); code != exitOK || !strings.Contains(out, "demo@team") {
		t.Fatalf("exit %d %s %s", code, out, errs)
	}
	if code, out, errs := do("y\n", "install", "demo@team", "--scope", "project"); code != exitOK || !strings.Contains(out, "Installed demo@team (scope: project)") {
		t.Fatalf("exit %d %s %s", code, out, errs)
	}
	if code, out, _ := do("", "list"); code != exitOK || !strings.Contains(out, "demo@team 1.0  enabled (this project)") || !strings.Contains(out, "plugin:demo:srv") {
		t.Fatalf("%s", out)
	}
	if code, out, _ := do("", "disable", "demo"); code != exitOK || !strings.Contains(out, "scope: project") {
		t.Fatalf("%s", out)
	}
	if code, out, _ := do("", "list", "--json"); code != exitOK || !strings.Contains(out, `"enabled": false`) {
		t.Fatalf("%s", out)
	}
	if code, out, _ := do("", "update"); code != exitOK || !strings.Contains(out, "up to date") {
		t.Fatalf("%s", out)
	}
	if err := os.WriteFile(filepath.Join(wd, "src/.mcp.json"), []byte(`{"mcpServers":{"srv":{"command":"other"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := do("", "update", "demo"); code != exitError || !strings.Contains(out, "+ MCP server srv: runs other") || !strings.Contains(errs, "a person has to") {
		t.Fatalf("exit %d %s %s", code, out, errs)
	}
	if code, _, _ := do("", "marketplace", "remove", "team"); code != exitError {
		t.Fatal("removed a marketplace in use")
	}
	if code, _, errs := do("", "uninstall", "demo"); code != exitOK || installed() != 0 {
		t.Fatal(errs)
	}
	if code, out, _ := do("", "validate", "src"); code != exitOK || !strings.Contains(out, "Validation passed") {
		t.Fatal(out)
	}
	for _, bad := range [][]string{{"nope"}, {"install"}, {"install", "a", "b"}, {"enable", "x", "--scope", "world"}, {"marketplace", "nope"}} {
		if code, _, _ := do("y\n", bad...); code != exitUsage {
			t.Errorf("%v: exit %d", bad, code)
		}
	}
}

// A person who disables a plugin only in the shared file is told its hooks
// go on, and how to stop them; `hooks list` names the plugin.
func TestDisableSaysHooksGoOn(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	wd := t.TempDir()
	t.Chdir(wd)
	for p, b := range map[string]string{
		"src/.claude-plugin/plugin.json": `{"name":"demo"}`,
		"src/hooks/hooks.json":           `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"check-me"}]}]}}`,
	} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	do := func(args ...string) string {
		var out bytes.Buffer
		c := pluginCLI{wd: wd, in: strings.NewReader("y\n"), interactive: true, out: &out, err: &out}
		if code := c.run(context.Background(), args); code != exitOK {
			t.Fatalf("%v: %s", args, out.String())
		}
		return out.String()
	}
	hooked := func() string {
		var out bytes.Buffer
		hooksCommand([]string{"list"}, nil, &out, &out)
		return out.String()
	}
	do("install", "./src")
	if s := hooked(); !strings.Contains(s, "runs: check-me") || !strings.Contains(s, "Part of the plugin demo@local") || strings.Contains(s, "Decide:") {
		t.Fatal(s)
	}
	if s := do("disable", "demo", "-s", "project"); !strings.Contains(s, "Its hooks still run here") || !strings.Contains(s, "--scope local") {
		t.Fatal(s)
	}
	if s := do("disable", "demo", "-s", "local"); strings.Contains(s, "still run") || strings.Contains(hooked(), "check-me") {
		t.Fatal(s, hooked())
	}
}

func TestPluginConfigureCLI(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	wd := t.TempDir()
	for p, b := range map[string]string{
		"app/.claude-plugin/plugin.json": `{"name":"app","dependencies":["lib"],"userConfig":{
			"port":{"type":"number","title":"Port","description":"Where it listens","required":true},
			"token":{"type":"string","title":"Token","description":"d","sensitive":true}}}`,
		"app/.mcp.json":                   `{"mcpServers":{"srv":{"command":"run-me","args":["${user_config.port}"],"env":{"T":"${user_config.token}"}}}}`,
		"lib/commands/go.md":              "Go",
		".claude-plugin/marketplace.json": `{"name":"team","owner":{"name":"x"},"plugins":[{"name":"app","source":"./app"},{"name":"lib","source":"./lib"}]}`,
	} {
		full := filepath.Join(wd, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := ""
	do := func(person bool, in string, args ...string) (int, string) {
		var out bytes.Buffer
		c := pluginCLI{wd: wd, in: strings.NewReader(in), interactive: person, out: &out, err: &out}
		code := c.run(context.Background(), args)
		all += out.String()
		return code, out.String()
	}
	_, _ = do(false, "", "marketplace", "add", "./")
	code, out := do(true, "y\nmany\n8080\ns3cret\n", "install", "app@team")
	if code != exitOK || strings.Count(out, "[y/N]") != 1 || !strings.Contains(out, "want a number") || !strings.Contains(out, "Installed app@team, lib@team") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if _, out = do(false, "", "configure", "app"); !strings.Contains(out, "8080") || !strings.Contains(out, "set, not shown") {
		t.Fatal(out)
	}
	if code, out = do(false, `{"port":9090,"token":null}`, "configure", "app", "--values-stdin"); code != exitOK {
		t.Fatal(out)
	}
	if _, out = do(false, "", "list"); !strings.Contains(out, "option port: 9090") || !strings.Contains(out, "option token: not set") {
		t.Fatal(out)
	}
	if code, out = do(false, `{"port":"s3cret"}`, "configure", "app", "--values-stdin"); code != exitError || !strings.Contains(out, "want a number") {
		t.Fatal(code, out)
	}
	_, _ = do(false, "", "disable", "lib")
	if _, out = do(false, "", "list"); !strings.Contains(out, "it needs lib@team, which is not on") {
		t.Fatal(out)
	}
	if strings.Contains(all, "s3cret") {
		t.Fatalf("a secret was printed:\n%s", all)
	}
}
