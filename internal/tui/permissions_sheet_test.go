package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// permEnv isolates the settings files: user settings in a temp home, the
// project in a temp working directory.
func permEnv(t *testing.T, user, local string) (home, proj string) {
	home, proj = t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	if user != "" {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(user), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(proj, ".onlybash"), 0o700); err != nil {
		t.Fatal(err)
	}
	if local != "" {
		if err := os.WriteFile(filepath.Join(proj, ".onlybash", "settings.local.json"), []byte(local), 0o600); err != nil {
			t.Fatal(err)
		}
		if q, err := config.AskAboutFolder(proj); err != nil || q != nil && q.Answer(true) != nil {
			t.Fatalf("trust: %+v %v", q, err)
		}
	}
	t.Chdir(proj)
	return home, proj
}

func typeText(t *testing.T, m model, s string) model {
	t.Helper()
	for _, r := range s {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func permModel(t *testing.T) model {
	t.Helper()
	m := newModel(plainOpts())
	m.width, m.height = 110, 40
	m = typeText(t, m, "/permissions")
	// Enter completes "/permissions ", a second enter runs it.
	return update(t, m, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEnter})
}

func readPerms(t *testing.T, path string) config.PermissionSettings {
	t.Helper()
	var doc struct {
		Permissions config.PermissionSettings `json:"permissions"`
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &doc)
	}
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return doc.Permissions
}

// The bug: /permissions printed a static summary instead of Claude Code's
// dialog, so rules could only be changed by typing subcommands.
func TestPermissionsOpensDialog(t *testing.T) {
	permEnv(t, `{"permissions":{"ask":["Bash(git push:*)"]}}`, `{"permissions":{"allow":["Bash(ls:*)"],"deny":["Bash(rm:*)"]}}`)
	m := permModel(t)
	if m.permPanel == nil {
		t.Fatal("/permissions did not open the dialog")
	}
	v := stripANSI(m.View())
	for _, want := range []string{"Permissions", "Recently blocked", "Allow", "Ask", "Deny", "Workspace",
		"OnlyBash won't ask for these.", "⌕ type to search", "❯ Add a new rule…", "Bash(ls:*)",
		"↓ to navigate · ←/→ to switch · / to search · esc to close"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Bash(rm:*)") {
		t.Fatal("the Allow tab lists a deny rule")
	}
	m = update(t, m, keyMsg("right"))
	if v := stripANSI(m.View()); !strings.Contains(v, "Bash(git push:*)") || !strings.Contains(v, "always ask") {
		t.Fatalf("Ask tab:\n%s", v)
	}
	m = update(t, m, keyMsg("right"))
	if v := stripANSI(m.View()); !strings.Contains(v, "Bash(rm:*)") {
		t.Fatalf("Deny tab:\n%s", v)
	}
	// Esc with nothing changed closes without a transcript entry.
	before := len(m.history)
	m = update(t, m, keyMsg("esc"))
	if m.permPanel != nil || len(m.history) != before {
		t.Fatal("esc should close silently")
	}
}

