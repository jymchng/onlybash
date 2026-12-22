package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// testScheduleStore is the contract every backend passes (S63-3).
func testScheduleStore(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	s := &core.Schedule{ID: "sch_a", Name: "deps", Prompt: "check", Daily: "09:00", ProjectDir: "/p", Status: core.ScheduleActive,
		NextAt: &now, Version: 1, CreatedAt: now, UpdatedAt: now, Runs: []core.ScheduleRun{{Slot: now, TaskID: "tsk_1", Outcome: core.ScheduleRunClaimed}}}
	if err := st.CreateSchedule(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSchedule(ctx, s); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	got, err := st.GetSchedule(ctx, "sch_a")
	if err != nil || got.Prompt != "check" || !got.NextAt.Equal(now) || got.Runs[0].TaskID != "tsk_1" {
		t.Fatalf("get %+v %v", got, err)
	}
	got.Version, got.Status, got.Runs[0].Outcome = 2, core.SchedulePaused, core.ScheduleRunCompleted
	if err := st.UpdateSchedule(ctx, got, 1); err != nil {
		t.Fatal(err)
	}
	stale := got.Clone()
	stale.Version = 3
	if err := st.UpdateSchedule(ctx, stale, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale: %v", err)
	}
	if list, err := st.ListSchedules(ctx); err != nil || len(list) != 1 || list[0].Status != core.SchedulePaused || list[0].Runs[0].Outcome != core.ScheduleRunCompleted {
		t.Fatalf("list %+v %v", list, err)
	}
	for _, err := range []error{
		func() error { _, err := st.GetSchedule(ctx, "sch_none"); return err }(),
		st.UpdateSchedule(ctx, &core.Schedule{ID: "sch_none", Version: 2}, 1),
		st.DeleteSchedule(ctx, "sch_none"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing: %v", err)
		}
	}
}

func TestScheduleStoreMemory(t *testing.T) { testScheduleStore(t, NewMemory()) }

func TestScheduleStorePostgres(t *testing.T) { testScheduleStore(t, openTestPostgres(t)) }

func TestScheduleStoreFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Memory {
		t.Helper()
		m, err := OpenMemoryFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open()
	testScheduleStore(t, m)
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	m = open()
	s, err := m.GetSchedule(context.Background(), "sch_a")
	if err != nil || s.Version != 2 || s.Status != core.SchedulePaused {
		t.Fatalf("after a restart: %+v %v", s, err)
	}
	if err := m.DeleteSchedule(context.Background(), "sch_a"); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if list, _ := open().ListSchedules(context.Background()); len(list) != 0 {
		t.Fatal("the deletion was not saved")
	}
}
