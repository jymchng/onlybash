package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPermissionsShowsDeadRules(t *testing.T) {
	permEnv(t, `{"permissions":{"ask":["Web-Search"],"deny":["Bash(rm *)"]}}`, `{"permissions":{"deny":["Bahs"],"allow":["Raed"]}}`)
	m := permModel(t)
	// Wide, so that a long temporary folder does not break the lines.
	view := func() string { return strings.Join(strings.Fields(stripANSI(m.renderPermissionsSheet(400))), " ") }
	if v := view(); strings.Contains(v, "⚠") {
		t.Errorf("allow tab: %s", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if v := view(); strings.Count(v, "⚠") != 1 || !strings.Contains(v, "Ask rule Web-Search in") || !strings.Contains(v, "Did you mean WebSearch?") {
		t.Errorf("ask tab: %s", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if v := view(); strings.Count(v, "⚠") != 1 || !strings.Contains(v, "Deny rule Bahs in") || !strings.Contains(v, "settings.local.json matches no tool, so it refuses nothing. Did you mean Bash?") {
		t.Errorf("deny tab: %s", v)
	}
	// Deleting it takes the warning away: down to the list, past "Add", the
	// user's rule, then the project's.
	for _, k := range []tea.KeyType{tea.KeyDown, tea.KeyDown, tea.KeyDown, tea.KeyEnter, tea.KeyUp, tea.KeyEnter} {
		m = update(t, m, tea.KeyMsg{Type: k})
	}
	if v := view(); strings.Contains(v, "⚠") || strings.Contains(v, "Bahs") {
		t.Errorf("after deleting: %s", v)
	}

	m.editPermission("deny Wirte")
	m.permissionsCommand("list")
	if h := strings.Join(strings.Fields(stripANSI(strings.Join(m.history, "\n"))), " "); !strings.Contains(h, "but it matches no tool, so it refuses nothing. Did you mean Write?") || strings.Count(h, "⚠") != 2 {
		t.Errorf("text: %s", h)
	}
}

// The rules of --bare and of a server elsewhere are not in these files.
func TestDeadRulesOfFlagsOnly(t *testing.T) {
	_, proj := permEnv(t, `{"permissions":{"deny":["Bahs"]}}`, "")
	for _, from := range []RuleSources{{Dir: proj, Bare: true}, {Dir: proj, Remote: true}, {Dir: proj, Setting: "local"}} {
		if got := DeadRules(from); len(got) != 0 {
			t.Errorf("%+v: %v", from, got)
		}
		from.Deny = []string{"Wbe\x1b[2JFetch", "WebFetch"}
		if got := DeadRules(from); len(got) != 1 || strings.Contains(got[0].Text, "\x1b") {
			t.Errorf("%+v: %q", from, got)
		}
	}
	many := DeadRules(RuleSources{Bare: true, Deny: []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}})
	if got := DeadRuleLines(many); len(many) != 7 || len(got) != maxDeadRules+1 || !strings.Contains(got[maxDeadRules], "config check") {
		t.Errorf("%q", got)
	}
}
