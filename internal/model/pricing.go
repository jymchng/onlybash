package model

import (
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// Pricing lets the runtime account spend per provider/model. Values are USD
// per 1M tokens.
type Pricing struct {
	InputPerMTok  float64
	OutputPerMTok float64
	// CacheReadPerMTok is the rate for prompt tokens served from cache. It is
	// typically ~10% of the input rate. Zero means "same as input".
	CacheReadPerMTok float64
	// CacheWritePerMTok is the rate for prompt tokens written to the cache.
	// Zero means 1.25x the input rate (Anthropic's 5-minute cache).
	CacheWritePerMTok float64
	// Known says somebody stated this price, so that a price of 0 differs
	// from no price at all (see HasPrice).
	Known bool
	// Peak holds the rates of a provider that charges more at some hours;
	// nil when the rates are flat.
	Peak *PeakPricing
}

// HasPrice reports whether spend can be measured with p. A rate above zero
// is a price even when the caller did not set Known.
//
//go:noinline
func (p Pricing) HasPrice() bool {
	return p.Known || p.InputPerMTok > 0 || p.OutputPerMTok > 0 || p.CacheReadPerMTok > 0 || p.CacheWritePerMTok > 0
}

// PeakPricing is the rates that apply inside Windows, except on Holidays.
type PeakPricing struct {
	Input, Output, CacheRead, CacheWrite float64

	Windows []PeakWindow
	// Holidays are dates (2006-01-02, in Location) without a peak.
	Holidays map[string]bool
	// Location is a fixed offset; nil is UTC.
	Location *time.Location
}

// PeakWindow is one span of a day: From is inclusive and To exclusive, both
// in minutes since midnight.
type PeakWindow struct {
	Days     [7]bool // indexed by time.Weekday
	From, To int
}

// At is the flat price of a request sent at t.
func (p Pricing) At(t time.Time) Pricing {
	peak := p.Peak
	p.Peak = nil
	if peak == nil || !peak.active(t) {
		return p
	}
	p.InputPerMTok, p.OutputPerMTok = peak.Input, peak.Output
	p.CacheReadPerMTok, p.CacheWritePerMTok = peak.CacheRead, peak.CacheWrite
	return p
}

func (p *PeakPricing) active(t time.Time) bool {
	loc := p.Location
	if loc == nil {
		loc = time.UTC
	}
	t = t.In(loc)
	if p.Holidays[t.Format(time.DateOnly)] {
		return false
	}
	minute := t.Hour()*60 + t.Minute()
	for _, w := range p.Windows {
		if w.Days[t.Weekday()] && minute >= w.From && minute < w.To {
			return true
		}
	}
	return false
}

// ParsePeakDays reads a day, a range or a comma list of them ("mon-fri",
// "sat,sun"); empty means every day.
func ParsePeakDays(s string) (days [7]bool, err error) {
	if strings.TrimSpace(s) == "" {
		return [7]bool{true, true, true, true, true, true, true}, nil
	}
	for _, part := range strings.Split(s, ",") {
		first, last, isRange := strings.Cut(part, "-")
		from, ok := weekday(first)
		to := from
		if ok && isRange {
			to, ok = weekday(last)
		}
		if !ok {
			return [7]bool{}, errs.Errorf("%q is not a day (want mon, mon-fri or sat,sun)", strings.TrimSpace(part))
		}
		for d := from; ; d = (d + 1) % 7 {
			days[d] = true
			if d == to {
				break
			}
		}
	}
	return days, nil
}

func weekday(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, d := range []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} {
		if s == d {
			return i, true
		}
	}
	return 0, false
}

// ParsePeakTime reads "HH:MM" as minutes since midnight, up to "24:00".
func ParsePeakTime(s string) (int, error) {
	if len(s) == 5 && s[2] == ':' {
		h, err1 := strconv.ParseUint(s[:2], 10, 8)
		m, err2 := strconv.ParseUint(s[3:], 10, 8)
		if err1 == nil && err2 == nil && m < 60 && (h < 24 || h == 24 && m == 0) {
			return int(h*60 + m), nil
		}
	}
	return 0, errs.Errorf("%q is not a time (want 00:00 to 24:00)", s)
}

// ParsePeakZone reads "UTC" (or nothing) or a fixed offset such as "+08:00".
// Named zones would need the time-zone database in the binary.
func ParsePeakZone(s string) (*time.Location, error) {
	if s == "" || strings.EqualFold(s, "UTC") {
		return time.UTC, nil
	}
	if len(s) == 6 && (s[0] == '+' || s[0] == '-') {
		if m, err := ParsePeakTime(s[1:]); err == nil && m <= 14*60 {
			if s[0] == '-' {
				m = -m
			}
			return time.FixedZone(s, m*60), nil
		}
	}
	return nil, errs.Errorf("%q is not a time zone (want UTC or an offset such as +08:00)", s)
}
