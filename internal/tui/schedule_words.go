package tui

// Times, and what schedule and core say about a schedule for the command line,
// in the language of the interface. In English both say the same.

import (
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/schedule"
)

// nearTime is core.ClockTime.
func nearTime(t, now time.Time) string {
	if t.Sub(now).Abs() > 12*time.Hour {
		return i18n.Near(t.Local())
	}
	return t.Local().Format("15:04")
}

// nextRun is schedule.Next.
func nextRun(s *core.Schedule) string {
	if s.NextAt == nil {
		return "-"
	}
	return i18n.Slot(s.NextAt.Local())
}

// scheduleWhen is Schedule.When.
func scheduleWhen(s *core.Schedule) string {
	switch {
	case s.At != nil:
		return i18n.F("once at %s", i18n.DayClock(s.At.Local()))
	case s.EverySeconds > 0:
		return i18n.F("every %s", strings.TrimPrefix(s.When(), "every "))
	case s.Daily != "":
		return i18n.F("daily at %s", s.Daily)
	}
	names, clock, _ := strings.Cut(s.Weekly, " ")
	if i18n.Current() != "en" {
		days := strings.Split(names, ",")
		for i, d := range days {
			for w := time.Sunday; w <= time.Saturday; w++ {
				if strings.EqualFold(d, w.String()[:3]) {
					days[i] = i18n.Weekday(w)
				}
			}
		}
		names = strings.Join(days, ", ")
	}
	return i18n.F("weekly on %s", names+" "+clock)
}

// scheduleStatus is schedule.Status.
func scheduleStatus(s *core.Schedule) string {
	state := stateWord(string(s.Status))
	if s.StatusReason == "" {
		return state
	}
	return state + ": " + i18n.Look(schedule.Clean(s.StatusReason))
}

// Why the server ended or holds a schedule.
var _ = []string{i18n.Mark("expired"), i18n.Mark("ran once"), i18n.Mark("waits until its conversation is open")}

// scheduleCard is schedule.Card with the question under it.
func scheduleCard(v *core.ScheduleView) string {
	var b strings.Builder
	row := func(k, val string) {
		if val != "" {
			b.WriteString(padCells(k, 9) + " " + val + "\n")
		}
	}
	row(i18n.T("name:"), v.Name)
	row(i18n.T("when:"), scheduleWhen(v.Schedule))
	if v.SessionID != "" {
		row(i18n.T("session:"), i18n.F("%s (keeps its own model and mode)", v.SessionID))
	} else {
		row(i18n.T("folder:"), i18n.F("%s (a new session each run)", v.ProjectDir))
		mode := string(v.PermissionMode)
		if mode == "" {
			mode = i18n.T("your settings' default")
		}
		if v.PermissionMode == core.PermBypass {
			mode += i18n.T("; every command runs without asking")
		} else {
			mode += i18n.T("; what needs your approval is refused")
		}
		row(i18n.T("mode:"), mode)
		row(i18n.T("model:"), v.Model)
		row(i18n.T("effort:"), v.Effort)
		row(i18n.T("isolation:"), v.Isolation)
	}
	var limits []string
	if v.MaxTurns > 0 {
		limits = append(limits, i18n.N(v.MaxTurns, "%d turn", "%d turns"))
	}
	if v.MaxRuntime > 0 {
		limits = append(limits, fmt.Sprintf("%d s", v.MaxRuntime))
	}
	if v.MaxBudget > 0 {
		limits = append(limits, i18n.Dollars(v.MaxBudget, 2))
	}
	if len(limits) == 0 {
		limits = []string{i18n.T("none")}
	}
	row(i18n.T("limits:"), i18n.F("%s per run", strings.Join(limits, ", ")))
	if v.Repeats() || v.ExpiresAt != nil {
		exp := i18n.T("never")
		if v.ExpiresAt != nil {
			exp = i18n.Slot(v.ExpiresAt.Local())
		}
		row(i18n.T("expires:"), exp)
	}
	next := make([]string, 0, len(v.NextTimes))
	for _, t := range v.NextTimes {
		next = append(next, i18n.Slot(t.Local()))
	}
	row(i18n.T("next:"), strings.Join(next, ", "))
	row(i18n.T("prompt:"), schedule.Clean(v.Prompt))
	return b.String() + i18n.T("It runs while OnlyBash's daemon runs. After a reboot or `onlybash stop`, nothing runs until OnlyBash is next used.") +
		"\n" + i18n.T("Save this schedule? (y/n)")
}
