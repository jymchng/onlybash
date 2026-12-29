package server

import (
	"context"
	"fmt"
	"strings"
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

// A prompt for one time waits for its provider, and runs once. One that has
// already done something is not started over.
func TestOneTimeScheduleWaitsForItsProvider(t *testing.T) {
	down := fmt.Errorf("the service is down: %w", model.ErrUnavailable)
	var away, calls atomic.Int32
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if away.Add(-1) >= 0 {
			return nil, down
		}
		if n := calls.Add(1); n == 1 && strings.Contains(lastMessage(req), "act") {
			away.Store(100)
			return callsTool("bash", `{"command":"echo once"}`), nil
		}
		return say("ok")
	})
	w.srv.schedules.start()
	once := func(prompt string) string {
		return w.schedule(core.ScheduleRequest{Prompt: prompt, At: w.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339), PermissionMode: "bypassPermissions"})
	}
	away.Store(2)
	id := once("look")
	w.clock.Advance(time.Hour)
	for i, wait := range []time.Duration{15 * time.Minute, 15 * time.Minute} {
		if run := w.settled(id); run.Outcome != core.ScheduleRunFailed {
			t.Fatalf("run %d: %+v", i, run)
		}
		s := w.get(id)
		if s.Status != core.ScheduleActive || s.NextAt == nil || !s.NextAt.Equal(w.clock.Now().Add(wait)) {
			t.Fatalf("after try %d: %s %q, next %v at %v", i+1, s.Status, s.StatusReason, s.NextAt, w.clock.Now())
		}
		w.clock.Advance(wait)
	}
	if run := w.settled(id); run.Outcome != core.ScheduleRunCompleted || !run.Slot.Equal(*w.get(id).At) {
		t.Fatalf("%+v", run)
	}
	if s := w.get(id); s.Status != core.ScheduleEnded || s.StatusReason != "ran once" || len(s.Runs) != 3 {
		t.Fatalf("%+v", s)
	}

	away.Store(1000)
	id = once("look")
	w.clock.Advance(time.Hour)
	for w.settled(id); w.get(id).Status == core.ScheduleActive; w.settled(id) {
		w.clock.Advance(w.get(id).NextAt.Sub(w.clock.Now()))
	}
	if s := w.get(id); s.StatusReason != "its provider was away for a day" || w.clock.Now().Sub(*s.At) > 24*time.Hour {
		t.Fatalf("%q at %v, %+v", s.StatusReason, w.clock.Now(), s)
	}

	away.Store(0)
	calls.Store(0)
	id = once("act")
	w.clock.Advance(time.Hour)
	if run := w.settled(id); run.Outcome != core.ScheduleRunFailed {
		t.Fatalf("%+v", run)
	}
	if s := w.get(id); s.Status != core.ScheduleEnded || len(s.Runs) != 1 {
		t.Fatalf("it would run a command twice: %+v", s)
	}
}
