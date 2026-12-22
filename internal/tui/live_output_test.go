package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// PRD-048 S48-5: the running command's newest lines draw under its row and
// go away when it ends.
func TestLiveTailUnderRunningRow(t *testing.T) {
	m := newModel(plainOpts())
	m.running = true
	next, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "go test ./...", "arguments": `{"command":"go test ./..."}`}})
	m = next.(model)
	next, _ = m.handleEvent(&core.Event{Type: "tool.output", Data: map[string]any{"tool_call_id": "c1", "tail": "ok  pkg/a\nok  pkg/b\n--- FAIL: TestX"}})
	m = next.(model)
	body := stripANSI(m.conversationBody())
	if !strings.Contains(body, "⎿  ok  pkg/a") || !strings.Contains(body, "--- FAIL: TestX") {
		t.Fatalf("live tail missing:\n%s", body)
	}
	next, _ = m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": "ok"}})
	m = next.(model)
	if strings.Contains(stripANSI(m.conversationBody()), "pkg/b") && m.liveTails["c1"] != "" {
		t.Fatal("live tail kept after the call ended")
	}
}

// S48-6: offset reads are appended to the page; a gap is marked; an older
// server's full read replaces it.
func TestMergeShellOutput(t *testing.T) {
	off := func(n int64) *int64 { return &n }
	prev := &client.Shell{ID: "sh", Output: "abc", NextOffset: off(3)}
	got := mergeShellOutput(prev, &client.Shell{ID: "sh", Output: "def", NextOffset: off(6)})
	if got.Output != "abcdef" || *got.NextOffset != 6 {
		t.Fatalf("append %+v", got)
	}
	got = mergeShellOutput(prev, &client.Shell{ID: "sh", Output: "xyz", NextOffset: off(99), Gap: true})
	if !strings.HasPrefix(got.Output, "… earlier output dropped …") {
		t.Fatalf("gap %+v", got)
	}
	full := &client.Shell{ID: "sh", Output: "whole log"}
	if mergeShellOutput(prev, full) != full {
		t.Fatal("old server's full read should replace")
	}
}
