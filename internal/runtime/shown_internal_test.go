package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// The row of a background agent says how it ended, as the live one does.
func TestShownAgentRow(t *testing.T) {
	for want, err := range map[string]error{
		`Agent "count" finished completed`:  nil,
		`Agent "count" failed failed`:       errors.New("boom"),
		`Agent "count" was stopped stopped`: fmt.Errorf("child: %w", ErrCancelled),
	} {
		if n := agentRow("count", "ag", err); n.Text+" "+n.State != want {
			t.Errorf("%q, want %q", n.Text+" "+n.State, want)
		}
	}
	if n := agentRow("", "ag", context.Canceled); n.Text != `Agent "ag" was stopped` {
		t.Error(n.Text)
	}
}

// The model read "failed: context canceled" of an agent that the person
// stopped, and took it for a fault to repair.
func TestStoppedAgentNotice(t *testing.T) {
	err := fmt.Errorf("%w\n\n%s", context.Canceled, "The subagent left 1 changed file(s).")
	if got, want := agentNotice("count", "ag", "", err), "Background agent \"count\" (ag) was stopped before it was done, so there is no answer.\n\nThe subagent left 1 changed file(s)."; got != want {
		t.Errorf("%q", got)
	}
	if got := agentNotice("count", "ag", "", errors.New("boom")); got != `Background agent "count" (ag) failed: boom` {
		t.Errorf("%q", got)
	}
}
