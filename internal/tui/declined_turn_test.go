package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// TestDeclinedTurnAsksOnce: a "no" to a permission prompt asks what to do
// instead under the call, and not again as if the model had answered. The
// call did not run and did not fail.
func TestDeclinedTurnAsksOnce(t *testing.T) {
	m := newModel(Options{})
	m.width, m.height = 100, 30
	m.running = true
	m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "arguments": `{"command":"make deploy"}`}})
	m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "is_error": true, "summary": "Interrupted · What should OnlyBash do instead?"}})
	m.finishTurn(&core.Event{Type: "task.completed"}, &client.TaskResult{Output: "Stopped: you declined a permission prompt. What should OnlyBash do instead?"}, nil)
	got := stripANSI(strings.Join(m.history, ""))
	if strings.Contains(got, "Stopped: you declined") || strings.Contains(got, "failed") || strings.Contains(got, "ran 1") || !strings.Contains(got, "1 declined") {
		t.Errorf("the end of the turn:\n%s", got)
	}
	if len(m.answers) != 0 {
		t.Errorf("/copy would take this for an answer: %q", m.answers)
	}
}
