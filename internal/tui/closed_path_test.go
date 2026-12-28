package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #467: a path of sandbox.filesystem.ask that a command met is offered
// after the turn, with the reason that the person's own settings give.
func TestOfferClosedPath(t *testing.T) {
	for _, c := range []struct {
		key    string
		once   bool
		posted string
		said   string
	}{
		{"o", false, `"always":false`, "may use /home/me/Notes in this session"},
		{"y", false, `"always":true`, "may always use /home/me/Notes · /permissions has the rule"},
		{"o", true, `"always":false`, "may use /home/me/Notes in this session"},
		{"y", true, "", ""},
	} {
		b := block("blk_p", "/home/me/Notes", true)
		b.Tool, b.Why, b.Write, b.Once = toolPath, "Private\x1b[2J notes", c.once, c.once
		m, srv := blockModel(t, b)
		m.startTurn()
		m.started = time.Now().Add(-time.Hour)
		m.taskID = "tsk_1"
		m = update(t, m, eventMsg{ev: &core.Event{Type: core.EventPathClosed, Data: map[string]any{"path": "/home/me/Notes"}}})
		if !m.turnBlocked || m.stopped != nil {
			t.Fatal("asked before the turn ended")
		}
		m = update(t, m, resultMsg{res: &client.TaskResult{Output: "I may not read it."}})
		m = update(t, m, m.loadAutoBlocks(true)())
		v := stripANSI(m.View())
		if !strings.Contains(v, "The settings close this path to commands") || !strings.Contains(v, "Private") || strings.Contains(v, "\x1b") ||
			strings.Contains(v, "that write") != c.once || strings.Contains(v, "ctrl+x y") == c.once {
			t.Fatalf("once %t:\n%s", c.once, v)
		}
		m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
		m, msg := pressCmd(t, m, keyMsg(c.key))
		got := srv.sent("approve")
		if c.posted == "" {
			if len(got) != 0 {
				t.Errorf("a yes that is saved was sent: %v", got)
			}
			continue
		}
		if len(got) != 1 || !strings.Contains(got[0], c.posted) {
			t.Fatalf("%s sent %v", c.key, got)
		}
		m = update(t, m, msg)
		if h := stripANSI(strings.Join(m.history, "")); !m.running || !strings.Contains(h, c.said) || !strings.Contains(h, "Run again what needs it.") || strings.Contains(h, "auto mode") {
			t.Errorf("after it:\n%s", h)
		}
	}
}
