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
