package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// A plugin that another terminal installs is loaded with the next prompt, and
// the conversation says so, once.
func TestPluginInstalledElsewhere(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	src := filepath.Join(t.TempDir(), "demo")
	put := func(p, b string) {
		full := filepath.Join(src, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".claude-plugin/plugin.json", `{"name":"demo","version":"1.0"}`)
	put("commands/hi.md", "hi")
	o := plainOpts()
	o.Workspace = t.TempDir()
	m := newModel(o)
	m.width, m.height = 100, 40
	m = finish(t, m, m.pluginsElsewhere()) // what is there at the start
	prompt := func() string {
		time.Sleep(20 * time.Millisecond) // the clock of files has steps
		before := len(strings.Join(m.history, ""))
		m = finish(t, m, m.pluginsElsewhere())
		return strings.Join(m.history, "")[before:]
	}
	if got := prompt(); got != "" {
		t.Fatalf("nothing changed: %s", got)
	}
	install := func() {
		t.Helper()
		g, err := config.PluginStore().Prepare(context.Background(), src, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := config.InstallPlugin(context.Background(), g, config.PluginScopeUser, ""); err != nil {
			t.Fatal(err)
		}
	}
	install()
	if got := prompt(); !strings.Contains(got, "+ demo@local installed (on)") || !strings.Contains(got, "from this prompt") {
		t.Errorf("after the installation: %q", got)
	}
	if got := prompt(); got != "" {
		t.Errorf("said twice: %q", got)
	}
	put(".claude-plugin/plugin.json", `{"name":"demo","version":"1.1"}`)
	install()
	if got := prompt(); !strings.Contains(got, "demo@local updated: 1.0 → 1.1") {
		t.Errorf("after the update: %q", got)
	}
	path := config.SettingsPath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "{", `{"theme":"dark",`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := prompt(); got != "" {
		t.Errorf("another setting: %q", got)
	}
	if err := os.WriteFile(path, []byte(`{"enabledPlugins":{"demo@local":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := prompt(); !strings.Contains(got, "demo@local switched off") {
		t.Errorf("after it was switched off: %q", got)
	}
	if err := os.WriteFile(filepath.Join(config.PluginStore().Root, "installed.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if first, second := prompt(), prompt(); !strings.Contains(first, "could not be read") || second != "" {
		t.Errorf("an unreadable list: %q, then %q", first, second)
	}
	m.opts.SafeMode = true
	if m.pluginsElsewhere() != nil {
		t.Error("it looks in safe mode, which uses none")
	}
}

// Monitors are counted by their own name, and are no work that goes on after
// a turn.
func TestMonitorsOnScreen(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height, m.sessionID = 100, 40, "ses"
	mon := client.Shell{ID: "sh_1", SessionID: "ses", Command: "tail -F log", Description: "App log", State: "running", Background: true, Monitor: "demo@local", StartedAt: time.Now()}
	next, _ := m.handleEvent(&core.Event{Type: "monitor.started", Data: map[string]any{"plugin": "demo@local", "name": "log", "description": "App log"}})
	m = *next
	if v := strings.Join(m.history, ""); !strings.Contains(v, `Monitor "App log" of the plugin demo@local started · /tasks shows it`) {
		t.Errorf("the start: %q", v)
	}
	next, _ = m.handleEvent(&core.Event{Type: "monitor.started", Data: map[string]any{"plugin": "demo@local", "name": "log", "description": "App log", "error": "guard.sh changed"}})
	m = *next
	if v := strings.Join(m.history, ""); !strings.Contains(v, `did not start: guard.sh changed`) {
		t.Errorf("no start: %q", v)
	}
	m.applyShells(shellsMsg{session: "ses", shells: []client.Shell{mon}})
	if got := m.View(); !strings.Contains(got, "1 monitor · ") {
		t.Errorf("the footer:\n%s", got)
	}
	if n := m.stillRunning(); n != 0 {
		t.Errorf("%d go on after the turn", n)
	}
	other := mon
	other.ID, other.Monitor = "sh_2", ""
	m.applyShells(shellsMsg{session: "ses", shells: []client.Shell{mon, other}})
	if got := m.View(); !strings.Contains(got, "2 background tasks") || m.stillRunning() != 1 {
		t.Errorf("with a command:\n%s", got)
	}
	m.bg = &bgSheet{}
	if got := m.View(); !strings.Contains(got, "monitor of demo@local · running") {
		t.Errorf("the list:\n%s", got)
	}
	m.bg.detail = "sh_1"
	mon.Output = "one\x1b]0;evil\x07 \x1b[31mred\x1b[2J\n"
	m.bg.output = &mon
	if got := m.View(); !strings.Contains(got, "monitor of demo@local") || strings.Contains(got, "\x1b]0;evil") || strings.Contains(got, "\x1b[2J") {
		t.Errorf("the page:\n%q", got)
	}
	m.bg = nil
	code := 1
	mon.State, mon.ExitCode = "failed", &code
	m.applyShells(shellsMsg{session: "ses", shells: []client.Shell{mon}})
	if v := strings.Join(m.history, ""); !strings.Contains(v, `Monitor "App log" ended (exit code 1)`) {
		t.Errorf("the end: %q", v)
	}
}
