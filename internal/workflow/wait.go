package workflow

import (
	"context"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A run whose provider is away, or limits it, waits and goes on by itself: it
// works for hours while nobody looks (card #505).

const (
	// waitLook is the longest sleep, so a computer that slept notices the time.
	waitLook = 10 * time.Second
	// waitSpare lets the provider's clock be a little behind.
	waitSpare = 2 * time.Second
	// maxWait is the longest time between two tries. After maxWaits in a row,
	// about a day, the person has to say when.
	maxWait  = 30 * time.Minute
	maxWaits = 50
)

// SettingNoWait, "true" in a run's settings, is for a run whose client leaves
// when it pauses: it must not go on unseen.
const SettingNoWait = "goal_flow_headless"

// failureHost is a Host that knows why a task's provider gave no answer.
type failureHost interface {
	Failure(ctx context.Context, taskID string) (failure string, retryAt time.Time)
}

// waitLocked sets when a run that v paused goes on by itself (a.mu held).
func (d *Driver) waitLocked(a *active, v Verdict) {
	r := a.run
	r.ResumeAt = nil
	if !v.Wait || r.Settings[SettingNoWait] == "true" {
		return
	}
	if r.Waits++; r.Waits > maxWaits {
		return
	}
	now := d.opts.Clock()
	at := now.Add(min(maxWait, time.Minute<<min(r.Waits-1, 10)))
	if v.After.After(now) {
		at = v.After.Add(waitSpare)
	}
	r.ResumeAt = &at
}

// goOnLocked takes up a run whose wait is over (a.mu held).
func (d *Driver) goOnLocked(a *active) bool {
	r := a.run
	if r.State != core.WorkflowPaused || r.ResumeAt == nil || d.opts.Clock().Before(*r.ResumeAt) {
		return false
	}
	next, err := r.State.TransitionTo(core.WorkflowRunning)
	if err != nil {
		return false
	}
	reason, detail, at := r.PauseReason, r.PauseDetail, r.ResumeAt
	r.State, r.PauseReason, r.PauseDetail, r.ResumeAt = next, "", "", nil
	if err := d.saveLocked(a, false); err != nil {
		later := at.Add(time.Minute)
		r.State, r.PauseReason, r.PauseDetail, r.ResumeAt = core.WorkflowPaused, reason, detail, &later
		return false
	}
	slog.Info("workflow: goes on after a wait", "run", r.ID, "reason", reason, "waits", r.Waits)
	d.notifyLocked(a, "workflow.resumed")
	return true
}

// Waiting counts the runs that go on by themselves: only a daemon that runs
// can do that.
func (d *Driver) Waiting() int {
	n := 0
	for _, a := range d.all() {
		a.mu.Lock()
		if !a.lost && a.run.State == core.WorkflowPaused && a.run.ResumeAt != nil {
			n++
		}
		a.mu.Unlock()
	}
	return n
}
