package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func displayed(turn float64, text string, shown ...string) *core.Event {
	data := map[string]any{"text": text, "turn": turn}
	if len(shown) > 0 {
		data["display"] = shown[0]
	}
	return &core.Event{Type: "model.delta", Data: data}
}

// Card #512: what a MessageDisplay hook made of the answer stays on the screen
// when the turn ends, and /copy has the text itself. The verbose view shows that.
func TestMessageDisplayOnTheScreen(t *testing.T) {
	for name, c := range map[string]struct {
		verbose bool
		events  []*core.Event
		want    string
	}{
		"changed":     {events: []*core.Event{displayed(1, "**a**\n", "a\n"), displayed(1, "b")}, want: "a\nb"},
		"verbose":     {verbose: true, events: []*core.Event{displayed(1, "**a**\n", "a\n"), displayed(1, "b")}, want: "**a**\nb"},
		"hidden":      {events: []*core.Event{displayed(1, "**a**\n", ""), displayed(1, "b", "")}, want: ""},
		"tried again": {events: []*core.Event{displayed(1, "x\n", ""), {Type: "model.restart"}, displayed(1, "**a**\nb")}, want: "**a**\nb"},
	} {
		m := newModel(plainOpts())
		m.running, m.expandTools = true, c.verbose
		for _, ev := range c.events {
			m.handleEvent(ev)
		}
		if m.answer != c.want {
			t.Errorf("%s: while it streams %q", name, m.answer)
		}
		m.finishTurn(nil, &client.TaskResult{Output: "**a**\nb"}, nil)
		got := strings.Join(m.history, "")
		for _, line := range []string{"**a**", "a\n", "b"} {
			if line = strings.TrimSpace(line); strings.Contains(c.want, line) != strings.Contains(got, line) && !(c.want == "" && line != "**a**") {
				t.Errorf("%s: %q, want %q", name, got, c.want)
			}
		}
		if len(m.answers) != 1 || m.answers[0] != "**a**\nb" {
			t.Errorf("%s: to copy %q", name, m.answers)
		}
	}
}

// With -p what is printed is what the hook made of the last answer.
func TestMessageDisplayInPrint(t *testing.T) {
	var g givenAnswer
	if got := g.shown("out"); got != "out" {
		t.Error(got)
	}
	g.see(displayed(1, "first", "FIRST"))
	g.see(&core.Event{Type: "tool.start"})
	g.see(displayed(2, "last"))
	if got := g.shown("last"); got != "last" {
		t.Error(got)
	}
	g.see(displayed(3, "**x**\n", "x\n"))
	if got := g.shown("**x**"); got != "x" {
		t.Error(got)
	}
}
