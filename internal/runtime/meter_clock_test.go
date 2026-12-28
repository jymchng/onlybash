package runtime

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #479: a computer's clock that is set during a run, an hour forward or back,
// neither uses up the run's time nor gives it more.
func TestTheClockIsSetDuringARun(t *testing.T) {
	var took time.Duration
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, set := range []time.Duration{time.Hour, -time.Hour} {
		m := NewMeter(core.ExecutionConfig{MaxRuntimeSec: 60}, start)
		m.watch = func() time.Duration { return took }
		var told []string
		m.tell = func(kind string, data map[string]any) { told = append(told, kind) }
		check := func() error {
			now := start.Add(took + set)
			m.warnLimits(now)
			if err := budgetBreach(m, now); err != nil {
				return err
			}
			return m.Add(model.Usage{}, model.Pricing{}, now)
		}
		took = 10 * time.Second
		if err := check(); err != nil || len(told) > 0 {
			t.Errorf("%s: after 10 s of 60: %v %v", set, err, told)
		}
		if s := m.Snapshot(start.Add(took + set)).ElapsedSec; s != 10 {
			t.Errorf("%s: %d s, want 10", set, s)
		}
		took = 61 * time.Second
		if err := check(); err == nil || !strings.Contains(err.Error(), "time") || len(told) != 1 {
			t.Errorf("%s: after 61 s of 60: %v %v", set, err, told)
		}
	}
}
