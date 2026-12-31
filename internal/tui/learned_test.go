package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	llm "github.com/jymchng/onlybash/internal/model"
)

// Each thing that was learned from a refusal is a line in the conversation.
func TestLearnedIsShown(t *testing.T) {
	for kind, want := range map[string]string{
		llm.LessonOutput: "gw says that m-1 writes at most 64.0k tokens in one reply", llm.LessonCredit: "Your credit at gw is enough for 64.0k tokens",
		llm.LessonImages: "gw says that m-1 takes no pictures", llm.LessonTemperature: "gw takes no temperature for m-1", llm.LessonNoLimit: "gw takes no output limit for m-1", llm.LessonAPI: "gw wants another API for m-1 (responses)",
	} {
		ev := core.Event{Type: "model.learned", Data: map[string]any{"kind": kind, "provider": "gw", "model": "m-1", "limit": 64000.0, "api": "responses", "until": "2026-12-29T12:00:00Z"}}
		if got := stripANSI(RenderEvent(&Options{}, &ev)); !strings.Contains(got, "⚠ "+want) {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
		m := newModel(plainOpts())
		m.width, m.height = 60, 30
		n := len(m.history)
		m.handleEvent(&ev)
		out, _ := m.expandErrors(strings.Join(m.history[n:], ""))
		if got := strings.Join(strings.Fields(stripANSI(out)), " "); !strings.Contains(got, want) {
			t.Errorf("%s: the conversation has %q", kind, got)
		}
	}
}
