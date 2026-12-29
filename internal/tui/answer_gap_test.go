package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// TestStreamedAnswerKeepsItsDistance: an answer stands a blank line below the
// call before it while it arrives, as it does when it is whole. Without the
// line everything below jumps down when the turn ends.
func TestStreamedAnswerKeepsItsDistance(t *testing.T) {
	for tool, args := range map[string]string{"bash": `{"command":"make"}`, "task": `{"agent_id":"Explore","description":"Find callers"}`} {
		m := newModel(Options{})
		m.width, m.height, m.running = 100, 40, true
		m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": tool, "tool_call_id": "c1", "arguments": args}})
		m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": tool, "tool_call_id": "c1", "summary": "it is done"}})
		m.answer = "It is built."
		rows := strings.Split(stripANSI(m.View()), "\n")
		for i, row := range rows {
			if strings.HasPrefix(row, "● It is built.") && strings.TrimSpace(rows[i-1]) != "" {
				t.Errorf("%s: no blank line above the answer:\n%s", tool, strings.Join(rows[:i+1], "\n"))
			}
		}
		if !strings.Contains(strings.Join(rows, "\n"), "● It is built.") {
			t.Fatalf("%s: no answer on the screen:\n%s", tool, strings.Join(rows, "\n"))
		}
	}
}
