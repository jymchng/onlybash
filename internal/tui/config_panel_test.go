package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func pressInfo(m *model, keys ...string) {
	kinds := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "down": tea.KeyDown, "up": tea.KeyUp, "left": tea.KeyLeft, "right": tea.KeyRight, "tab": tea.KeyTab, "end": tea.KeyEnd, "ctrl+s": tea.KeyCtrlS}
	for _, k := range keys {
		if m.info == nil {
			return
		}
		if kind, ok := kinds[k]; ok {
			m.handleInfoKey(tea.KeyMsg{Type: kind})
		} else {
			m.handleInfoKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
}

func TestConfigSwitches(t *testing.T) {
	home, managed := t.TempDir(), filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	if err := os.WriteFile(managed, []byte(`{"promptCaching":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	open := func(keys ...string) string {
		m.openInfo("Config")
		m.renderInfoSheet(100)
		pressInfo(&m, keys...)
		if m.info == nil {
			return ""
		}
		return stripANSI(m.renderInfoSheet(100))
	}
	saved := func() string { data, _ := os.ReadFile(filepath.Join(home, "settings.json")); return string(data) }

	if v := open(); !strings.Contains(v, "❯ Auto-compact:") || !strings.Contains(v, "type to search") {
		t.Fatalf("first:\n%s", v)
	}
	if open("enter"); !strings.Contains(saved(), `"autoCompact": false`) {
		t.Fatalf("saved %s", saved())
	}
	if v := open("dark", "right"); !strings.Contains(v, "‹ light ›") || !strings.Contains(saved(), `"theme": "light"`) {
		t.Fatalf("theme:\n%s\n%s", v, saved())
	}
	if v := open("dark", "left"); !strings.Contains(v, "‹ dark ›") {
		t.Fatalf("theme back:\n%s", v)
	}
	if v := open("prompt caching", "enter"); !strings.Contains(v, "is set by your organization") || strings.Contains(saved(), "promptCaching") {
		t.Fatalf("managed:\n%s\n%s", v, saved())
	}
	if v := open("tips", "enter"); !strings.Contains(v, "off") || !turnedOff(m.opts.screen().SpinnerTipsEnabled) {
		t.Fatalf("tips:\n%s", v)
	}
	if v := open("nothing like it", "enter"); !strings.Contains(v, "No setting has that name") {
		t.Fatalf("no match:\n%s", v)
	}
	if v := open("max", "esc"); !strings.Contains(v, "❯ Auto-compact:") {
		t.Fatalf("esc does not end the search:\n%s", v)
	}
	if open("tab"); m.info.tabs[m.info.tab] != "Usage" {
		t.Fatal("tab does not switch")
	}
	if open("right"); m.info.tabs[m.info.tab] != "Usage" { // a switch leaves the arrows to the tabs
		t.Fatal("→ does not switch")
	}
	if open("max", "enter"); m.info != nil || m.input.Value() != "/config maxOutputTokens=" {
		t.Fatalf("a typed value: %q", m.input.Value())
	}
	m.input.SetValue("my draft")
	if v := open("max", "enter"); m.input.Value() != "my draft" || !strings.Contains(v, "/config maxOutputTokens=") {
		t.Fatalf("draft %q:\n%s", m.input.Value(), v)
	}
	m.opts.RemoteServer = true
	was := saved()
	if v := open("enter"); !strings.Contains(v, "settings of its own") || saved() != was {
		t.Fatalf("remote:\n%s", v)
	}
}

// noClipboardTool leaves only the terminal to copy with.
func noClipboardTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	old := windowsClipboard
	t.Cleanup(func() { windowsClipboard = old })
	windowsClipboard = func(string) error { return errors.New("no clipboard") }
}

func TestCopyPicker(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	noClipboardTool(t)
	var copied string
	orig := osc52
	t.Cleanup(func() { osc52 = orig })
	osc52 = func(s string) { copied = s }
	answer := "Do this:\n\n1. first\n   ```go title\n   a := 1\n     b()\n   ```\n\n> Dear all,\n>\n> thanks\n\n~~~\n```\n~~~\nand `x`"
	parts := copyParts(answer)
	if len(parts) != 3 || parts[0].name != "Code go" || parts[0].text != "a := 1\n  b()" || parts[1].text != "Dear all,\n\nthanks" || parts[2].text != "```" {
		t.Fatalf("%+v", parts)
	}
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	m.answers = []string{answer}
	last := func() string { return stripANSI(m.history[len(m.history)-1]) }
	m.copyCommand("")
	if v := stripANSI(m.renderInfoSheet(80)); copied != "" || !strings.Contains(v, "❯ Full response") || !strings.Contains(v, "Code go        2 lines · a := 1") {
		t.Fatalf("%q\n%s", copied, v)
	}
	if pressInfo(&m, "down", "enter"); copied != "a := 1\n  b()" || m.info != nil || !strings.Contains(last(), "through the terminal") {
		t.Fatalf("%q %s", copied, last())
	}
	m.copyCommand("")
	pressInfo(&m, "down", "down", "w")
	_, path, _ := strings.Cut(strings.Join(strings.Fields(last()), " "), "characters to ")
	if data, err := os.ReadFile(strings.TrimSpace(path)); err != nil || string(data) != "Dear all,\n\nthanks\n" {
		t.Fatalf("%q %v", data, err)
	}
	m.copyCommand("")
	if pressInfo(&m, "end", "enter"); copied != answer {
		t.Fatalf("%q", copied)
	}
	if copied = ""; m.copyCommand("") != nil || m.info != nil || copied != answer {
		t.Fatal("asked again")
	}
}

func TestTasksPanel(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	view := func() string { return stripANSI(m.renderBackgroundSheet(100)) }
	press := func(kinds ...tea.KeyType) {
		for _, k := range kinds {
			m.handleBackgroundKey(tea.KeyMsg{Type: k})
		}
	}
	m.tasksCommand()
	if v := view(); !strings.Contains(v, "Nothing is running") || !strings.Contains(v, "Earlier in this session (0)") {
		t.Fatal(v)
	}
	bad := 2
	m.shells = []client.Shell{
		{ID: "sh0", Command: "make", State: "exited", Background: true, ExitCode: &bad},
		{ID: "sh1", Command: "sleep 100", State: "running", Background: true},
	}
	m.subagents = []subagentEntry{
		{TaskID: "t1", SessionID: "s1", Name: "scout", Brief: "look around", State: core.TaskCompleted},
		{TaskID: "t2", SessionID: "s2", Name: "fixer", Brief: "repair it", Model: "small-1", State: core.TaskRunning},
		{TaskID: "t3", Script: true, Name: "of a workflow", State: core.TaskRunning},
	}
	v := view()
	for _, want := range []string{"2 background tasks", "❯ ● sleep 100", "shell · running", "fixer: repair it", "agent · running · small-1", "Earlier in this session (2)", "x to stop"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, v)
		}
	}
	if strings.Contains(v, "scout") || strings.Contains(v, "workflow") {
		t.Fatal(v)
	}
	press(tea.KeyDown, tea.KeyDown, tea.KeyEnter, tea.KeyDown)
	if v = view(); !strings.Contains(v, "❯ ● scout: look around") || !strings.Contains(v, "exited (exit code 2)") || strings.Contains(v, "x to stop") {
		t.Fatal(v)
	}
	if press(tea.KeyEnter); m.bg != nil || m.viewKey != "t1" {
		t.Fatalf("agent not opened: %q", m.viewKey)
	}
	m.viewMain()
	m.tasksCommand()
	if press(tea.KeyEnter); m.bg == nil || m.bg.detail != "sh1" {
		t.Fatal("shell not opened")
	}
}
