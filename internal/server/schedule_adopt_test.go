package server

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #489: a computer that was renamed keeps its schedules, and they run.
func TestSchedulesOfARenamedComputer(t *testing.T) {
	state, id := crashed(t, func(_ *store.Memory, s *core.Schedule) {
		s.MachineID, s.Runs = "its-old-name", nil
		now := newFakeClock().Now()
		s.NextAt = &now
	})
	w := newHarnessWith(t, okProvider, Options{StatePath: state})
	w.srv.schedules.start()
	w.clock.Advance(0)
	list, err := w.srv.schedules.List(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("%d schedules, %v", len(list), err)
	}
	if run := w.settled(id); run.Outcome != core.ScheduleRunCompleted {
		t.Errorf("run %+v", run)
	}
}
