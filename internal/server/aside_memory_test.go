package server

import (
	"runtime"
	"testing"
	"time"
	"weak"
)

// The last request of a turn, which has every message and tool, goes with the
// next turn and not only when the provider forgets it (card #471).
func TestEndedTurnsHoldNoFormerRequest(t *testing.T) {
	t.Parallel()
	var turns endedTurns
	put := func(session string) weak.Pointer[endedTurn] {
		e := &endedTurn{conversation: session}
		turns.put(session, e, time.Hour)
		return weak.Make(e)
	}
	dropped := put("a")
	turns.drop("a", nil) // the next turn starts
	replaced, last := put("b"), put("b")
	runtime.GC()
	if dropped.Value() != nil || replaced.Value() != nil {
		t.Errorf("still held: the dropped one %v, the replaced one %v", dropped.Value() != nil, replaced.Value() != nil)
	}
	if e := turns.get("b"); e == nil || e != last.Value() {
		t.Error("the last one is gone")
	}
	turns.put("c", &endedTurn{}, time.Millisecond)
	for i := 0; turns.get("c") != nil; i++ {
		if i > 5000 {
			t.Fatal("it outlived the provider's cache")
		}
		time.Sleep(time.Millisecond)
	}
}
