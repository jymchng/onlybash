package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #487: ctrl+x d takes the note about a blocked command away, shows the
// one before it from the same turn, and allows nothing.
func TestDismissABlockedNote(t *testing.T) {
	at := func(id, detail string, age time.Duration, ok bool) core.AutoBlock {
		b := block(id, detail, ok)
		b.At = time.Now().Add(-age)
		return b
	}
	for _, width := range []int{100, 60} {
		m, srv := blockModel(t, at("5", "rm -rf new", time.Second, true), at("4", "rm -rf new", 2*time.Second, true), at("3", "curl x", 3*time.Second, false),
			at("2", "rm -rf first", 4*time.Second, true), at("1", "rm -rf old", 2*time.Hour, true))
		m.width = width
		m.startTurn()
		m.started, m.running = time.Now().Add(-time.Hour), false
		m = update(t, m, m.loadAutoBlocks(true)())
		view := func() string { return stripANSI(m.View()) }
		if v := view(); !strings.Contains(v, "rm -rf new") || !strings.Contains(v, "ctrl+x d to dismiss") || !strings.Contains(v, "ctrl+x y to always allow it in this session") {
			t.Fatalf("%d columns:\n%s", width, v)
		}
		dismiss := func() {
			m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
			m = update(t, m, keyMsg("d"))
		}
		if dismiss(); !strings.Contains(view(), "rm -rf first") || strings.Contains(view(), "rm -rf new") {
			t.Fatalf("not the one before it:\n%s", view())
		}
		if dismiss(); m.stopped != nil || strings.Contains(view(), "Blocked by auto mode") {
			t.Fatalf("still there:\n%s", view())
		}
		if len(srv.sent("approve")) != 0 || m.running || m.input.Value() != "" {
			t.Fatalf("it did more: %q", m.input.Value())
		}
	}
	m := newModel(plainOpts())
	if g := m.shortcutGuide(200); !strings.Contains(g, "ctrl+x d to dismiss") {
		t.Errorf("not in ?:\n%s", g)
	}
	if k, _ := dialogKey("PermissionPrompt", "permissionPrompt:dismissBlocked"); k != "ctrl+x d" {
		t.Error("it cannot be bound")
	}
}
