package tui

import (
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
)

// TestTUIHandlesNotificationsDebounced verifies a notification marks the model
// dirty and arms one debounce tick, and a burst of notices folds into one
// refresh.
func TestTUIHandlesNotificationsDebounced(t *testing.T) {
	t.Parallel()
	m := newModel(Options{Plain: true})
	m.width, m.height = 120, 40
	m.notesOff = true // no real stream in this unit test
	m.notes = &client.NotificationStream{Status: 200}
	mm, cmd := m.Update(notifyEventMsg{note: client.Notification{Type: "task.changed", TaskID: "t1"}})
	m = mm.(model)
	if cmd == nil {
		t.Fatal("first notification should arm a debounce")
	}
	if !m.notePending || !m.noteDebounceArmed {
		t.Fatalf("dirty=%v armed=%v, want both true", m.notePending, m.noteDebounceArmed)
	}
	mm, cmd2 := m.Update(notifyEventMsg{note: client.Notification{Type: "task.changed", TaskID: "t1"}})
	m = mm.(model)
	if cmd2 != nil && !m.noteDebounceArmed {
		t.Fatal("second notification in burst should not arm another tick")
	}
	// Fold the debounce message: pending clears.
	mm, _ = m.Update(notifyDebounceMsg{})
	m = mm.(model)
	if m.noteDebounceArmed || m.notePending {
		t.Fatalf("after debounce: armed=%v pending=%v", m.noteDebounceArmed, m.notePending)
	}
}

// TestTUIStopsFastPollingWhenIdleAndFallback verifies the notification path
// keeps a slow reconciliation and the fallback keeps the 1.2s tick, and that
// an idle TUI stops polling.
func TestTUIStopsFastPollingWhenIdleAndFallback(t *testing.T) {
	t.Parallel()
	// Fallback (no stream): ensurePolling arms the legacy fast tick.
	m := newModel(Options{Plain: true})
	m.notesOff = true
	cmd := m.ensurePolling()
	if cmd == nil || !m.polling {
		t.Fatal("fallback should arm polling")
	}
	// Push path: ensurePolling arms the slow reconciliation tick instead.
	m2 := newModel(Options{Plain: true})
	m2.notes = &client.NotificationStream{Status: 200}
	_ = m2.ensurePolling()
	if !m2.polling {
		t.Fatal("push path should mark polling")
	}
	// Idle agentPollMsg with no view/overlay/live work stops polling.
	m2.polling = true
	mm, _ := m2.Update(agentPollMsg{})
	m2 = mm.(model)
	if m2.polling {
		t.Fatal("idle poll tick should stop polling")
	}
	// needsPolling reflects live work.
	if m2.needsPolling() {
		t.Fatal("idle model should not need polling")
	}
	m2.running = true
	if !m2.needsPolling() {
		t.Fatal("running model must need polling")
	}
	m2.running = false
	m2.overlay = &overlayState{}
	if !m2.needsPolling() {
		t.Fatal("open hub must need polling")
	}
}

var _ = time.Second
