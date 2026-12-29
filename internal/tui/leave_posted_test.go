package tui

import (
	"strings"
	"testing"
)

// A terminal that leaves tells the daemon that it will not send again what the
// running turn has not read.
func TestLeavingHandsOverPostedMessages(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.posted = []postedMsg{{id: "m1", text: "one"}, {id: "m2", text: "two"}}
	leavePostedOnExit(t.Context(), &r.m, false)
	if got := r.sent("/messages/leave"); len(got) != 1 || !strings.HasPrefix(got[0], "POST /v1/sessions/ses_1/messages/leave?id=m1&id=m2") {
		t.Fatalf("sent %q", got)
	}
	r.m.running = false // the next turn has them
	leavePostedOnExit(t.Context(), &r.m, false)
	if got := r.sent("/messages/leave"); len(got) != 1 {
		t.Fatalf("sent %q", got)
	}
}
