package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

func TestSplitLines(t *testing.T) {
	t.Parallel()
	got := splitLines("one\r\ntwo\nthree\n")
	want := []string{"one", "two", "three"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d: %q != %q", i, got[i], want[i])
		}
	}
}

func TestComposedInputJoinsPasteAndTail(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.pasteHead = []string{"line one", "line two"}
	m.input.SetValue("line three")
	if got := m.composedInput(); got != "line one\nline two\nline three" {
		t.Fatalf("got %q", got)
	}
}

func TestComposedInputKeepsBlankRowsWithin(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.pasteHead = []string{"a", "", "b"}
	m.input.SetValue("  ")
	if got := m.composedInput(); got != "a\n\nb" {
		t.Fatalf("got %q", got)
	}
}

func TestUnbracketedMultilinePasteSubmitsFirstAndQueuesRest(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{name: "LF", text: "first\nsecond\nthird"},
		{name: "CRLF", text: "first\r\nsecond\r\nthird"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newModel(plainOpts())
			mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.text)})
			m = mm.(model)
			if len(m.history) != 2 || !strings.Contains(m.history[1], "first") {
				t.Fatalf("first submitted line = %v", m.history)
			}
			if len(m.queued) != 2 || m.queued[0] != "second" || m.queued[1] != "third" {
				t.Fatalf("queued lines = %q, want [second third]", m.queued)
			}
			if m.composedInput() != "" {
				t.Fatalf("remaining input = %q, want empty", m.composedInput())
			}
		})
	}
}

func TestSingleLinePasteGoesToInput(t *testing.T) {
	m := newModel(plainOpts())
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("no newline"), Paste: true}
	mm, _ := m.Update(paste)
	m2 := mm.(model)
	if len(m2.pasteHead) != 0 {
		t.Fatalf("unexpected head rows: %v", m2.pasteHead)
	}
}

func TestRenderInputFrameLines(t *testing.T) {
	t.Parallel()
	got := RenderInputFrameLines(ptr(plainOpts()), []string{"❯ first", "second"}, 40, core.ModeAutonomous, false, 0)
	if !strings.Contains(got, "❯ first") || !strings.Contains(got, "  second") {
		t.Fatalf("stacked rows missing:\n%s", got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("plain frame has ANSI: %q", got)
	}
}

func TestStashReplacesDraftAndRestoresPaste(t *testing.T) {
	m := newModel(plainOpts())
	key := tea.KeyMsg{Type: tea.KeyCtrlS}
	m.input.SetValue("first draft")
	m = update(t, m, key)
	if m.input.Value() != "" || !strings.Contains(m.View(), "draft stashed") {
		t.Fatal(m.View())
	}
	m.pasteHead = []string{"  line one", ""}
	m.input.SetValue("last line ")
	m.input.SetCursor(3)
	m = update(t, m, key, key)
	if len(m.pasteHead) != 2 || m.pasteHead[0] != "  line one" || m.pasteHead[1] != "" || m.input.Value() != "last line " || m.input.Position() != 3 || m.stashedDraft != nil {
		t.Fatal(m.inputLines())
	}
}

func TestStashShellMode(t *testing.T) {
	m := newModel(plainOpts())
	key := tea.KeyMsg{Type: tea.KeyCtrlS}
	m = update(t, m, keyMsg("!"), keyMsg("echo hello"), key)
	if m.shellMode {
		t.Fatal("stashing a shell command left the composer in shell mode")
	}
	m = update(t, m, key)
	if !m.shellMode || m.input.Value() != "echo hello" {
		t.Fatal(m.View())
	}
}
