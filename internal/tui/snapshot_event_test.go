package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestSnapshotEventsAreShown(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	for _, c := range []struct {
		ev   core.Event
		want string
	}{
		{core.Event{Type: "snapshot.waiting", Data: map[string]any{"when": "before"}}, "Saving the project's files for /rewind"},
		{core.Event{Type: "snapshot.failed", Data: map[string]any{"reason": "disk full"}}, "/rewind cannot put this turn's files back: disk full"},
	} {
		before := len(m.history)
		next, _ := m.handleEvent(&c.ev)
		m = next.(model)
		if got := stripANSI(strings.Join(m.history[before:], "")); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.ev.Type, got)
		}
	}
}
