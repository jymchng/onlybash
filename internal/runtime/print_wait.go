package runtime

import (
	"context"
	"strconv"
	"time"
)

// WaitCeilingKey is the task metadata with how many milliseconds a print-mode
// run waits for background work after its latest answer; 0 or none for ever.
const WaitCeilingKey = "background_wait_ms"

func waitCeiling(cfg *Config) time.Duration {
	ms, err := strconv.ParseInt(cfg.Task.Metadata[WaitCeilingKey], 10, 64)
	if err != nil || ms <= 0 || ms > int64(1<<62)/int64(time.Millisecond) || cfg.Task.ParentTaskID != "" || cfg.StopWaiting == nil {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// waitWithin is Shells.waitNews up to the ceiling. Then the work that is left
// is stopped and the run ends with the answer it has. A command that the
// conversation itself runs is waited for longer: it has its own time limit.
func (e *EngineImpl) waitWithin(ctx context.Context, cfg *Config, st *runState) bool {
	id, most := cfg.Session.ID, waitCeiling(cfg)
	if most == 0 {
		return cfg.Shells.waitNews(ctx, id, cfg.Task.ID)
	}
	within, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	switch {
	case cfg.Shells.waitNews(within, id, cfg.Task.ID):
		return true
	case ctx.Err() != nil || within.Err() == nil:
		return false
	case cfg.Shells.Awaited(id) > cfg.Shells.RunningAgents(id):
		return cfg.Shells.waitNews(ctx, id, cfg.Task.ID)
	}
	if names := cfg.StopWaiting(ctx); len(names) > 0 {
		st.stopped = append(st.stopped, names...)
		e.emit(cfg, "run.waited", map[string]any{"stopped": names, "after_ms": most.Milliseconds()})
	}
	return false
}
