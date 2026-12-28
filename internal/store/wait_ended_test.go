package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A caller whose time is over hears that, from both ways to read events.
func TestWaitEventsWithoutTimeLeft(t *testing.T) {
	m := NewMemory()
	if err := m.AppendEvent(t.Context(), &core.Event{TaskID: "tsk_1", Type: "x"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.WaitEvents(ctx, "tsk_1", 0, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("WaitEvents: %v", err)
	}
	if _, err := m.ListEvents(ctx, "tsk_1", 0, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("ListEvents: %v", err)
	}
}
