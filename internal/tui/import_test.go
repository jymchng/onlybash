package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /import shows what other agents have and brings over what is marked. What
// is there is asked about. The home is made up.
func TestImportCommand(t *testing.T) {
	home, own := t.TempDir(), t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("ONLYBASH_HOME", own)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reset := func() {
		_ = os.RemoveAll(filepath.Join(own, "commands"))
		put(filepath.Join(own, "commands", "c.md"), "old c")
	}
	for _, n := range []string{"a", "b", "c"} {
		put(filepath.Join(home, ".codex", "prompts", n+".md"), "new "+n)
	}
	written := func() string {
		s := ""
		for _, n := range []string{"a", "b", "c"} {
			if b, _ := os.ReadFile(filepath.Join(own, "commands", n+".md")); strings.HasPrefix(string(b), "new") {
				s += n
			}
		}
		return s
	}
	o := plainOpts()
	o.Workspace = t.TempDir()
	start := func(args string) model {
		reset()
		m := newModel(o)
		m.width, m.height = 100, 40
		return settleModel(t, m, m.execCommandArgs("/import", args))
	}
	all := func(m model) string { return strings.Join(m.history, "\n") + m.View() }

	m := start("codex")
	for _, w := range []string{"[✔] command a", "[✔] command b", "[ ] command c", "another one is there", "~/.codex/prompts/a.md", "space"} {
		if v := m.View(); !strings.Contains(v, w) {
			t.Errorf("no %q in\n%s", w, v)
		}
	}
	m.width = 60
	for _, l := range strings.Split(m.View(), "\n") {
		if n := len([]rune(l)); n > 60 {
			t.Errorf("%d columns: %s", n, l)
		}
	}
	m = pressKeys(t, m, kDown, kSpace, kEnter)
	if m.info != nil || written() != "a" || !strings.Contains(all(m), "command a") {
		t.Errorf("%q\n%s", written(), all(m))
	}

	m = pressKeys(t, start(""), kDown, kDown, kSpace, kEnter)
	if v := m.View(); written() != "" || !strings.Contains(v, "Replace") || !strings.Contains(v, "command c") {
		t.Errorf("no question before %q\n%s", written(), v)
	}
	if m = pressKeys(t, m, keyRunes("n")); written() != "" || m.info == nil {
		t.Errorf("%q after no", written())
	}
	if m = pressKeys(t, m, kEnter, keyRunes("y")); written() != "abc" || m.info != nil {
		t.Errorf("%q after yes", written())
	}

	if m = pressKeys(t, start(""), kEsc); written() != "" || m.info != nil {
		t.Errorf("%q after esc", written())
	}
	if m = start("codex --dry-run"); written() != "" || m.info != nil || !strings.Contains(all(m), "command b") {
		t.Errorf("a dry run: %q\n%s", written(), all(m))
	}
	if m = start("codex --yes"); written() != "ab" || m.info != nil || !strings.Contains(all(m), "c is there already") {
		t.Errorf("--yes: %q\n%s", written(), all(m))
	}
	if m = start("gemini"); m.info != nil || !strings.Contains(all(m), "Nothing to import") {
		t.Errorf("gemini:\n%s", all(m))
	}
	if m = start("copilot"); m.info != nil || !strings.Contains(all(m), "copilot") {
		t.Errorf("copilot:\n%s", all(m))
	}
	// Card #504: settings of three files, and what was left out is read after
	// the list is closed, too.
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	put(filepath.Join(home, ".claude", "settings.json"), `{"theme": "light", "voiceEnabled": true, "permissions": {"allow": ["Bash(ls)"]}}`)
	put(filepath.Join(o.Workspace, ".claude", "settings.json"), `{"permissions": {"allow": ["Bash(make)"], "deny": ["Bash(rm *)"]}}`)
	m = start("claude")
	for _, w := range []string{"permissions.allow\n", "permissions.deny (this project)", "[ ] setting permissions.allow of the repository (this project, only you)"} {
		if v := m.View(); !strings.Contains(strings.ReplaceAll(v, " \n", "\n"), w) {
			t.Errorf("no %q in\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kEnter)
	if v := all(m); m.info != nil || !strings.Contains(v, "Left out: ") || !strings.Contains(v, "voiceEnabled") || !strings.Contains(v, "next start of") {
		t.Errorf("claude:\n%s", v)
	}
	o.RemoteServer = true
	if m = start("--yes"); written() != "" || !strings.Contains(all(m), "another computer") {
		t.Errorf("remote: %q\n%s", written(), all(m))
	}
}
