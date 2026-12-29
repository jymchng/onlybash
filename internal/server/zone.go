package server

import (
	"encoding/binary"
	"fmt"
	"sync"
	"time"
)

// zone is the computer's time zone as it is now. Go reads it once, at the start,
// and a daemon with a schedule runs for weeks: through a journey, for example.
type zone struct {
	mu   sync.Mutex
	data string
	loc  *time.Location
}

func (z *zone) now() *time.Location {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.loc == nil {
		z.loc = time.Local
	}
	b := zoneNow()
	if len(b) == 0 || string(b) == z.data {
		return z.loc
	}
	if loc, err := time.LoadLocationFromTZData("Local", b); err == nil {
		z.data, z.loc = string(b), loc
	}
	return z.loc
}

// changeDay is when summer time begins or ends, as Windows says it: the week-th
// (5: the last) of a weekday in a month. Month 0: never.
type changeDay struct{ month, week, weekday, hour, minute, second int }

// zoneData is a zone with these minutes to UTC, those west of it positive, in
// the format of the zone files (TZif), whose last line is a rule for all years.
func zoneData(winter, summer int, toWinter, toSummer changeDay) []byte {
	name := func(west int) string {
		sign := "-"
		if west <= 0 {
			sign, west = "+", -west
		}
		return fmt.Sprintf("<%s%02d%02d>", sign, west/60, west%60)
	}
	offset := func(west int) string {
		sign := ""
		if west < 0 {
			sign, west = "-", -west
		}
		return fmt.Sprintf("%s%d:%02d", sign, west/60, west%60)
	}
	day := func(d changeDay) string {
		return fmt.Sprintf(",M%d.%d.%d/%d:%02d:%02d", d.month, d.week, d.weekday, d.hour, d.minute, d.second)
	}
	rule := name(winter) + offset(winter)
	if toWinter.month > 0 && toSummer.month > 0 {
		rule += name(summer) + offset(summer) + day(toSummer) + day(toWinter)
	}
	head := append([]byte("TZif2"), make([]byte, 15)...)
	b := append(append([]byte(nil), head...), make([]byte, 24)...) // nothing for readers of the first version
	b = append(b, head...)
	for _, n := range []uint32{0, 0, 0, 0, 1, 4} { // one zone, whose name has four bytes
		b = binary.BigEndian.AppendUint32(b, n)
	}
	b = binary.BigEndian.AppendUint32(b, uint32(int32(-winter*60)))
	b = append(b, 0, 0, 'S', 'T', 'D', 0)
	return append(b, "\n"+rule+"\n"...)
}
