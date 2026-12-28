package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// hugeAnswers are answers of the size that a model writes by mistake.
var hugeAnswers = map[string]func() string{
	"lines=100000": func() string {
		var b strings.Builder
		for i := range 100_000 {
			fmt.Fprintf(&b, "Line %d of a `long` answer with **some** words.\n", i)
		}
		return b.String()
	},
	"line=10MB": func() string { return strings.Repeat("abcdefghi ", 1<<20) },
}

// BenchmarkHugeAnswer is what one message costs in a conversation with such
// an answer: a new size of the window, and a key after it.
func BenchmarkHugeAnswer(b *testing.B) {
	for name, text := range hugeAnswers {
		o := styledOpts()
		m := newModel(o)
		m = sized(m, tea.WindowSizeMsg{Width: 120, Height: 40})
		m.history = append(m.history, RenderAssistant(&o, text(), flowWidth))
		_ = m.View()
		b.Run(name+"/resize", func(b *testing.B) {
			b.ReportAllocs()
			for i := range b.N {
				m = sized(m, tea.WindowSizeMsg{Width: 60 + 4*(i%20), Height: 30})
				_ = m.View()
			}
		})
		b.Run(name+"/key", func(b *testing.B) {
			for range b.N {
				m = keyOf(m, tea.KeyF1)
				_ = m.View()
			}
		})
	}
}

func sized(m model, msg tea.WindowSizeMsg) model {
	next, _ := m.Update(msg)
	return next.(model)
}
