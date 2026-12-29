package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/importing"
)

// offerImport names /import below /init when Claude Code, Codex or Gemini CLI has something
// that was not brought over yet, as Claude Code does.
func (m *model) offerImport() {
	if m.opts.RemoteServer {
		return // their files are on the other computer
	}
	place := importing.Here(projectDir(&m.opts))
	for _, from := range [][2]string{{"claude", "Claude Code"}, {"codex", "OpenAI Codex"}, {"gemini", "Gemini CLI"}} {
		n := 0
		for _, it := range importing.Scan(place, from[0]).Items {
			if importing.New(it) {
				n++
			}
		}
		if n == 0 {
			continue
		}
		m.history = append(m.history, m.styles.dim.Render(ansi.Wrap("  ⎿  "+i18n.N(n, "%d thing set up for %s can come along: /import %s", "%d things set up for %s can come along: /import %s", from[1], from[0]), flowWidth, ""))+"\n\n")
	}
}
