package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
)

func TestStorageFailedIsSaidInPlainWords(t *testing.T) {
	ev := &core.Event{Type: "storage.failed", Data: map[string]any{"reason": "the disk is full", "remedy": "free some space"}}
	want := "this conversation cannot be saved: the disk is full. It goes on in memory. Please free some space; it is then saved by itself."
	if got := RenderEvent(Options{}, ev); !strings.Contains(got, want) {
		t.Fatalf("%q", got)
	}
}

// In a narrow window the line wraps; what to do is at its end.
func TestStorageFailedWrapsInANarrowWindow(t *testing.T) {
	m := newModel(Options{})
	m.width, m.height = 60, 30
	mm, _ := m.handleEvent(&core.Event{Type: "storage.failed", Data: map[string]any{"reason": "the disk is full", "remedy": "free some space"}})
	text := stripANSI(layoutText(mm.(model).history[len(mm.(model).history)-1], 60))
	for _, l := range strings.Split(text, "\n") {
		if w := ansi.StringWidth(l); w > 60 {
			t.Errorf("%d columns: %q", w, l)
		}
	}
	if got := strings.Join(strings.Fields(text), " "); !strings.Contains(got, "Please free some space; it is then saved by itself. Until then, do not stop OnlyBash or this computer.") {
		t.Errorf("%q", text)
	}
}
