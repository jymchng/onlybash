package i18n

import (
	"testing"
	"time"
	"unicode/utf8"
)

func TestNumbersAndDates(t *testing.T) {
	t.Cleanup(func() { Use("en") })
	at := time.Date(2026, time.March, 2, 9, 5, 0, 0, time.UTC)
	for code, want := range map[string][8]string{
		"en": {"12.4", "7", "$1.50", "2026-03-02", "2026-03-02 09:05", "Mon Mar 2 09:05", "Mon", "Mar"},
		"de": {"12,4", "7", "1,50 $", "02.03.2026", "02.03.2026 09:05", "Mo 2.3. 09:05", "Mo", "Mär"},
	} {
		Use(code)
		if got := [8]string{Number(12.44, 1), Number(7, 0), Dollars(1.5, 2), Day(at), DayClock(at), Near(at), Weekday(at.Weekday()), Month(at.Month())}; got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	// Every language that has texts has these too.
	for _, l := range Languages {
		if l.Code == "en" {
			continue
		}
		loc := locales[l.Code]
		if loc == nil {
			t.Fatalf("%s has no numbers and dates", l.Code)
		}
		for _, name := range append(loc.days[:], loc.months[:]...) {
			if n := utf8.RuneCountInString(name); n < 1 || n > 3 { // the activity map has room for three
				t.Errorf("%s: %q", l.Code, name)
			}
		}
	}
}
