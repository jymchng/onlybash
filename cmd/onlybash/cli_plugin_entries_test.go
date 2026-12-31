package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file that a plugin names as a command or an agent and that would never
// load is a finding for its author, not a command with an odd name.
func TestPluginEntriesThatDoNotLoad(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	wd := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(filepath.Join(wd, name)), 0o755)
		if err := os.WriteFile(filepath.Join(wd, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	do := func(args ...string) (int, string) {
		var out bytes.Buffer
		c := pluginCLI{wd: wd, in: strings.NewReader(""), out: &out, err: &out}
		code := c.run(context.Background(), args)
		return code, out.String()
	}
	for _, f := range []string{"go.md", "x.txt", "y.MD", "a.md", "b.txt"} {
		put(f, "Go")
	}
	put(".claude-plugin/plugin.json", `{"name":"pl","commands":["./go.md","./x.txt","./y.MD"],"agents":["./a.md","./b.txt"]}`)
	for _, args := range [][]string{{"validate"}, {"validate", "--strict", "."}, {"validate", ".", "--strict"}} {
		code, out := do(args...)
		if code != exitError || !strings.Contains(out, "Validation failed") {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
		for _, f := range []string{"commands: x.txt", "commands: y.MD", "agents: b.txt"} {
			if !strings.Contains(out, "problem: "+f+" is not loaded") {
				t.Errorf("%v: nothing about %s\n%s", args, f, out)
			}
		}
		if !strings.Contains(out, "pl:go") || strings.Contains(out, "pl:x") || strings.Contains(out, "pl:y") {
			t.Errorf("%v: %s", args, out)
		}
	}
	put(".claude-plugin/plugin.json", `{"name":"pl","commands":["./go.md"],"agents":"./a.md"}`)
	if code, out := do("validate", "--strict", "."); code != exitOK {
		t.Errorf("exit %d\n%s", code, out)
	}
	if code, out := do("list", "--strict"); code != exitUsage {
		t.Errorf("exit %d\n%s", code, out)
	}
}
