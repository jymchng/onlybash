package server

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// A schedule that runs often is not paused for good because the provider was
// down for half an hour.
func TestScheduleOutlivesAnOutage(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) {
		if down.Load() {
			return nil, fmt.Errorf("the service is down: %w", model.ErrUnavailable)
		}
		return say("ok")
	})
	w.srv.schedules.start()
	id := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	for i := range 6 {
		w.clock.Advance(time.Hour)
		if run := w.settled(id); run.Outcome != core.ScheduleRunFailed {
			t.Fatalf("run %+v", run)
		}
		if s := w.get(id); s.Status != core.ScheduleActive || s.NextAt == nil {
			t.Fatalf("after outage %d: %s %q", i+1, s.Status, s.StatusReason)
		}
	}
	down.Store(false)
	w.clock.Advance(time.Hour)
	if run := w.settled(id); run.Outcome != core.ScheduleRunCompleted {
		t.Fatalf("after it %+v", run)
	}
}