// Add a rule through the dialog, save it to the project's local settings,
// then delete it; the transcript says what changed.
func TestPermissionsAddAndDeleteRule(t *testing.T) {
	_, proj := permEnv(t, "", `{"permissions":{"deny":["Bash(npm test)"]}}`)
	local := filepath.Join(proj, ".onlybash", "settings.local.json")
	m := permModel(t)
	m = update(t, m, keyMsg("enter"))
	if m.permPanel.form != nil {
		t.Fatal("enter before ↓ should not act (the search box has focus)")
	}
	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	if v := stripANSI(m.View()); !strings.Contains(v, "Add allow permission rule") || !strings.Contains(v, "e.g., WebFetch or Bash(ls *)") {
		t.Fatalf("form:\n%s", v)
	}
	m = typeText(t, m, "Bash(npm test)")
	m = update(t, m, keyMsg("enter"))
	v := stripANSI(m.View())
	for _, want := range []string{"The Bash command npm test", "Where should this rule be saved?", "1. Project settings (local)", "Saved in " + filepath.FromSlash(".onlybash/settings.local.json"), "2. User settings"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Checked in at") {
		t.Fatal("allow rules in the committed project file do not apply, so it must not be offered")
	}
	m = update(t, m, keyMsg("enter"))
	if p := readPerms(t, local); len(p.Allow) != 1 || p.Allow[0] != "Bash(npm test)" || len(p.Deny) != 1 {
		t.Fatalf("saved = %+v", p)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "Bash(npm test)") {
		t.Fatalf("new rule not listed:\n%s", v)
	}

	// Delete it: enter on the rule, "No, cancel" is first.
	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	v = stripANSI(m.View())
	for _, want := range []string{"Delete allow rule?", "From project local settings", "Yes, delete", "❯ No, cancel"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	m = update(t, m, keyMsg("up"), keyMsg("enter"))
	if p := readPerms(t, local); len(p.Allow) != 0 || len(p.Deny) != 1 || p.Deny[0] != "Bash(npm test)" {
		t.Fatalf("delete removed the wrong rules: %+v", p)
	}
	m = update(t, m, keyMsg("esc"))
	out := stripANSI(strings.Join(m.history, ""))
	if !strings.Contains(out, "/permissions") || !strings.Contains(out, "Added allow rule Bash(npm test)") || !strings.Contains(out, "Deleted allow rule Bash(npm test)") {
		t.Fatalf("transcript:\n%s", out)
	}
}

func TestPermissionsSearchAndFlagRules(t *testing.T) {
	permEnv(t, `{"permissions":{"allow":["Bash(ls:*)","WebFetch"]}}`, "")
	o := plainOpts()
	o.AllowedTools = []string{"Bash(git status)"}
	m := newModel(o)
	m.width, m.height = 110, 40
	m.permissionsCommand("")
	m = typeText(t, m, "web")
	v := stripANSI(m.View())
	if !strings.Contains(v, "⌕ web") || !strings.Contains(v, "WebFetch") || strings.Contains(v, "Bash(ls:*)") || strings.Contains(v, "Add a new rule") {
		t.Fatalf("search:\n%s", v)
	}
	m = typeText(t, m, "zz")
	if v := stripANSI(m.View()); !strings.Contains(v, `No rules match "webzz"`) {
		t.Fatalf("no match:\n%s", v)
	}
	m = update(t, m, keyMsg("esc"))
	if m.permPanel == nil || m.permPanel.search != "" {
		t.Fatal("esc should clear the search first")
	}
	// A rule from --allowed-tools is listed but cannot be deleted here.
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	if v := stripANSI(m.View()); !strings.Contains(v, "From command-line arguments") || !strings.Contains(v, "can't be deleted here") {
		t.Fatalf("flag rule:\n%s", v)
	}
}

func TestPermissionsWorkspaceAndBlocked(t *testing.T) {
	_, proj := permEnv(t, "", "")
	extra := t.TempDir()
	m := permModel(t)
	m = update(t, m, keyMsg("left"))
	if v := stripANSI(m.View()); !strings.Contains(v, "No recent blocks") {
		t.Fatalf("blocked tab:\n%s", v)
	}
	m = update(t, m, keyMsg("left"), keyMsg("left")) // wraps to Auto mode, then Workspace
	v := stripANSI(m.View())
	// A long folder, as on a Mac, goes on the next line.
	if !strings.Contains(strings.Join(strings.Fields(v), " "), "Started in: "+proj) || !strings.Contains(v, "Add directory…") {
		t.Fatalf("workspace:\n%s", v)
	}
	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	m = typeText(t, m, extra)
	m = update(t, m, keyMsg("enter"))
	if len(m.opts.AddDirs) != 1 || m.opts.AddDirs[0] != extra {
		t.Fatalf("dirs = %v", m.opts.AddDirs)
	}
	m = update(t, m, keyMsg("esc"))

	m.recordPermBlock("Bash(rm victim.txt)", `Error: Permission to use bash has been denied by the rule "Bash(rm:*)" in the settings. Do not try to get the same effect another way.`)
	m.permissionsCommand("")
	m = update(t, m, keyMsg("left"))
	v = stripANSI(m.View())
	if !strings.Contains(v, "Bash(rm victim.txt)") || !strings.Contains(v, `denied by the rule "Bash(rm:*)" in the settings.`) || strings.Contains(v, "Do not try") {
		t.Fatalf("blocked:\n%s", v)
	}
}

func TestRuleDescription(t *testing.T) {
	for rule, want := range map[string]string{
		"Bash(npm test)": "The Bash command npm test",
		"Bash(ls:*)":     "Bash commands that start with ls",
		"Bash(git *)":    "Bash commands that start with git",
		"WebFetch":       "Any use of the WebFetch tool",
		"Read(./.env)":   "Read with ./.env",
	} {
		if got := ruleDescription(rule); got != want {
			t.Errorf("%s: %q", rule, got)
		}
	}
	for _, bad := range []string{"", "Bash(", "Bash()", "two words"} {
		if checkPermRule(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A command whose menu was closed (esc, or a trailing space) went to the
// model as a prompt instead of running.
func TestSlashCommandWithMenuClosedRuns(t *testing.T) {
	permEnv(t, "", "")
	for _, text := range []string{"/permissions", "/permissions "} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m.input.SetValue(text)
		m.menuOpen = false
		m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if m.running || m.permPanel == nil {
			t.Fatalf("%q: running=%v dialog=%v", text, m.running, m.permPanel != nil)
		}
	}
}

// A tool call refused by a rule shows under "Recently blocked".
func TestDeniedToolCallIsRecentlyBlocked(t *testing.T) {
	permEnv(t, "", "")
	m := newModel(plainOpts())
	m.width, m.height = 110, 40
	m.running = true
	m = update(t, m,
		eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "name": "bash", "tool_call_id": "c1", "command": "rm victim.txt"}}},
		eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "is_error": true,
			"summary": `Error: Permission to use bash has been denied by the rule "Bash(rm:*)" in the settings. Do not try to get the same effect another way; tell the user what you needed.`}}},
		eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "name": "bash", "tool_call_id": "c2", "command": "false"}}},
		eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c2", "is_error": true, "summary": "Error: exit status 1"}}})
	if len(m.permBlocks) != 1 || !strings.Contains(m.permBlocks[0].label, "rm victim.txt") {
		t.Fatalf("blocks = %+v", m.permBlocks)
	}
	m.permissionsCommand("")
	m = update(t, m, keyMsg("left"))
	if v := stripANSI(m.View()); !strings.Contains(v, "rm victim.txt") || !strings.Contains(v, `"Bash(rm:*)"`) {
		t.Fatalf("Recently blocked:\n%s", v)
	}
}
