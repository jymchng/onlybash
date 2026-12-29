//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #505: a daemon with a schedule runs for weeks. The computer goes to
// another time zone, or its clock was wrong and is set back.
func TestScheduleFollowsTheZoneAndTheClock(t *testing.T) {
	if tz, set := os.LookupEnv("TZ"); set {
		_ = os.Unsetenv("TZ")
		defer func() { _ = os.Setenv("TZ", tz) }()
	}
	// Five and two hours east of UTC, without summer time (TZif, version 1).
	place := func(hours byte) {
		b := append([]byte("TZif"), make([]byte, 16)...)
		for _, n := range []byte{0, 0, 0, 0, 1, 4} {
			b = append(b, 0, 0, 0, n)
		}
		sec := int(hours) * 3600
		b = append(b, 0, 0, byte(sec>>8), byte(sec), 0, 0)
		b = append(b, "ABC\x00"...)
		if err := os.WriteFile(zoneFile, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defer func(was string) { zoneFile = was }(zoneFile)
	zoneFile = filepath.Join(t.TempDir(), "localtime")
	place(5)
	t.Setenv("TZ", ":"+zoneFile) // the same file, as some systems name it
	if _, off := time.Now().In(new(zone).now()).Zone(); off != 5*3600 {
		t.Errorf("TZ names the file: %d s", off)
	}
	t.Setenv("TZ", "Asia/Tokyo")
	if new(zone).now() != time.Local {
		t.Error("TZ names a place: the zone is not that of the start")
	}
	_ = os.Unsetenv("TZ")
	w := newWakeHarness(t, okProvider)
	w.clock.set(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)) // 05:00 there
	w.srv.schedules.start()
	daily := w.schedule(core.ScheduleRequest{Daily: "09:00"})
	hourly := w.schedule(core.ScheduleRequest{EverySeconds: 3600})
	next := func(id string, want time.Time) {
		t.Helper()
		if s := w.get(id); s.NextAt == nil || !s.NextAt.Equal(want) {
			t.Errorf("next %v, want %v", s.NextAt, want)
		}
	}
	next(daily, time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC))
	place(2)
	w.clock.Advance(time.Minute)
	next(daily, time.Date(2026, 3, 2, 7, 0, 0, 0, time.UTC))
	w.clock.Advance(7 * time.Hour)
	if w.settled(daily); len(w.get(daily).Runs) != 1 {
		t.Fatalf("%+v", w.get(daily).Runs)
	}
	w.settled(hourly)

	// A few minutes back, over the time it ran at: not a second time.
	w.clock.set(time.Date(2026, 3, 2, 6, 55, 0, 0, time.UTC))
	w.srv.schedules.arm(0)
	w.clock.Advance(10 * time.Minute)
	if n := len(w.get(daily).Runs); n != 1 {
		t.Errorf("%d runs at one time", n)
	}
	// Months back: neither waits until the wrong date comes again.
	w.settled(hourly)
	w.clock.set(time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC))
	w.srv.schedules.arm(0)
	w.clock.Advance(time.Minute)
	next(daily, time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC))
	next(hourly, time.Date(2026, 1, 10, 13, 0, 0, 0, time.UTC))
}
