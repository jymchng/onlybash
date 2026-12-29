package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Storing one session's mode, which can wait for the disk or the database,
// holds up no other session's turn; two modes of one session are stored in
// their order.
func TestModesOfOtherSessionsDoNotWait(t *testing.T) {
	m := NewModes()
	entered, goOn := make(chan string, 4), make(chan struct{})
	m.Save = func(_ context.Context, id string, mode core.PermissionMode, _ bool) error {
		entered <- id + " " + string(mode)
		if id == "slow" {
			<-goOn
		}
		return nil
	}
	next := func() string {
		t.Helper()
		select {
		case s := <-entered:
			return s
		case <-time.After(10 * time.Second):
			t.Fatal("it waits for the other session")
			return ""
		}
	}
	first, second, other := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() { defer close(first); _ = m.Set("slow", core.PermBypass) }()
	if got := next(); got != "slow "+string(core.PermBypass) {
		t.Fatal(got)
	}
	go func() { defer close(other); _ = m.Set("quick", core.PermPlan) }()
	if got := next(); got != "quick "+string(core.PermPlan) {
		t.Fatal(got)
	}
	<-other
	go func() { defer close(second); _ = m.Set("slow", core.PermManual) }()
	select {
	case got := <-entered:
		t.Errorf("%s was stored beside the one before it", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(goOn)
	<-first
	<-second
	if got := next(); got != "slow "+string(core.PermManual) {
		t.Error(got)
	}
	if got, _ := m.Get("slow"); got != core.PermManual || len(m.saving) != 0 {
		t.Errorf("mode %s, %d sessions left", got, len(m.saving))
	}
}
