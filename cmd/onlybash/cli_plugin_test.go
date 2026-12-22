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
