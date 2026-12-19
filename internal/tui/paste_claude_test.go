package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// Bracketed paste, as measured against Claude Code 2.1.353
// (research/claude-code-agent-ux/paste-parity.md).

func pasteMsg(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

func feed(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	for _, msg := range msgs {
		mm, _ := m.Update(msg)
		m = mm.(model)
	}
	return m
}

func TestShortMultilinePasteStaysInPromptUnsent(t *testing.T) {
	for _, text := range []string{"first\nsecond\nthird", "first\r\nsecond\r\nthird"} {
		m := feed(t, newModel(plainOpts()), pasteMsg(text))
		if len(m.queued) != 0 || m.running {
			t.Fatalf("paste was sent: queued=%q running=%v", m.queued, m.running)
		}
		if got := m.composedInput(); got != "first\nsecond\nthird" {
			t.Fatalf("prompt = %q", got)
		}
		if m.hasPasteToken() {
			t.Fatal("3 lines must stay inline, not become a token")
		}
	}
}

func TestLongPasteBecomesToken(t *testing.T) {
	m := newModel(plainOpts())
	m = feed(t, m, pasteMsg("a\nb\nc\nd"))
	if got := m.input.Value(); got != "[Pasted text #1 +3 lines]" {
		t.Fatalf("4 lines: input = %q", got)
	}
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.input.Value() != "" {
		t.Fatalf("backspace left %q, want the token deleted whole", m.input.Value())
	}
	m = feed(t, m, pasteMsg(strings.Repeat("x", 800)))
	if m.hasPasteToken() || len(m.input.Value()) != 800 {
		t.Fatal("800 characters must stay inline")
	}
	m.input.Reset()
	m = feed(t, m, pasteMsg(strings.Repeat("x", 801)))
	if got := m.input.Value(); got != "[Pasted text #2]" {
		t.Fatalf("801 characters: input = %q (the number keeps counting)", got)
	}
}

func TestPasteTokenAtCursorAndSentExpanded(t *testing.T) {
	m := newModel(plainOpts())
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("before ")}, pasteMsg("y1\ny2\ny3\ny4"),
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" after")})
	if got := m.input.Value(); got != "before [Pasted text #1 +3 lines] after" {
		t.Fatalf("input = %q", got)
	}
	if !strings.Contains(m.View(), "paste again to expand") {
		t.Fatal("footer lacks the expand hint")
	}
	if got := m.expandPastes(m.composedInput()); got != "before y1\ny2\ny3\ny4 after" {
		t.Fatalf("sent = %q", got)
	}
	// ← steps over " after" one rune at a time, then the token in one go.
	for range " after" {
		m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	}
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.input.Position() != len("before ") {
		t.Fatalf("cursor = %d, want before the token", m.input.Position())
	}
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.input.Position() != len("before [Pasted text #1 +3 lines]") {
		t.Fatalf("cursor = %d, want after the token", m.input.Position())
	}
}

func TestPasteAgainExpands(t *testing.T) {
	m := newModel(plainOpts())
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("before ")}, pasteMsg("y1\ny2\ny3\ny4"),
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" after")}, pasteMsg("y1\ny2\ny3\ny4"))
	if m.hasPasteToken() {
		t.Fatal("second paste of the same text must expand the token")
	}
	if got := m.composedInput(); got != "before y1\ny2\ny3\ny4 after" {
		t.Fatalf("prompt = %q", got)
	}
}

func TestSubmittedPasteSendsTextAndHistoryKeepsToken(t *testing.T) {
	m := newModel(plainOpts())
	m = feed(t, m, pasteMsg("p1\np2\np3\np4"), tea.KeyMsg{Type: tea.KeyEnter})
	if !m.running {
		t.Fatal("Enter did not send")
	}
	if !strings.Contains(strings.Join(m.history, ""), "p4") {
		t.Fatalf("transcript lacks the pasted text: %q", m.history)
	}
	if n := len(m.inputHistory); n == 0 || m.inputHistory[n-1] != "[Pasted text #1 +3 lines]" {
		t.Fatalf("history = %q", m.inputHistory)
	}
}

// Claude Code 2.1.353: ctrl+c on an idle prompt with text clears it, keeps
// the text in ↑ history and arms exit; it does not quit.
func TestCtrlCClearsPromptWithText(t *testing.T) {
	m := newModel(plainOpts())
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("draft one")}, pasteMsg("a\nb"))
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = mm.(model)
	if m.composedInput() != "" || len(m.pasteHead) != 0 {
		t.Fatalf("prompt not cleared: %q", m.composedInput())
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("ctrl+c on text must not quit")
		}
	}
	if m.exitArmed.IsZero() {
		t.Fatal("clearing ctrl+c should arm exit, as Claude Code does")
	}
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if got := m.composedInput(); got != "draft onea\nb" {
		t.Fatalf("↑ after clearing = %q, want the cleared draft", got)
	}
}
