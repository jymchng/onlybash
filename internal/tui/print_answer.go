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
}

func (g *givenAnswer) see(ev *core.Event) {
	switch ev.Type {
	case "model.delta":
		if turn, _ := ev.Data["turn"].(float64); turn != g.turn || g.answer != "" {
			g.text.Reset()
			g.turn, g.answer = turn, ""
		}
		s, _ := ev.Data["text"].(string)
		g.text.WriteString(s)
	case "model.restart", "tool.start":
		g.text.Reset()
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
