package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The end of a start warning says what to do, so no width may cut it off.
func TestStartWarningIsWrapped(t *testing.T) {
	first := "The running daemon does not have this terminal's HTTPS_PROXY, and it is the daemon that makes the requests. To give it these: onlybash restart"
	m := newModel(Options{Plain: true, Warning: first + "\n\n⚠ A second one"})
	for _, w := range []int{100, 60, 120} {
		m = update(t, m, tea.WindowSizeMsg{Width: w, Height: 40})
		view := stripANSI(m.View())
		if got := strings.Join(strings.Fields(view), " "); !strings.Contains(got, first) || strings.Contains(view, "\x00") {
			t.Errorf("%d columns: %s", w, view)
		}
		for _, l := range strings.Split(view, "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("%d columns: too long: %q", w, l)
			}
		}
		if !strings.Contains(view, "\n⚠ A second one") {
			t.Errorf("%d columns: the second warning: %s", w, view)
		}
	}
}
