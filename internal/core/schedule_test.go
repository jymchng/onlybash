package core

import (
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // zones for the daylight-saving cases, in tests only
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// S63-1
func TestScheduleNext(t *testing.T) {
	ny := zone(t, "America/New_York")
	created := time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		s     Schedule
		after string // local time in New York
		want  string
	}{
		{"every counts from creation", Schedule{EverySeconds: 3600, CreatedAt: created}, "2026-01-31T05:59:00-05:00", "2026-01-31T06:00:00-05:00"},
		{"every, on a slot", Schedule{EverySeconds: 3600, CreatedAt: created}, "2026-01-31T06:00:00-05:00", "2026-01-31T07:00:00-05:00"},
		{"daily today", Schedule{Daily: "09:00"}, "2026-01-31T08:59:00-05:00", "2026-01-31T09:00:00-05:00"},
		{"daily over a month end", Schedule{Daily: "09:00"}, "2026-01-31T09:00:00-05:00", "2026-02-01T09:00:00-05:00"},
		{"daily over a year end", Schedule{Daily: "00:30"}, "2026-12-31T12:00:00-05:00", "2027-01-01T00:30:00-05:00"},
		{"weekly", Schedule{Weekly: "mon,wed 09:00"}, "2026-03-02T09:00:00-05:00", "2026-03-04T09:00:00-05:00"},
		{"weekly wraps", Schedule{Weekly: "mon 09:00"}, "2026-03-02T09:00:00-05:00", "2026-03-09T09:00:00-04:00"},
		{"daily across the spring change", Schedule{Daily: "09:00"}, "2026-03-07T09:00:00-05:00", "2026-03-08T09:00:00-04:00"},
		{"a skipped hour still fires", Schedule{Daily: "02:30"}, "2026-03-07T02:30:00-05:00", time.Date(2026, 3, 8, 2, 30, 0, 0, ny).Format(time.RFC3339)},
		{"after the repeated hour comes the next day", Schedule{Daily: "01:30"}, time.Date(2026, 11, 1, 1, 30, 0, 0, ny).Format(time.RFC3339), "2026-11-02T01:30:00-05:00"},
	} {
		after, err := time.Parse(time.RFC3339, c.after)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := c.s.Next(after, ny)
		if !ok || got.In(ny).Format(time.RFC3339) != c.want {
			t.Errorf("%s: %s %v, want %s", c.name, got.In(ny).Format(time.RFC3339), ok, c.want)
		}
	}
	at := created
	once := Schedule{At: &at}
	if got, ok := once.Next(created.Add(-time.Hour), ny); !ok || !got.Equal(created) {
		t.Errorf("at: %v %v", got, ok)
	}
	if _, ok := once.Next(created, ny); ok {
		t.Error("at fires once")
	}
	// The repeated hour fires once whichever of its two instants is used.
	s := Schedule{Daily: "01:30"}
	n := 0
	for at := time.Date(2026, 11, 1, 0, 0, 0, 0, ny); ; n++ {
		next, _ := s.Next(at, ny)
		if next.In(ny).Day() != 1 {
			break
		}
		at = next
	}
	if n != 1 {
		t.Errorf("the repeated hour fired %d times", n)
	}
}

func TestScheduleDue(t *testing.T) {
	created := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	first := created.Add(time.Hour)
	for _, c := range []struct {
		name      string
		s         Schedule
		now       time.Time
		slot      time.Time
		due, late int
	}{
		{"not yet", Schedule{EverySeconds: 3600}, first.Add(-1), time.Time{}, 0, 0},
		{"on time", Schedule{EverySeconds: 3600}, first.Add(30 * time.Second), first, 1, 0},
		{"exactly the grace", Schedule{EverySeconds: 3600}, first.Add(time.Minute), first, 1, 0},
		{"late", Schedule{EverySeconds: 3600}, first.Add(5 * time.Minute), first, 1, 1},
		{"nine missed, the tenth on time", Schedule{EverySeconds: 3600}, first.Add(9 * time.Hour), first.Add(9 * time.Hour), 10, 9},
		{"daily, ten missed", Schedule{Daily: "09:00"}, first.Add(9*24*time.Hour + time.Hour), first.Add(9 * 24 * time.Hour), 10, 10},
	} {
		c.s.CreatedAt, c.s.NextAt = created, &first
		slot, due, late := c.s.Due(c.now, time.Minute, time.UTC)
		if !slot.Equal(c.slot) || due != c.due || late != c.late {
			t.Errorf("%s: %v due %d late %d", c.name, slot, due, late)
		}
	}
	at := Schedule{At: &first, NextAt: &first}
	if slot, due, late := at.Due(first.Add(time.Hour), time.Minute, time.UTC); !slot.Equal(first) || due != 1 || late != 1 {
		t.Errorf("a missed at: %v %d %d", slot, due, late)
	}
}

