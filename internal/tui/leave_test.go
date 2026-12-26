package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func quits(cmd tea.Cmd) bool { return cmd != nil && fmt.Sprint(cmd()) == fmt.Sprint(tea.Quit()) }

func TestCtrlDTwiceLeaves(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	press := func() (cmd tea.Cmd) {
		var next tea.Model
		next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
		m = next.(model)
		return cmd
	}
	start := time.Now()
	first := press()
	if !strings.Contains(m.View(), "ctrl+d again to exit") {
		t.Fatalf("the first ctrl+d says nothing:\n%s", m.View())
	}
	first() // the hint goes away by itself
	if took := time.Since(start); took < 700*time.Millisecond || took > 1700*time.Millisecond {
		t.Errorf("the hint stays %s, not 800 ms", took)
	}
	m.exitArmed = m.exitArmed.Add(-900 * time.Millisecond)
	if again := press(); strings.Contains(m.View(), "ctrl+c") || !strings.Contains(m.View(), "ctrl+d again to exit") {
		t.Fatalf("900 ms later it is a first press again: %v\n%s", again, m.View())
	}
	if !quits(press()) {
		t.Fatal("the second ctrl+d does not leave")
	}
	// Another key's hint is no first press of this one.
	m = newModel(plainOpts())
	m.width, m.height = 100, 30
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	press()
	if !strings.Contains(m.View(), "ctrl+d again to exit") {
		t.Fatalf("ctrl+c, then ctrl+d:\n%s", m.View())
	}
}

func leavingModel(t *testing.T) (model, *[]string) {
	t.Helper()
	var asked []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(ts.Close)
	o := plainOpts()
	o.Client = client.New(ts.URL)
	m := newModel(o)
	m.width, m.height, m.sessionID, m.used = 100, 40, "ses_a", true
	return m, &asked
}

func exit(m *model) tea.Cmd { return m.execCommandArgs("/exit", "") }

func TestExitNamesWhatStops(t *testing.T) {
	m, asked := leavingModel(t)
	m.shells = []client.Shell{
		{ID: "sh_1", Command: "npm run dev", Background: true, State: "running"},
		{ID: "wf_1", Command: "audit", Background: true, State: "running", Workflow: &client.WorkflowRun{Name: "audit\x1b[31m"}},
	}
	for _, id := range []string{"own", "of-the-workflow"} { // that one stops with it
		m.subagents = append(m.subagents, subagentEntry{TaskID: id, Background: true, State: core.TaskRunning, Script: id != "own"})
	}
	m.reminders = &reminderState{session: "ses_a", next: time.Now().Add(time.Hour), at: "10:21", wake: "sch_1"}
	m.running, m.queued = true, []string{"/compact", "!make"}
	if cmd := exit(&m); quits(cmd) {
		t.Fatal("/exit leaves without a word although a workflow stops")
	}
	view := regexp.MustCompile(` +\n`).ReplaceAllString(m.View(), "\n")
	for _, want := range []string{"workflow audit", "2 queued messages", "in the background: the turn, 1 shell, 1 agent\n", "Stay", "Leave", "loop 10:21 waits", "Move to the background and leave · workflows and reminders go on"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in\n%s", want, view)
		}
	}
	if strings.Contains(view, "\x1b[31m") {
		t.Error("the workflow's name is not made printable")
	}
	if m.canDrainQueue() {
		t.Error("the queue goes on behind the question")
	}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	stay := update(t, m, enter) // the marked row
	if strings.Contains(stay.View(), "Move to the background") || len(stay.queued) != 2 {
		t.Fatalf("not back in the conversation:\n%s", stay.View())
	}
	down := tea.KeyMsg{Type: tea.KeyDown}
	next, cmd := update(t, m, down).Update(enter)
	if !quits(cmd) {
		t.Errorf("Leave does not leave:\n%s", next.(model).View())
	}
	if len(*asked) != 0 {
		t.Errorf("asked the server %v", *asked)
	}
	_, cmd = update(t, update(t, m, down), down).Update(enter)
	if cmd == nil {
		t.Fatal("nothing for the background")
	}
	if msg, ok := cmd().(backgroundedMsg); !ok || msg.sessionID != "ses_a" || len(*asked) != 1 {
		t.Errorf("to the background: %v, asked %v", msg, *asked)
	}
}

func TestExitDoesNotAskWhenNothingStops(t *testing.T) {
	m, _ := leavingModel(t)
	m.running = true
	m.shells = []client.Shell{{ID: "sh_1", Command: "npm run dev", Background: true, State: "running"}, {ID: "sh_2", Command: "tail", Background: true, State: "running", Monitor: "logs"}}
	if !quits(exit(&m)) {
		t.Fatalf("asked about work that goes on:\n%s", m.View())
	}
	// In the background already: its workflow goes on, too.
	m.shells = []client.Shell{{ID: "wf_1", Background: true, State: "running", Workflow: &client.WorkflowRun{Name: "audit"}}}
	m.opts.Attached = true
	if !quits(exit(&m)) {
		t.Fatalf("asked in an attached session:\n%s", m.View())
	}
}
