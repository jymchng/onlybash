package tui

import (
	"strings"
	"testing"
)

// The first page of /help answers what somebody new asks (card #510).
func TestHelpAnswersTheFirstQuestions(t *testing.T) {
	for _, width := range []int{100, 60} {
		m := newModel(plainOpts())
		m.width, m.height = width, 30
		m = update(t, m, keyMsg("/help"), keyMsg("enter"), keyMsg("enter"))
		out := stripANSI(m.View())
		keys := strings.Index(out, "Shortcuts")
		for _, want := range []string{"esc esc or /rewind", "/usage", "onlybash --continue", "Stop what runs"} {
			if i := strings.Index(out, want); i < 0 || i > keys {
				t.Errorf("%d columns: %q is not before the shortcuts:\n%s", width, want, out)
			}
		}
	}
}

// In a low or narrow window the page begins at its top, and down shows the rest.
func TestHelpScrolls(t *testing.T) {
	for _, size := range [][2]int{{100, 20}, {60, 30}, {60, 20}} {
		m := newModel(plainOpts())
		m.width, m.height = size[0], size[1]
		m = update(t, m, keyMsg("/help"), keyMsg("enter"), keyMsg("enter"))
		out := stripANSI(m.View())
		if rows := strings.Count(out, "\n") + 1; rows > size[1] || !strings.Contains(out, "Custom commands") || !strings.Contains(out, " more") {
			t.Errorf("%v: %d rows, or without its top:\n%s", size, rows, out)
		}
		for range 40 {
			m = update(t, m, keyMsg("down"))
		}
		if out = stripANSI(m.View()); !strings.Contains(out, "send after the turn") || !strings.Contains(out, "Custom commands") {
			t.Errorf("%v: the end is not reached:\n%s", size, out)
		}
		if m = update(t, m, keyMsg("up")); !strings.Contains(stripANSI(m.View()), "↓ 1 more") {
			t.Errorf("%v: up does not go back by one row:\n%s", size, stripANSI(m.View()))
		}
	}
}
