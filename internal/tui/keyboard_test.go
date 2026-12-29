package tui

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPlainKeys(t *testing.T) {
	for in, want := range map[string]string{
		"abc\r":         "abc\r",
		"\x1b[13;2u":    "\x1b\r", // Shift+Enter: kitty
		"\x1b[27;2;13~": "\x1b\r", // xterm and tmux
		"\x1b[13;3u":    "\x1b\r",
		"\x1b[13;5u":    "\r",
		"\x1b[27u":      "\x1b",
		"\x1b[99;5u":    "\x03", "\x1b[99;69u": "\x03", // Caps Lock
		"\x1b[1089::99;5u": "\x03", // Ctrl+C on a Cyrillic keyboard
		"\x1b[116;3u":      "\x1bt",
		"\x1b[116:84;4u":   "\x1bT",
		"\x1b[45:95;6u":    "\x1f", // Ctrl+_
		"\x1b[9;2u":        "\x1b[Z",
		"\x1b[127;5u":      "\x1b\x7f",
		"\x1b[32;5u":       "\x00",
		"\x1b[57414u":      "\r", "\x1b[57400u": "1", "\x1b[57419u": "\x1b[A",
		"\x1b[99;9u":  "", // Cmd+C
		"\x1b[1;129A": "\x1b[A", "\x1b[1;130A": "\x1b[1;2A", "\x1b[5;129~": "\x1b[5~",
		"\x1b[1;5A": "\x1b[1;5A", "\x1b[3~": "\x1b[3~", "\x1b[<65;12;20M": "\x1b[<65;12;20M", "\x1b[I": "\x1b[I",
		"a\x1b[13;2ub":                           "a\x1b\rb",
		"\x1b[200~\x1b[13;2u\x1b[201~\x1b[13;2u": "\x1b[200~\x1b[13;2u\x1b[201~\x1b\r",
		"x\x1b[13;":                              "x\x1b[13;",
	} {
		pasting := false
		if got := string(plainKeys([]byte(in), &pasting)); got != want || pasting {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	pasting := false // over two reads
	got := string(plainKeys([]byte("\x1b[200~a\x1b[13;2u"), &pasting)) + string(plainKeys([]byte("\x1b[13;2u\x1b[201~\x1b[13;2u"), &pasting))
	if got != "\x1b[200~a\x1b[13;2u\x1b[13;2u\x1b[201~\x1b\r" {
		t.Errorf("a paste is no keys: %q", got)
	}
}

// The terminal is asked only while it shows the program's screen.
func TestMoreKeysWithTheScreen(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	env := map[string]string{"TERM": "xterm-kitty"}
	k := &keyboardFile{File: f}
	k.on, k.off = moreKeys(func(n string) string { return env[n] })
	for _, s := range []string{altScreenOn, "text", altScreenOff} {
		if n, err := io.WriteString(k, s); n != len(s) || err != nil { // as Bubble Tea does
			t.Fatal(n, err)
		}
	}
	data, _ := os.ReadFile(f.Name())
	if want := altScreenOn + moreKeysOn + "text" + moreKeysOff + altScreenOff; string(data) != want {
		t.Errorf("%q", data)
	}
	env["TMUX"] = "x"
	if on, off := moreKeys(func(n string) string { return env[n] }); !strings.HasSuffix(on, otherKeysOn) || !strings.HasSuffix(off, otherKeysOff) {
		t.Errorf("tmux: %q %q", on, off)
	}
	env["TMUX"], env["TERM"] = "", "tmux-256color" // through ssh
	if on, _ := moreKeys(func(n string) string { return env[n] }); !strings.HasSuffix(on, otherKeysOn) {
		t.Errorf("tmux by its name: %q", on)
	}
	env["TERM"] = "linux"
	if on, _ := moreKeys(func(n string) string { return env[n] }); on != "" {
		t.Errorf("the Linux console shows it: %q", on)
	}
}

// Shift+Enter and Alt+Enter break the line, and so does Enter after "\".
func TestLineBreakKeys(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	newline := tea.KeyMsg{Type: tea.KeyEnter, Alt: true}
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.input.SetValue("one two")
	m.input.SetCursor(3)
	if m = update(t, m, newline); draftText(&m) != "one\n two" {
		t.Errorf("Alt+Enter: %q", draftText(&m))
	}
	m = newModel(plainOpts())
	m.width, m.height = 100, 30
	said := len(m.history)
	m.input.SetValue(`one\ two`)
	m.input.SetCursor(4)
	if m = update(t, m, enter); draftText(&m) != "one\n two" || len(m.history) != said {
		t.Errorf("\\ and Enter: %q", draftText(&m))
	}
}

func draftText(m *model) string {
	return strings.Join(append(append(slices.Clone(m.pasteHead), m.input.Value()), m.pasteTail...), "\n")
}

func TestShiftEnterInKeybindings(t *testing.T) {
	if k, err := claudeKey("shift+enter"); err != nil || k != "alt+enter" {
		t.Errorf("%q %v", k, err)
	}
}
