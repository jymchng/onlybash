package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// S34-7: keybindings.json can remap "search" to another key and disable the
// default one with "none".
func TestSearchKeybindingRemapAndDisable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	path := filepath.Join(home, "keybindings.json")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reload := func(m model) model {
		t.Helper()
		f, err := readKeybindings()
		if err != nil {
			t.Fatal(err)
		}
		m.keymap = f.keys
		return m
	}

	write(`{"bindings":{"ctrl+g":"search"}}`)
	m := reload(newModel(plainOpts()))
	m.width, m.height = 80, 20
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	if m.find == nil || !m.find.active {
		t.Fatalf("ctrl+g bound to search did not open it: %+v", m.find)
	}

	// The default key is disabled.
	m.find = nil
	write(`{"bindings":{"ctrl+f":"none"}}`)
	m = reload(m)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.find != nil {
		t.Fatalf("ctrl+f disabled by keybindings still opened search: %+v", m.find)
	}
}

// Card #407: Claude Code's form of the file.
func TestClaudeKeybindings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	load := func(text string) (model, keyFile) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "keybindings.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		m := newModel(plainOpts())
		m.width, m.height = 100, 30
		f, err := readKeybindings()
		if err != nil {
			t.Fatal(err)
		}
		return m, f
	}
	m, f := load(`{"$schema":"x","bindings":[
{"context":"Global","bindings":{"meta+o":"app:toggleTranscript"}},
{"context":"Chat","bindings":{"enter":"chat:newline","ctrl+j":"chat:submit","ctrl+s":null,"ctrl+k ctrl+p":"chat:modelPicker",
 "ctrl+x ctrl+k":null,"meta+g":"command:help","K":"chat:undo","ctrl+k ctrl+l":"command:compact"}},
{"context":"Autocomplete","bindings":{"ctrl+n":"autocomplete:next"}},
{"context":"HistorySearch","bindings":{"ctrl+t":"historySearch:next"}},
{"context":"Select","bindings":{"q":"select:cancel","x":"select:accept"}},
{"context":"Chat","bindings":{"ctrl+c":"chat:cancel","ctl+k":"chat:undo","meta+w":"chat:fastMode","cmd+k":"chat:clearScreen","a b c":"chat:undo","ctrl+ k":"chat:undo"}}]}`)
	for _, want := range []string{"context Select (2 bindings)", "Chat ctrl+c: it always interrupts", `Chat ctl+k: "ctl" is not a modifier`, "Chat meta+w: OnlyBash has no action chat:fastMode there",
		"Chat cmd+k: the terminal does not send cmd", "Chat a b c: a binding is one key or two", "Chat ctrl+ k: "} {
		if !strings.Contains(strings.Join(f.not, "\n"), want) {
			t.Errorf("no %q in:\n%s", want, strings.Join(f.not, "\n"))
		}
	}
	if len(f.not) != 7 {
		t.Errorf("%d: %q", len(f.not), f.not)
	}
	m = pressAll(t, m, "a", "enter", "b", "ctrl+s")
	if got := m.composedInput(); got != "a\nb" || m.stashedDraft != nil {
		t.Fatalf("%q, stashed %q", got, m.stashedDraft)
	}
	if m = pressAll(t, m, "k"); m.composedInput() != "a" {
		t.Errorf("K is k, bound to undo: %q", m.composedInput())
	}
	if m = pressAll(t, m, "ctrl+k"); m.picker != nil || m.chordKey == "" {
		t.Error("the first of two keys waits")
	}
	if m = pressAll(t, m, "ctrl+p"); m.picker == nil {
		t.Fatal("the chord does nothing")
	}
	m = pressAll(t, m, "alt+o")
	if m.transcript != nil {
		t.Error("ctrl+o is the picker's to take, and so is a key bound to it")
	}
	m.picker = nil
	if m = pressAll(t, m, "alt+o"); m.transcript == nil {
		t.Error("alt+o opens the transcript")
	}
	if m = pressAll(t, m, "alt+o"); m.transcript != nil {
		t.Error("and closes it")
	}
	if m = pressAll(t, m, "alt+g"); m.info == nil || !m.info.help {
		t.Error("command:help")
	}
	m.info = nil
	m.running = true
	if m = pressAll(t, m, "ctrl+k", "ctrl+l"); len(m.queued) != 1 || m.queued[0] != "/compact" || m.composedInput() != "a" {
		t.Errorf("a command that waits for the turn: %q, draft %q", m.queued, m.composedInput())
	}
	m, _ = load(`{"bindings":[{"context":"Chat","bindings":{"ctrl+x ctrl+s":null,"ctrl+x":"chat:newline"}}]}`)
	if m = pressAll(t, m, "a", "ctrl+x", "b"); m.composedInput() != "a\nb" {
		t.Errorf("ctrl+x is free for one key: %q", m.composedInput())
	}
}
