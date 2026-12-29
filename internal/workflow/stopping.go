package workflow

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// What a person stops stays stopped, whatever the store does. A cancel or a
// pause is noted (StopNotes) before it is stored, applies in this process at
// once, and is stored again until the store takes it. The next daemon follows
// the note, so a run whose cancel the store never got does not go on.

// stopSaveWait is how long a stop waits for the store before it stops the run
// all the same.
const stopSaveWait = 2 * time.Second

// StopNotes keeps stops outside the store. state is WorkflowCancelled or
// WorkflowPaused.
type StopNotes interface {
	Keep(runID string, state core.WorkflowRunState) error
	Drop(runID string)
	// Noted is the state a run was stopped in, "" for none.
	Noted(runID string) (core.WorkflowRunState, error)
}

// unstored means that a run is stopped, but not stored as such yet.
type unstored struct {
	kept bool // the next daemon knows of it all the same
	err  error
}

func (e *unstored) Error() string {
	why := e.err.Error()
	if reason, remedy := disk.Why(e.err); reason != "" {
		why = reason + " (please " + remedy + ")"
	} else if errors.Is(e.err, context.DeadlineExceeded) {
		why = "the store does not answer"
	}
	if e.kept {
		return why + ". OnlyBash goes on trying, and a restart does not start it again."
	}
	return why + ". OnlyBash goes on trying. Until that is done, do not stop OnlyBash or this computer: the run could go on then."
}

// stopped is the answer to a stop: err is what storeStopLocked said.
func stopped(run *core.WorkflowRun, err error) *core.WorkflowRun {
	if err != nil {
		run.Unsaved = "The run is " + string(run.State) + ", but that could not be stored: " + err.Error()
	}
	return run
}

// storeStopLocked notes and stores a stop that a.run has already (a.mu held). A
// run that another daemon took over is an error; everything else stops it.
func (d *Driver) storeStopLocked(a *active) error {
	var noted error
	if d.opts.Stops != nil {
		if noted = d.opts.Stops.Keep(a.run.ID, a.run.State); noted != nil {
			slog.Warn("workflow: note a stop", "run", a.run.ID, "err", noted)
		}
	}
	err := d.stopStoredLocked(a)
	if err == nil || errors.Is(err, ErrOwnerConflict) {
		return err
	}
	slog.Warn("workflow: store a stop; trying again", "run", a.run.ID, "err", err)
	a.unstored = true
	return &unstored{kept: d.opts.Stops != nil && noted == nil, err: err}
}

// stopStoredLocked stores the run, on disk where the store is a file, and
// takes the note away.
func (d *Driver) stopStoredLocked(a *active) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(d.ctx), stopSaveWait)
	defer cancel()
	if err := d.saveWithinLocked(ctx, a, false); err != nil {
		if errors.Is(err, ErrOwnerConflict) && d.opts.Stops != nil {
			d.opts.Stops.Drop(a.run.ID)
		}
		return err
	}
	if m, ok := d.opts.Store.(interface{ Save() error }); ok {
		if err := m.Save(); err != nil {
			return err
		}
	}
	a.unstored = false
	if d.opts.Stops != nil {
		d.opts.Stops.Drop(a.run.ID)
	}
	return nil
}

// storeStops tries again what could not be stored.
func (d *Driver) storeStops() {
	for _, a := range d.all() {
		a.mu.Lock()
		if a.unstored && !a.lost {
			if err := d.stopStoredLocked(a); err != nil {
				slog.Warn("workflow: store a stop; trying again", "run", a.run.ID, "err", err)
			}
		}
		a.mu.Unlock()
	}
}

// UnstoredStops counts the stops that the store has not taken yet.
func (d *Driver) UnstoredStops() (n int) {
	if d == nil {
		return 0
	}
	for _, a := range d.all() {
		a.mu.Lock()
		if a.unstored && !a.lost {
			n++
		}
		a.mu.Unlock()
	}
	return n
}

// followNote makes a run what the person made of it before the daemon that had
// it went away.
func (d *Driver) followNote(claim *core.WorkflowRun, now time.Time) (noted bool, err error) {
	if d.opts.Stops == nil {
		return false, nil
	}
	state, err := d.opts.Stops.Noted(claim.ID)
	if err != nil {
		return false, errs.Errorf("read the noted stops: %w", err)
	}
	switch state {
	case core.WorkflowCancelled:
		claim.State, claim.PauseReason, claim.FinishedAt = state, "", &now
	case core.WorkflowPaused:
		if claim.State == core.WorkflowRunning {
			claim.State, claim.PauseReason = state, "person"
		}
	default:
		return false, nil
	}
	return true, nil
}
