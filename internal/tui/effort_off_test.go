package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// The notice that an effort was refused is wrapped, not cut: its end says
// what to do (card #321).
func TestEffortOffNotice(t *testing.T) {
	for _, width := range []int{100, 60} {
		m := newModel(plainOpts())
		m.width = width
		before := len(m.history)
		mm, _ := m.handleEvent(&core.Event{Type: "model.effort_off", Data: map[string]any{"provider": "gw", "model": "m1", "effort": "low"}})
		out, folded := mm.(model).expandErrors(strings.Join(mm.(model).history[before:], ""))
		got := stripANSI(out)
		for _, line := range strings.Split(got, "\n") {
			if len([]rune(line)) > width {
				t.Errorf("%d columns: %q", width, line)
			}
		}
		flat := strings.Join(strings.Fields(got), " ")
		if folded || !strings.HasPrefix(got, "⚠ gw takes no effort level for m1") || !strings.Contains(flat, "effort low") || !strings.Contains(flat, "providers.gw.reasoning.efforts '[]'") {
			t.Errorf("%d columns: %q", width, got)
		}
	}
}
