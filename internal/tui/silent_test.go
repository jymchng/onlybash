package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #459: the working line says that the provider sends nothing, counts
// down, and is itself again when data comes.
func TestSilentProviderLine(t *testing.T) {
	waiting := func(again, local bool) *core.Event {
		return &core.Event{Type: "model.waiting", Data: map[string]any{"silent_ms": 20000.0, "left_ms": 280000.0, "again": again, "local": local}}
	}
	for _, c := range []struct {
		width        int
		again, local bool
		want         string
	}{
		{100, true, false, "  ⎿  Waiting for the provider · will retry in 4m 40s · check your network\n"},
		{60, true, false, "  ⎿  Waiting for the provider · will retry in 4m 40s\n     check your network\n"},
		{100, false, false, "  ⎿  Waiting for the provider · will give up in 4m 40s · check your network\n"},
		{100, true, true, "  ⎿  Waiting for the provider · will retry in 4m 40s · the model may still be loading\n"},
		{60, true, true, "  ⎿  Waiting for the provider · will retry in 4m 40s\n     the model may still be loading\n"},
	} {
		m := newModel(plainOpts())
		m.width, m.height, m.running = c.width, 30, true
		next, _ := m.handleEvent(waiting(c.again, c.local))
		if got := stripANSI(next.liveView()); !strings.HasSuffix(got, c.want) {
			t.Errorf("%d columns:\n%s\nwant\n%s", c.width, got, c.want)
		}
		if got := next.retryLine(time.Now().Add(100 * time.Second)); !strings.Contains(got, "in 3m 0s") {
			t.Errorf("after 100 s: %q", got)
		}
		next, _ = next.handleEvent(&core.Event{Type: "model.waiting", Data: map[string]any{"over": true}})
		if next.retry != nil {
			t.Error("still there when data came")
		}
	}
	// The end of a silence does not take away the wait that follows it.
	m := newModel(plainOpts())
	other := waiting(false, false)
	other.Data["another_model"] = true
	next, _ := m.handleEvent(other)
	if got := next.retryLine(time.Now()); !strings.Contains(got, "will ask another model in 4m 40s") {
		t.Errorf("with a fallback model: %q", got)
	}
	next, _ = m.handleEvent(waiting(true, false))
	next, _ = next.handleEvent(&core.Event{Type: "model.retry", Data: map[string]any{"delay_ms": 8000.0, "attempt": 1.0, "max_attempts": 5.0}})
	next, _ = next.handleEvent(&core.Event{Type: "model.waiting", Data: map[string]any{"over": true}})
	if next.retry == nil {
		t.Error("the retry is not said")
	}
}
