package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/schedule"
)

// In English the words here are those of the command line.
func TestScheduleWords(t *testing.T) {
	t.Cleanup(func() { i18n.Use("en") })
	at := time.Date(2026, time.March, 2, 9, 5, 0, 0, time.Local)
	base := core.Schedule{ID: "sch_1", Name: "news", Status: core.ScheduleActive, NextAt: &at, Prompt: "look\nagain"}
	german := map[string][]string{
		"once":   {"Wann:     einmal am 02.03.2026 09:05", "Ordner:   /p (jedes Mal eine neue Sitzung)", "Modus:    wie in deinen Einstellungen; was deine Erlaubnis braucht, wird abgelehnt", "Grenzen:  keine je Lauf", "Nächste:  Mo 02.03.2026 09:05"},
		"every":  {"Wann:     alle 1h30m", "Endet:    nie", "bypassPermissions; jeder Befehl läuft ohne Frage", "Grenzen:  7 Runden, 60 s, 1,50 $ je Lauf"},
		"daily":  {"Wann:     täglich um 09:00", "Endet:    Mo 02.03.2026 09:05"},
		"weekly": {"Wann:     wöchentlich Mo, Mi 09:00", "Sitzung:  ses_1 (behält Modell und Modus)"},
	}
	for name, change := range map[string]func(*core.Schedule){
		"once": func(s *core.Schedule) { s.At, s.ProjectDir = &at, "/p" },
		"every": func(s *core.Schedule) {
			s.EverySeconds, s.PermissionMode, s.MaxTurns, s.MaxRuntime, s.MaxBudget, s.Model = 5400, core.PermBypass, 7, 60, 1.5, "m"
		},
		"daily":  func(s *core.Schedule) { s.Daily, s.ExpiresAt, s.Effort, s.Isolation = "09:00", &at, "high", "worktree" },
		"weekly": func(s *core.Schedule) { s.Weekly, s.SessionID, s.StatusReason = "mon,wed 09:00", "ses_1", "expired" },
	} {
		s := base
		change(&s)
		v := &core.ScheduleView{Schedule: &s, NextTimes: []time.Time{at}}
		i18n.Use("en")
		if got, want := scheduleCard(v), schedule.Card(v)+schedule.Reboot+"\nSave this schedule? (y/n)"; got != want {
			t.Errorf("%s: %s\nwant %s", name, got, want)
		}
		if got, want := scheduleWhen(&s)+nextRun(&s)+scheduleStatus(&s), v.When()+schedule.Next(&s)+schedule.Status(&s); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		i18n.Use("de")
		for _, want := range append(german[name], "Diesen Zeitplan speichern? (j/n)") {
			if got := scheduleCard(v); !strings.Contains(got, want) {
				t.Errorf("%s: no %q in\n%s", name, want, got)
			}
		}
	}
	for _, d := range []time.Duration{time.Hour, 40 * time.Hour} {
		i18n.Use("en")
		if got, want := nearTime(at.Add(d), at), core.ClockTime(at.Add(d), at); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestGermanNumbers(t *testing.T) {
	inGerman(t)
	for got, want := range map[string]string{
		humanTokens(950): "950", humanTokens(12_400): "12,4k", humanTokens(1_250_000): "1,2M",
		Dollars(1.5): "1,50 $", Dollars(0.001): "<0,01 $", costText(0.12, 1): "0,1200 $", aboutUSD(2_000_000, 3): "6,00 $",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
