package tui

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A run of -p that is stopped while it waits for background work leaves the
// answer it has given, and none that it has only begun.
func TestGivenAnswer(t *testing.T) {
	delta := func(turn float64, text string) *core.Event {
		return &core.Event{Type: "model.delta", Data: map[string]any{"turn": turn, "text": text}}
	}
	is := func(typ string) *core.Event { return &core.Event{Type: typ, Data: map[string]any{}} }
	ended, stop := context.WithCancel(context.Background())
	stop()
	for name, c := range map[string]struct {
		events []*core.Event
		want   string
	}{
		"given, and waiting": {[]*core.Event{delta(1, "Let me look."), is("tool.start"), is("tool.end"), delta(2, "Sent "), is("model.restart"), delta(2, "Started "), delta(2, "it.\n"), is("run.waiting")}, "Started it."},
		"not waiting":        {[]*core.Event{delta(1, "Half of")}, ""},
		"the next one began": {[]*core.Event{delta(1, "One."), is("run.waiting"), delta(2, "Tw")}, ""},
		"the second":         {[]*core.Event{delta(1, "One."), is("run.waiting"), delta(2, "Two."), is("run.waiting")}, "Two."},
	} {
		var g givenAnswer
		for _, ev := range c.events {
			g.see(ev)
		}
		if got := g.left(ended); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
		if got := g.left(context.Background()); got != "" {
			t.Errorf("%s: %q though nobody stopped it", name, got)
		}
	}
}
