package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

// finish runs a command's work and applies its message.
func finish(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	next, _ := m.Update(cmd())
	return next.(model)
}

func TestPluginPanel(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir := t.TempDir()
	put := func(p, b string) {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("p/.claude-plugin/plugin.json", `{"name":"demo"}`)
	put("p/commands/go.md", "Go")
	put("p/.mcp.json", `{"mcpServers":{"srv":{"command":"run-me","args":["`+strings.Repeat("a", 900)+`TAIL"]}}}`)
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 80, 18
	count := func() int {
		st, err := config.PluginStore().State()
		if err != nil {
			t.Fatal(err)
		}
		return len(st.Plugins)
	}

	cmd := m.execCommandArgs("/plugin", "install ./p")
	m = pressKeys(t, m, keyRunes("y")) // typed while it is fetched: no approval
	m = finish(t, m, cmd)
	if v := m.View(); !strings.Contains(v, "Install this plugin?") || !strings.Contains(v, "more lines, then you can approve") {
		t.Fatalf("review:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("y"))
	if m.pluginPanel.staged == nil || count() != 0 {
		t.Fatal("approved before all of it was on screen")
	}
	all := m.View()
	for i := 0; i < 30 && !m.pluginPanel.seenEnd; i++ {
		m = pressKeys(t, m, kSpace)
		all += m.View()
	}
	if !strings.Contains(all, "TAIL") || !strings.Contains(all, "y to approve") {
		t.Fatalf("the end of the command was not shown:\n%s", all)
	}
	next, cmd := m.Update(keyRunes("y"))
	m = finish(t, next.(model), cmd)
	if count() != 1 {
		t.Fatalf("not installed:\n%s", m.View())
	}
	if v := m.View(); !strings.Contains(v, "✔ demo@local   user · 1 skill · 1 MCP server") || !strings.Contains(v, "Installed demo@local") {
		t.Fatalf("list:\n%s", v)
	}
	next, cmd = m.Update(kSpace)
	m = finish(t, next.(model), cmd)
	if v := m.View(); !strings.Contains(v, "◯ demo@local   disabled") {
		t.Fatalf("switch off:\n%s", v)
	}
	m = pressKeys(t, m, kEsc)
	if m.pluginPanel != nil {
		t.Fatal("still open")
	}

	// Closing the panel while it fetches drops the result.
	put("q/commands/x.md", "X")
	cmd = m.execCommandArgs("/plugin", "install ./q")
	m = pressKeys(t, m, kEsc)
	m = finish(t, m, cmd)
	if m.pluginPanel != nil || count() != 1 {
		t.Fatal("a cancelled install came back")
	}
	if left, _ := os.ReadDir(filepath.Join(config.PluginStore().Root, "staging")); len(left) != 0 {
		t.Fatalf("staging left: %v", left)
	}
}
