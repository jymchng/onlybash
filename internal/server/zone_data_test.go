package server

import (
	"testing"
	"time"
	_ "time/tzdata"
)

// The rules that Windows gives for these places are those of the zone files.
func TestZoneData(t *testing.T) {
	for name, data := range map[string][]byte{
		"Europe/Berlin":       zoneData(-60, -120, changeDay{10, 5, 0, 3, 0, 0}, changeDay{3, 5, 0, 2, 0, 0}),
		"America/New_York":    zoneData(300, 240, changeDay{11, 1, 0, 2, 0, 0}, changeDay{3, 2, 0, 2, 0, 0}),
		"Australia/Adelaide":  zoneData(-570, -630, changeDay{4, 1, 0, 3, 0, 0}, changeDay{10, 1, 0, 2, 0, 0}),
		"America/St_Johns":    zoneData(210, 150, changeDay{11, 1, 0, 2, 0, 0}, changeDay{3, 2, 0, 2, 0, 0}),
		"Asia/Kolkata":        zoneData(-330, -330, changeDay{}, changeDay{}),
		"UTC":                 zoneData(0, 0, changeDay{}, changeDay{}),
		"America/Los_Angeles": zoneData(480, 420, changeDay{11, 1, 0, 2, 0, 0}, changeDay{3, 2, 0, 2, 0, 0}),
	} {
		want, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := time.LoadLocationFromTZData("Local", data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for at := time.Date(2026, 1, 1, 0, 30, 0, 0, time.UTC); at.Year() < 2029; at = at.Add(time.Hour) {
			_, a := at.In(got).Zone()
			if _, b := at.In(want).Zone(); a != b {
				t.Fatalf("%s at %s: %d s from UTC, want %d", name, at, a, b)
			}
		}
	}
	// And the one of this computer.
	if loc := new(zone).now(); time.Now().In(loc).Format(time.RFC3339) != time.Now().Format(time.RFC3339) {
		t.Errorf("here it is %s, not %s", time.Now().In(loc), time.Now())
	}
}
