package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// onlybash import lists, asks and copies. The home is made up.
func TestImport(t *testing.T) {
	saved := purgeTerminal
	t.Cleanup(func() { purgeTerminal = saved })
	for _, c := range []struct {
		name     string
		terminal bool
		agent    bool
		answer   string
		args     string
		code     int
		written  string // of a, b, and c, which replaces another
		says     string
	}{
		{"all is not what is there", true, false, "all\n", "", exitOK, "a b", "c is there already"},
		{"one", true, false, "2\n", "codex", exitOK, "b", "command b"},
		{"replaced", true, false, "1,3\ny\n", "codex", exitOK, "a c", "Replace command c (another one is there)?"},
		{"kept", true, false, "1 3\n\n", "codex", exitOK, "a", "Replace command c (another one is there)?"},
		{"none", true, false, "\n", "", exitOK, "", "Nothing was imported"},
		{"the end of the input", true, false, "", "", exitOK, "", "Nothing was imported"},
		{"a wrong number", true, false, "4\n", "", exitError, "", "none of the numbers"},
		{"a script", false, false, "", "--yes codex", exitOK, "a b", "c is there already"},
		{"nobody answers", false, false, "all\n", "", exitError, "", "--yes"},
		{"a dry run", true, false, "all\n", "codex --dry-run", exitOK, "", "Dry run"},
		{"a dry run wins", false, false, "", "--yes --dry-run", exitOK, "", "Dry run"},
		{"another agent", true, false, "", "gemini", exitOK, "", "Nothing to import"},
		{"an unknown one", true, false, "", "copilot", exitUsage, "", "copilot"},
		{"in the agent's command", true, true, "all\n", "--yes", exitError, "", "only you can do this"},
		{"looking there", true, true, "", "--dry-run", exitOK, "", "Dry run"},
	} {
		t.Run(c.name, func(t *testing.T) {
			own, _ := configHome(t)
			home := t.TempDir()
			for _, k := range []string{"HOME", "USERPROFILE"} {
				t.Setenv(k, home)
			}
			t.Setenv("CODEX_HOME", "")
			t.Setenv("GEMINI_CLI_HOME", "")
			if c.agent {
				t.Setenv(sandbox.InCommand, "1")
			} else {
				t.Setenv(sandbox.InCommand, "")
			}
			for path, text := range map[string]string{
				filepath.Join(home, ".codex/prompts/a.md"): "new a", filepath.Join(home, ".codex/prompts/b.md"): "new b",
				filepath.Join(home, ".codex/prompts/c.md"): "new c", filepath.Join(own, "commands/c.md"): "old c",
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			purgeTerminal = func() bool { return c.terminal }
			var out, errb bytes.Buffer
			code := runImportFrom(strings.Fields(c.args), strings.NewReader(c.answer), &out, &errb)
			var written []string
			for _, n := range []string{"a", "b", "c"} {
				if b, _ := os.ReadFile(filepath.Join(own, "commands", n+".md")); strings.HasPrefix(string(b), "new") {
					written = append(written, n)
				}
			}
			if text := out.String() + errb.String(); code != c.code || strings.Join(written, " ") != c.written || !strings.Contains(text, c.says) {
				t.Errorf("code %d, written %v\n%s", code, written, text)
			}
		})
	}
	if code, out, _ := run("import", "--help"); code != exitOK || !strings.Contains(out, "codex|gemini|cursor") {
		t.Errorf("%d %s", code, out)
	}
}
