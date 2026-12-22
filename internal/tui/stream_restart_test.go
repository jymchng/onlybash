package tui

import (
	"io"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// PRD-005: model.restart (a broken stream sent again) drops the text
// streamed so far, so the retried answer is not shown twice.
func TestModelRestartDropsStreamedText(t *testing.T) {
	m := newModel(plainOpts())
	m.startTurn()
	for _, ev := range []*core.Event{
		{Type: "model.delta", Data: map[string]any{"text": "half an ans", "turn": 1.0}},
		{Type: "model.restart", Data: map[string]any{"turn": 1.0}},
		{Type: "model.delta", Data: map[string]any{"text": "the answer", "turn": 1.0}},
	} {
		mm, _ := m.handleEvent(ev)
		m = mm.(model)
	}
	if m.answer != "the answer" {
		t.Fatalf("answer %q", m.answer)
	}
}

// S28-7: a streamEndMsg while running starts a reconnect instead of ending
// the turn; a successful reopen replaces the notice.
func TestStreamEndStartsReconnectWhileRunning(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m.taskID = "tsk_1"
	m.streamSeq = 4

	mm, cmd := m.Update(streamEndMsg{taskID: "tsk_1", err: io.EOF})
	m = mm.(model)
	if !m.running {
		t.Fatal("a dropped stream finished the turn")
	}
	if m.reconnects != 1 || cmd == nil {
		t.Fatalf("reconnects %d, reconnect cmd %v", m.reconnects, cmd)
	}
	if !strings.Contains(strings.Join(m.history, ""), "Reconnecting…") {
		t.Fatalf("no reconnect notice in %q", m.history)
	}

	m = update(t, m, streamOpenedMsg{stream: fakeStream(), cancel: func() {}})
	if m.reconnects != 0 {
		t.Fatalf("attempts not reset after reopen: %d", m.reconnects)
	}
	if strings.Contains(strings.Join(m.history, ""), "Reconnecting…") {
		t.Fatalf("notice not replaced after reopen: %q", m.history)
	}
}

// S28-7: a terminal event still finishes the turn.
func TestTerminalEventFinishesTurn(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m.taskID = "tsk_1"

	m = update(t, m, eventMsg{ev: &core.Event{TaskID: "tsk_1", Type: "task.completed", Data: map[string]any{"output": "done"}}})
	m = update(t, m, resultMsg{res: &client.TaskResult{Output: "done"}})
	if m.running {
		t.Fatal("a terminal event did not finish the turn")
	}
}

// A resumed stream does not render an event the TUI already showed.
func TestReplayedEventAfterReconnectIsIgnored(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.running = true
	m.taskID = "tsk_1"
	m = update(t, m, eventMsg{ev: &core.Event{TaskID: "tsk_1", Seq: 3, Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "ls"}}})
	before := m.tools
	m = update(t, m, eventMsg{ev: &core.Event{TaskID: "tsk_1", Seq: 3, Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "ls"}}})
	if m.tools != before || m.streamSeq != 3 {
		t.Fatalf("duplicate rendered: tools %d -> %d, seq %d", before, m.tools, m.streamSeq)
	}
}

// PRD-055: a run whose earlier replies have no reasoning says so in one dim
// line.
func TestReasoningOffLine(t *testing.T) {
	m := newModel(plainOpts())
	m.startTurn()
	for n, want := range map[float64]string{1: "1 earlier reply has no reasoning", 3: "3 earlier replies have no reasoning"} {
		before := len(m.history)
		mm, _ := m.handleEvent(&core.Event{Type: "model.reasoning_off", Data: map[string]any{"turn": 1.0, "missing": n}})
		m = mm.(model)
		if got := stripANSI(strings.Join(m.history[before:], "")); strings.Count(got, "\n") != 1 || !strings.Contains(got, want) {
			t.Fatalf("line %q", got)
		}
	}
}
