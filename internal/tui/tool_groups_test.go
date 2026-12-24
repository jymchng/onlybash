package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func toolEv(m model, typ, id, cmd string, extra map[string]any) model {
	data := map[string]any{"tool": "bash", "tool_call_id": id, "command": cmd}
	for k, v := range extra {
		data[k] = v
	}
	next, _ := m.handleEvent(&core.Event{Type: typ, Data: data})
	return next.(model)
}

// TestToolGroupsFoldRuns: calls back to back fold into one row; text
// between calls starts a new run; calls in parallel fold too.
func TestToolGroupsFoldRuns(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m = toolEv(m, "tool.start", "a", "echo one", nil)
	m = toolEv(m, "tool.end", "a", "", map[string]any{"summary": "one"})
	if out := layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth()); !strings.Contains(out, "● Bash(echo one)\n  ⎿  one\n") {
		t.Fatalf("one call stays a normal row:\n%s", out)
	}
	// Parallel: b and c start before either ends.
	m = toolEv(m, "tool.start", "b", "echo two", nil)
	m = toolEv(m, "tool.start", "c", "sed -n 1,2p f", nil)
	m = toolEv(m, "tool.end", "b", "", map[string]any{"summary": "two"})
	m = toolEv(m, "tool.end", "c", "", map[string]any{"summary": "Error: Exit code 1", "is_error": true})
	out := layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth())
	if strings.Count(out, "(ctrl+o to expand)") != 1 || !strings.Contains(out, "● Ran 3 shell commands · 1 failed (ctrl+o to expand)\n  ⎿  Bash(sed -n 1,2p f)\n") || strings.Contains(out, "echo one") {
		t.Fatalf("three calls should be one row:\n%s", out)
	}
	// Text between calls ends the run.
	m.answer = "Now the docs."
	m = toolEv(m, "tool.start", "d", "cat README.md", nil)
	m = toolEv(m, "tool.end", "d", "", map[string]any{"summary": "# x"})
	out = layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth())
	if !strings.Contains(out, "Now the docs.") || !strings.Contains(out, "● Bash(cat README.md)\n  ⎿  # x\n") || strings.Count(out, "(ctrl+o to expand)") != 1 {
		t.Fatalf("a call after text starts a new run:\n%s", out)
	}
	// ctrl+o expands every group and folds them back.
	m = update(t, m, keyMsg("ctrl+o"))
	if out := layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth()); !strings.Contains(out, "● Bash(echo one)\n  ⎿  one\n● Bash(echo two)\n  ⎿  two\n● Bash(sed -n 1,2p f)\n  ⎿  Error: Exit code 1\n") {
		t.Fatalf("expanded:\n%s", out)
	}
	m = update(t, m, keyMsg("ctrl+o"))
	if !strings.Contains(layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth()), "(ctrl+o to expand)") {
		t.Fatal("second ctrl+o should fold them again")
	}
}

// TestCtrlOViewsNewerAgent: when an agent row is newer than the groups,
// ctrl+o keeps viewing that agent.
func TestCtrlOViewsNewerAgent(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m = toolEv(m, "tool.start", "a", "echo one", nil)
	m = toolEv(m, "tool.start", "b", "echo two", nil)
	if !m.ctrlOTools {
		t.Fatal("a group should take ctrl+o")
	}
	next, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "task", "tool_call_id": "t1", "arguments": map[string]any{"description": "look"}}})
	m = next.(model)
	if m.ctrlOTools {
		t.Fatal("a newer agent row should take ctrl+o back")
	}
}
