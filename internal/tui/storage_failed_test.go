package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestStorageFailedIsSaidInPlainWords(t *testing.T) {
	ev := &core.Event{Type: "storage.failed", Data: map[string]any{"reason": "the disk is full", "remedy": "free some space"}}
	want := "this conversation cannot be saved: the disk is full. It goes on in memory. Please free some space; it is then saved by itself."
	if got := RenderEvent(Options{}, ev); !strings.Contains(got, want) {
		t.Fatalf("%q", got)
	}
}
