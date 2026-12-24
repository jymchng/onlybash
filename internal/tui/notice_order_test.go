package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// An agent notice arriving while a tool row waits for its result is
// written after that result, so it cannot split the row from its ⎿ block.
func TestNoticeWaitsForOpenToolRow(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.running = true
	mm, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "sleep 30"}})
	m = *mm
	m.addNotice("NOTICE\n")
	mm, _ = m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": "(No output)"}})
	m = *mm
	h := strings.Join(m.history, "")
	cmd, out, note := strings.Index(h, "sleep 30"), strings.Index(h, "(No output)"), strings.Index(h, "NOTICE")
	if cmd < 0 || out < 0 || note < 0 || !(cmd < out && out < note) {
		t.Fatalf("order wrong (cmd %d, result %d, notice %d):\n%s", cmd, out, note, h)
	}
	m.addNotice("LATER\n") // no open row: written at once
	if !strings.HasSuffix(strings.Join(m.history, ""), "LATER\n") {
		t.Fatal("notice held with no open tool row")
	}
}
