package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// agentStartWait is how long an agent whose start was reported may take to
// appear: with many at once their worktrees are made one after another.
const agentStartWait = 10 * time.Minute

// agentsStarting reports whether background agents of a turn are not in the
// panel yet. A turn that starts them often ends before they begin, and nothing
// on its stream says so any more: the panel stayed empty while they worked.
func agentsStarting(m *model, now time.Time) bool {
	due := map[string]int{}
	waiting := false
	for _, r := range m.agentRows {
		if r.Background && r.Ended {
			due[r.Turn]++
			waiting = waiting || r.ChildTaskID == "" && now.Sub(r.Started) < agentStartWait
		}
	}
	if !waiting {
		return false
	}
	for _, e := range m.subagents {
		due[e.ParentTaskID]--
	}
	for _, n := range due {
		if n > 0 {
			return true
		}
	}
	return false
}

// loadAgain fetches the agents once more if something changed while the last
// snapshot was on its way.
func loadAgain(m *model) tea.Cmd {
	if !m.loadLate {
		return nil
	}
	m.loadLate = false
	return m.loadSubagents()
}

// agentWarnings shows what the start of an agent warns of: a field of its file
// that does not count, or that it has no worktree of its own. Of several agents
// with the same warning the first says it.
func agentWarnings(m *model, ev *core.Event) {
	name, _ := ev.Data["agent_name"].(string)
	for _, w := range anyStrings(ev.Data["warnings"]) {
		if m.toldOnce[w] {
			continue
		}
		if m.toldOnce == nil {
			m.toldOnce = map[string]bool{}
		}
		m.toldOnce[w] = true
		m.addNotice(m.styles.yellow.Render("⚠") + " " + plainLine(name+": "+w) + "\n\n")
	}
}
