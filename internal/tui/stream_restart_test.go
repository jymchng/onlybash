package tui

import (
	"testing"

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
