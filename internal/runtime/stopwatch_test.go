package runtime

import (
	"testing"
	"time"
)

// A clock that is set back, as a virtual machine's can be, gives no negative
// duration (card #295: a command had taken -15 ms).
func TestStopwatchNeverBelowZero(t *testing.T) {
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	cfg := &Config{}
	cfg.Clock = func() time.Time { return at }
	e := &EngineImpl{}
	watch := e.stopwatch(cfg)
	at = at.Add(-15 * time.Millisecond)
	if d := watch(); d != 0 {
		t.Fatalf("after the clock went back: %v", d)
	}
	at = at.Add(2015 * time.Millisecond)
	if d := watch(); d != 2*time.Second {
		t.Fatalf("%v, want 2s", d)
	}
}
