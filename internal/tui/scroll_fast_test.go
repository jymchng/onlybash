package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

// Card #515: wheelScrollAccelerationEnabled.
func TestFastWheel(t *testing.T) {
	now := time.Now()
	was := wheelNow
	wheelNow = func() time.Time { return now }
	t.Cleanup(func() { wheelNow = was })
	t.Setenv("ONLYBASH_SCROLL_SPEED", "")
	t.Setenv("TERM_PROGRAM", "")
	m := newModel(plainOpts())
	m.opts.Screen = &config.Settings{}
	turn := func(every time.Duration) (lines int) {
		now = now.Add(time.Second)
		for range 12 {
			now = now.Add(every)
			lines += m.wheelLines()
		}
		return lines
	}
	const steady = 12 * scrollLines
	slow, medium, fast := turn(200*time.Millisecond), turn(100*time.Millisecond), turn(20*time.Millisecond)
	if slow != steady || medium != steady || fast <= 2*steady || fast > 3*steady {
		t.Errorf("slow %d, medium %d, fast %d", slow, medium, fast)
	}
	if again := turn(200 * time.Millisecond); again != steady {
		t.Errorf("after a pause: %d", again)
	}
	off, on := false, true
	if m.opts.Screen.WheelScrollAccelerationEnabled = &off; turn(20*time.Millisecond) != steady {
		t.Error("not off")
	}
	m.opts.Screen.WheelScrollAccelerationEnabled = nil
	if t.Setenv("TERM_PROGRAM", "ghostty"); turn(20*time.Millisecond) != steady {
		t.Error("this terminal does it itself")
	}
	if m.opts.Screen.WheelScrollAccelerationEnabled = &on; turn(20*time.Millisecond) <= steady {
		t.Error("asked for")
	}
	m.scrollSpeedCommand("")
	if turn(20*time.Millisecond) != steady {
		t.Error("the slider shows the speed itself")
	}
	m.handleSpeedKey(tea.KeyMsg{Type: tea.KeyEsc})
}
