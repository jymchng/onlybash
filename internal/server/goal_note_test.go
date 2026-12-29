package server

import (
	"strings"
	"testing"
)

// A note about the goal list is in the conversation after a "no": the next turn
// reads it, and it starts none.
func TestDeclinedKeepsGoalNote(t *testing.T) {
	w, sid, meta := declinedHarness(t)
	later := w.sayNo(sid, meta, func(string) {
		if !w.srv.shells.PostUserMessage(sid, goalNote("[goal-flow] The person changed the goal list")) {
			t.Fatal("the turn refused the note")
		}
	})
	if len(later) != 0 {
		t.Fatalf("a note started a turn: %+v", later)
	}
	id := w.mustSubmit(sid, "go on", meta)
	if got := waitTask(t, w.srv, id); !strings.Contains(got.Result, "changed the goal list") {
		t.Fatalf("the next turn does not know of the change: %q", got.Result)
	}
}