// S63-2
func TestNewScheduleValidates(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	ok := ScheduleRequest{Prompt: "check the deps", Daily: "09:00", ProjectDir: dir}
	s, err := NewSchedule(ok, now, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "check the deps" || s.Status != ScheduleActive || !s.NextAt.Equal(now.Add(time.Hour)) || !s.ExpiresAt.Equal(now.Add(30*24*time.Hour)) {
		t.Fatalf("%+v", s)
	}
	if v := s.View(3, time.UTC); len(v.NextTimes) != 3 || !v.NextTimes[2].Equal(now.Add(49*time.Hour)) {
		t.Fatalf("next times: %v", v.NextTimes)
	}
	for name, edit := range map[string]func(*ScheduleRequest){
		"two kinds":          func(r *ScheduleRequest) { r.EverySeconds = 600 },
		"no kind":            func(r *ScheduleRequest) { r.Daily = "" },
		"under 60 s":         func(r *ScheduleRequest) { r.Daily, r.EverySeconds = "", 59 },
		"negative every":     func(r *ScheduleRequest) { r.Daily, r.EverySeconds = "", -60 },
		"bad time":           func(r *ScheduleRequest) { r.Daily = "9am" },
		"bad weekday":        func(r *ScheduleRequest) { r.Daily, r.Weekly = "", "mon,xyz 09:00" },
		"weekly without day": func(r *ScheduleRequest) { r.Daily, r.Weekly = "", "09:00" },
		"at in the past":     func(r *ScheduleRequest) { r.Daily, r.At = "", "2026-03-02 07:00" },
		"empty prompt":       func(r *ScheduleRequest) { r.Prompt = " \n" },
		"oversized prompt":   func(r *ScheduleRequest) { r.Prompt = strings.Repeat("a", MaxSchedulePrompt+1) },
		"no target":          func(r *ScheduleRequest) { r.ProjectDir = "" },
		"two targets":        func(r *ScheduleRequest) { r.SessionID = "ses_1" },
		"session with mode":  func(r *ScheduleRequest) { r.ProjectDir, r.SessionID, r.PermissionMode = "", "ses_1", "plan" },
		"relative folder":    func(r *ScheduleRequest) { r.ProjectDir = "x" },
		"missing folder":     func(r *ScheduleRequest) { r.ProjectDir = dir + "/none" },
		"bad mode":           func(r *ScheduleRequest) { r.PermissionMode = "yolo" },
		"bad effort":         func(r *ScheduleRequest) { r.Effort = "huge" },
		"bad isolation":      func(r *ScheduleRequest) { r.Isolation = "vm" },
		"negative limit":     func(r *ScheduleRequest) { r.MaxTurns = -1 },
		"expires first":      func(r *ScheduleRequest) { r.Expires = "2026-03-02 08:30" },
		"two-line name":      func(r *ScheduleRequest) { r.Name = "a\nb" },
	} {
		r := ok
		edit(&r)
		if _, err := NewSchedule(r, now, time.UTC); !errors.Is(err, ErrInvalidSchedule) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok.Expires = "never"
	if s, err := NewSchedule(ok, now, time.UTC); err != nil || s.ExpiresAt != nil {
		t.Fatalf("never: %v %v", s, err)
	}
}

// A clock that was wrong when an interval schedule was made and then went back
// does not stop it until the wrong time comes.
func TestIntervalBeforeItsStart(t *testing.T) {
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	s := Schedule{EverySeconds: 600, CreatedAt: at}
	now := at.Add(-31 * 24 * time.Hour)
	if next, ok := s.Next(now, time.UTC); !ok || !next.After(now) || next.Sub(now) > 10*time.Minute {
		t.Fatalf("next %v after %v", next, now)
	}
}
