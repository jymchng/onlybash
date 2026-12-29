package tui

import (
	"os"
	"time"
)

// A wheel that is turned fast goes further with each notch
// (wheelScrollAccelerationEnabled). Claude Code's pages do not say by how
// much: the numbers are ours.
const (
	wheelQuick = 60 * time.Millisecond  // a notch this soon after the last speeds up
	wheelPause = 150 * time.Millisecond // and after this one it starts again
	wheelMost  = 3.0
)

// wheelNow is a variable for the tests, whose notches all come at once.
var wheelNow = time.Now

type wheelRun struct {
	last  time.Time
	times float64
}

// factor is how much further than usual the notch at now goes.
func (w *wheelRun) factor(now time.Time) float64 {
	if since := now.Sub(w.last); w.last.IsZero() || since >= wheelPause {
		w.times = 1
	} else if since <= wheelQuick {
		w.times = min(wheelMost, w.times+0.25)
	}
	w.last = now
	return w.times
}

// acceleration is the factor of this notch. The slider of /scroll-speed is
// tried without it.
func (m *model) acceleration() float64 {
	on := !ownAcceleration(os.Getenv)
	if set := m.opts.screen().WheelScrollAccelerationEnabled; set != nil {
		on = *set
	}
	if !on || m.info != nil && m.info.speed != nil {
		return 1
	}
	return m.clicked().wheel.factor(wheelNow())
}

// ownAcceleration names the terminals that send more notches for a fast turn
// themselves.
func ownAcceleration(getenv func(string) string) bool {
	switch getenv("TERM_PROGRAM") {
	case "Apple_Terminal", "ghostty", "rex", "Rex":
		return true
	}
	return false
}
