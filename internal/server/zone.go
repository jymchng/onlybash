package server

import (
	"os"
	"sync"
	"time"
)

// zoneFile names the computer's time zone on Linux and macOS.
var zoneFile = "/etc/localtime"

// zone is the computer's time zone as it is now. Go reads it once, at the start,
// and a daemon with a schedule runs for weeks: through a journey, for example.
// On Windows, and with TZ set, it stays the one of the start.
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
	if _, set := os.LookupEnv("TZ"); set {
		return z.loc
	}
	b, err := os.ReadFile(zoneFile)
	if err != nil || string(b) == z.data {
		return z.loc
	}
	if loc, err := time.LoadLocationFromTZData("Local", b); err == nil {
		z.data, z.loc = string(b), loc
	}
	return z.loc
}
