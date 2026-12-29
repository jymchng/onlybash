package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A choice applies, and is noted, while the store still works on the one
// before it.
func TestStricterModeAppliesWhileTheStoreHangs(t *testing.T) {
	m := NewModes()
	entered := make(chan struct{}, 8)
	m.Save = func(ctx context.Context, _ string, _ core.PermissionMode, _ bool) error {
		entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	noted := make(chan core.PermissionMode, 8)
	m.Keep = func(_ string, mode core.PermissionMode) error { noted <- mode; return nil }
	go func() { _ = m.Set("ses", core.PermBypass) }()
	<-entered
	<-noted // nothing was known of the session
	done := make(chan error, 1)
	go func() { done <- m.Set("ses", core.PermManual) }()
	select {
	case got := <-noted:
		if now, _ := m.Get("ses"); got != core.PermManual || now != core.PermManual {
			t.Errorf("noted %s, applies %s", got, now)
		}
	case <-time.After(time.Second):
		t.Error("the choice waits for the store")
	}
	var u *ModeUnstored
	if err := <-done; !errors.As(err, &u) || !u.Kept || u.Mode != core.PermManual {
		t.Errorf("the answer is %v", err)
	}
}

// What is noted never allows more than what a restart has to follow: a wider
// choice does not replace the note before the store has it.
func TestWiderModeLeavesTheNote(t *testing.T) {
	m := NewModes()
	refuse := true
	m.Save = func(context.Context, string, core.PermissionMode, bool) error {
		if refuse {
			return errors.New("no")
		}
		return nil
	}
	var note core.PermissionMode
	m.Keep = func(_ string, mode core.PermissionMode) error { note = mode; return nil }
	m.Drop = func(string) { note = "" }
	m.closed = true // no tries in the background
	_ = m.Set("ses", core.PermPlan)
	_ = m.Set("ses", core.PermAuto)
	if note != core.PermPlan {
		t.Errorf("noted %q", note)
	}
	_ = m.Set("ses", core.PermManual)
	if note != core.PermManual {
		t.Errorf("noted %q", note)
	}
	refuse = false
	if err := m.Set("ses", core.PermManual); err != nil || note != "" || len(m.Unsaved()) != 0 {
		t.Errorf("%v, noted %q, %v", err, note, m.Unsaved())
	}
}
