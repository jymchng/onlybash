package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A turn that ran while the conversation is compacted, such as the one for a
// finished agent, must not leave its own words on the working line.
func TestCompactionKeepsItsName(t *testing.T) {
	m := newModel(Options{})
	m.width, m.height, m.compacting = 100, 30, true
	m.commandStart = time.Now().Add(-75 * time.Second)
	m.started, m.verb, m.outChars = time.Now(), "Orbiting", 80
	if out := stripANSI(m.View()); !strings.Contains(out, "Compacting conversation… (1m 15s)") || strings.Contains(out, "Orbiting") {
		t.Errorf("the working line:\n%s", out)
	}
}

// The list after ? leaves the prompt in view in a low, narrow window, and
// says where the rest is.
func TestShortcutsLeaveThePrompt(t *testing.T) {
	m := newModel(Options{})
	m.width, m.height, m.showHelp = 60, 20, true
	out := stripANSI(m.View())
	if !strings.Contains(out, "❯") || !strings.Contains(out, "! for shell mode") || !strings.Contains(out, "… all of them: /help") {
		t.Errorf("the list hides the prompt:\n%s", out)
	}
	if m.height = 60; !strings.Contains(stripANSI(m.View()), "? to toggle shortcuts") {
		t.Error("a high window does not show the whole list")
	}
}

// With NO_COLOR the prompt still shows where the next key goes.
func TestNoColorKeepsTheCaret(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := newModel(Options{Plain: true})
	m = update(t, m, tea.WindowSizeMsg{Width: 60, Height: 20})
	m.input.Focus()
	m.input.SetValue("abc")
	m.input.SetCursor(1)
	// The row itself: without a terminal View has no escape codes at all.
	if out := m.withCaret(&m.input); !strings.Contains(out, "❯ a\x1b[7mb\x1b[0mc") {
		t.Errorf("no caret: %q", out)
	}
	m.input.SetValue("")
	if out := m.withCaret(&m.input); !strings.HasPrefix(out, "❯ \x1b[7m") {
		t.Errorf("no caret in an empty prompt: %q", out)
	}
	m.opts.ScreenReader = "on"
	if m.noCaret() == false {
		t.Error("a screen reader gets the escape codes")
	}
}
