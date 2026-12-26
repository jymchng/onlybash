package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// Esc on an empty prompt ends the loop that waits; with a draft it does not.
func TestEscEndsTheLoop(t *testing.T) {
	m := newModel(Options{Client: client.New("http://127.0.0.1:1")})
	m.sessionID = "ses_1"
	now := time.Now()
	m.setReminders(&reminderState{session: "ses_1", next: time.Date(now.Year(), now.Month(), now.Day(), 10, 21, 0, 0, time.Local), wake: "sch_1"})
	if got := m.nextReminder(); got != "loop 10:21" {
		t.Errorf("%q", got)
	}
	if line := footerStatusText(footerState{Next: "loop 10:21"}); !strings.Contains(line, " · loop 10:21 · ") {
		t.Errorf("%q", line)
	}
	m.input.SetValue("draft")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m = next.(model); m.reminders == nil {
		t.Fatal("ended with a draft in the prompt")
	}
	m.input.SetValue("")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m = next.(model); m.reminders != nil || cmd == nil {
		t.Error("Esc did not end the loop")
	}
	m.reminders = &reminderState{session: "ses_1", next: time.Now()}
	m.sessionID = "ses_2"
	if got := m.nextReminder(); got != "" {
		t.Errorf("another conversation's: %q", got)
	}
}

func TestEscEndsTheWatch(t *testing.T) {
	m := newModel(Options{Client: client.New("http://127.0.0.1:1")})
	m.sessionID = "ses_1"
	m.setReminders(&reminderState{session: "ses_1", next: time.Now(), wake: "sch_1", watch: true})
	if got := m.nextReminder(); !strings.HasPrefix(got, "watch ") {
		t.Errorf("%q", got)
	}
	m.loopEnded(loopEndedMsg{watch: true})
	if got := m.history[len(m.history)-1]; !strings.Contains(got, "Stopped watching") {
		t.Errorf("%q", got)
	}
}
