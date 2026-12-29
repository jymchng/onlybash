package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// doOnce runs commands and drops what they say.
func doOnce(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			doOnce(c)
		}
	}
}

// /plan leaves the permission mode alone where the plan has room beside the
// conversation, and turns on plan mode where it has none.
func TestPlanCommandAndTheMode(t *testing.T) {
	for _, width := range []int{140, 60} {
		m, sent := lastPlanIn(t, width)
		m.opts.Permission, m.lastPlan = core.PermAcceptEdits, ""
		m, cmd := sendLine(t, m, "/plan mend the parser")
		doOnce(cmd)
		wide := width == 140
		if wide != (m.opts.Permission == core.PermAcceptEdits) || !m.running {
			t.Errorf("%d: mode %s, running %v", width, m.opts.Permission, m.running)
		}
		body := asText(sent("tasks"))
		if strings.Contains(body, `"plan_asked":"true"`) != wide || strings.Contains(body, `"plan_beside":"true"`) != wide {
			t.Errorf("%d: sent %s", width, body)
		}
	}
	// Without a prompt it is for the next one, and only for that.
	m, sent := lastPlanIn(t, 140)
	m, _ = sendLine(t, m, "/plan")
	if v := stripANSI(strings.Join(m.history, "")); m.running || !strings.Contains(v, "Your next prompt gets a plan first") {
		t.Fatalf("running %v: %s", m.running, v)
	}
	for _, line := range []string{"mend it", "and now that"} {
		var cmd tea.Cmd
		m, cmd = sendLine(t, m, line)
		doOnce(cmd)
		m.running = false
	}
	tasks := sent("tasks")
	if len(tasks) != 2 || !strings.Contains(asText(tasks[0]), "plan_asked") || strings.Contains(asText(tasks[1]), "plan_asked") {
		t.Errorf("sent %s", asText(tasks))
	}
}
