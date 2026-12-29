package tui

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// givenAnswer is the answer of a print-mode run that waits for background
// work. Whoever stops the run then still gets it.
type givenAnswer struct {
	text   strings.Builder
	turn   float64
	answer string
	other  bool // a MessageDisplay hook changed text
}

// shown is what to print of the turn's output: that, or what a hook made of it.
func (g *givenAnswer) shown(output string) string {
	if g.other {
		return strings.TrimRight(g.text.String(), "\n")
	}
	return output
}

func (g *givenAnswer) see(ev *core.Event) {
	switch ev.Type {
	case "model.delta":
		if turn, _ := ev.Data["turn"].(float64); turn != g.turn || g.answer != "" {
			g.text.Reset()
			g.turn, g.answer, g.other = turn, "", false
		}
		s, other := ShownDelta(ev)
		g.text.WriteString(s)
		g.other = g.other || other
	case "model.restart", "tool.start":
		g.text.Reset()
		g.other = false
	case "run.waiting":
		g.answer = strings.TrimRight(g.text.String(), "\n")
	}
}

// left is that answer once ctx has ended, "" when there is none.
func (g *givenAnswer) left(ctx context.Context) string {
	if ctx.Err() == nil {
		return ""
	}
	return g.answer
}
