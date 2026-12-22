package model

import (
	"testing"
	"time"
)

func TestPricingAt(t *testing.T) {
	t.Parallel()
	zone, err := ParsePeakZone("+08:00")
	if err != nil {
		t.Fatal(err)
	}
	window := func(days, from, to string) PeakWindow {
		d, err1 := ParsePeakDays(days)
		f, err2 := ParsePeakTime(from)
		u, err3 := ParsePeakTime(to)
		if err1 != nil || err2 != nil || err3 != nil {
			t.Fatal(err1, err2, err3)
		}
		return PeakWindow{Days: d, From: f, To: u}
	}
	price := func(loc *time.Location, w ...PeakWindow) Pricing {
		return Pricing{InputPerMTok: 1, OutputPerMTok: 2, Known: true,
			Peak: &PeakPricing{Input: 10, Output: 2, Windows: w, Location: loc, Holidays: map[string]bool{"2027-01-01": true}}}
	}
	weekdays := price(nil, window("mon-fri", "01:00", "04:00"), window("mon-fri", "06:00", "10:00"))
	late := price(zone, window("fri", "22:00", "24:00"))
	daily := price(zone, window("", "00:00", "01:00"))
	for _, c := range []struct {
		name string
		p    Pricing
		at   string
		peak bool
	}{
		{"before the first edge", weekdays, "2026-12-22T00:59:59Z", false},
		{"from is inclusive", weekdays, "2026-12-22T01:00:00Z", true},
		{"last second", weekdays, "2026-12-22T03:59:59Z", true},
		{"to is exclusive", weekdays, "2026-12-22T04:00:00Z", false},
		{"second window", weekdays, "2026-12-22T06:00:00Z", true},
		{"other zone, same moment", weekdays, "2026-12-22T09:00:00+08:00", true},
		{"saturday", weekdays, "2026-12-26T02:00:00Z", false},
		{"holiday on a friday", weekdays, "2027-01-01T02:00:00Z", false},
		{"offset: before", late, "2026-12-25T13:59:59Z", false},
		{"offset: from", late, "2026-12-25T14:00:00Z", true},
		{"24:00 covers the last minute", late, "2026-12-25T15:59:59Z", true},
		{"24:00 ends the day", late, "2026-12-25T16:00:00Z", false},
		{"the day is the zone's", daily, "2026-12-21T16:30:00Z", true},
		{"the holiday is the zone's", daily, "2026-12-31T16:30:00Z", false},
	} {
		at, err := time.Parse(time.RFC3339, c.at)
		if err != nil {
			t.Fatal(err)
		}
		got := c.p.At(at)
		want := 1.0
		if c.peak {
			want = 10
		}
		if got.InputPerMTok != want || got.OutputPerMTok != 2 || got.Peak != nil || !got.Known {
			t.Errorf("%s: %+v, want input %v", c.name, got, want)
		}
	}
	if flat := (Pricing{InputPerMTok: 3}); flat.At(time.Now()) != flat {
		t.Error("a flat price changed")
	}
}

func TestParsePeakDays(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][7]bool{
		"":             {true, true, true, true, true, true, true},
		"Mon":          {1: true},
		"mon-wed, sat": {1: true, 2: true, 3: true, 6: true},
		"fri-mon":      {0: true, 1: true, 5: true, 6: true},
	} {
		if got, err := ParsePeakDays(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
}
