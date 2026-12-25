package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func see(t *testing.T, m model, want ...string) string {
	t.Helper()
	v := stripANSI(m.View())
	for _, w := range want {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q:\n%s", w, v)
		}
	}
	return v
}

func TestAutoModeTab(t *testing.T) {
	home, _ := permEnv(t, "", "")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	if err := os.WriteFile(filepath.Join(home, "managed.json"), []byte(`{"autoMode":{"hard_deny":["$defaults","Never the bank."]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := permModel(t)
	for range permTabAuto - permTabAllow {
		m = update(t, m, keyMsg("right"))
	}
	see(t, m, "Add a new entry…", "hard_deny    the built-in entries ($defaults)", "hard_deny    Never the bank.")

	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	see(t, m, "1. hard_deny", "2. soft_deny    block, unless you ask for exactly it", "4. environment")
	m = typeText(t, update(t, m, keyMsg("down"), keyMsg("enter")), "No terraform.")
	see(t, m, "In your own words", "> No terraform.")
	m = update(t, m, keyMsg("enter"))
	see(t, m, "soft_deny    the built-in entries ($defaults)", "soft_deny    No terraform.")
	saved := func() string {
		data, _ := os.ReadFile(filepath.Join(home, "settings.json"))
		return strings.Join(strings.Fields(string(data)), "")
	}
	if got := saved(); got != `{"autoMode":{"soft_deny":["$defaults","Noterraform."]}}` {
		t.Fatal(got)
	}

	// The administrator's entries cannot be deleted.
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	see(t, m, "Never the bank.", "From managed settings", "It can't be deleted here.")
	m = update(t, m, keyMsg("enter"), keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	see(t, m, "Delete this soft_deny entry?", "No terraform.", "❯ No, cancel")
	m = update(t, m, keyMsg("up"), keyMsg("enter"))
	if got := saved(); got != `{"autoMode":{"soft_deny":["$defaults"]}}` {
		t.Fatal(got)
	}
	m = update(t, m, keyMsg("esc"))
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(out, "Added auto mode soft_deny entry No terraform.") || !strings.Contains(out, "Deleted auto mode soft_deny entry No terraform.") {
		t.Fatal(out)
	}
}

func TestNoAutoModeTabWithoutAutoMode(t *testing.T) {
	permEnv(t, "", "")
	m := permModel(t)
	m.opts.NoAuto = true
	if v := see(t, m, "Workspace"); strings.Contains(v, "Auto mode") {
		t.Fatal(v)
	}
	m = update(t, m, keyMsg("left"), keyMsg("left"))
	if m.permPanel.tab != permTabWorkspace {
		t.Fatalf("tab %d", m.permPanel.tab)
	}
}

func TestAllowRuleFromABlockedCommand(t *testing.T) {
	_, proj := permEnv(t, "", "")
	for command, rule := range map[string]string{"./deploy.sh staging": "Bash(./deploy.sh staging)", "./a && ./b": "", "rm *.log": ""} {
		m := permModel(t)
		b := block("blk_a", command, true)
		b.Tool = "bash"
		m = update(t, m, autoBlocksMsg{session: m.sessionID, blocks: []core.AutoBlock{b}}, keyMsg("left"), keyMsg("down"))
		if v := see(t, m, command); strings.Contains(v, "a to add an allow rule") != (rule != "") {
			t.Fatalf("%s:\n%s", command, v)
		}
		m = update(t, m, keyMsg("a"))
		if rule == "" {
			if m.permPanel.form != nil {
				t.Fatalf("a rule for %s", command)
			}
			continue
		}
		see(t, m, rule, "Where should this rule be saved?")
		update(t, m, keyMsg("enter"))
		if p := readPerms(t, filepath.Join(proj, ".onlybash", "settings.local.json")); len(p.Allow) != 1 || p.Allow[0] != rule {
			t.Fatalf("saved %+v", p)
		}
	}
}
