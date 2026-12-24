package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/teamtask"
)

// The shared list says who has a task and what it waits for, stays between
// turns while something is left, and ctrl+t hides it.
func TestTeamTasksOnScreen(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height, m.sessionID = 100, 30, "ses_1"
	show := func(status string) string {
		m = update(t, m, teamTasksMsg{session: "ses_1", tasks: []*teamtask.Task{
			{ID: "1", Subject: "Design\x1b[2J", Status: status, Owner: "ann"},
			{ID: "2", Subject: "Build", Status: status, BlockedBy: []string{"1"}},
		}})
		return m.View()
	}
	out := show(teamtask.InProgress)
	for _, want := range []string{"1. Design", "(ann)", "2. Build · waits for 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[2J") {
		t.Error("a task's text reached the terminal as it was")
	}
	ctrlT := tea.KeyMsg{Type: tea.KeyCtrlT}
	if m = update(t, m, ctrlT); strings.Contains(m.View(), "Build") {
		t.Error("ctrl+t did not hide the list")
	}
	if m = update(t, m, ctrlT); !strings.Contains(m.View(), "Build") {
		t.Error("ctrl+t did not bring it back")
	}
	m.todosPinned = false // by itself, not by ctrl+t
	if out = show(teamtask.Completed); strings.Contains(out, "Build") {
		t.Errorf("all is done, but the list stays:\n%s", out)
	}
	m = update(t, m, teamTasksMsg{session: "ses_2", tasks: []*teamtask.Task{{ID: "9", Subject: "Other", Status: teamtask.Pending}}})
	if strings.Contains(m.View(), "Other") {
		t.Error("another conversation's list is shown")
	}
}

// A conversation that is opened again shows a task's row as it was.
func TestTeamTaskRowOfAReopenedConversation(t *testing.T) {
	got := toolContentPreview(`{"ok":true,"task":{"id":"2","subject":"Test the parser","status":"in_progress","owner":"ann"}}`)
	if got != "2. Test the parser · in progress (ann)" {
		t.Errorf("%q", got)
	}
}
