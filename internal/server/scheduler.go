package server

// The scheduler (PRD-063): starts prompts at the times people asked for. A
// slot is claimed with a compare-and-swap and saved to disk before anything
// starts, so it runs at most once whatever happens to the daemon after that.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// schedulePoll is the longest sleep, so a machine that was suspended
	// notices what it missed.
	schedulePoll = 30 * time.Second
	// scheduleGrace is how late a start still counts as on time.
	scheduleGrace = time.Minute
	// scheduleFailures in a row pause a schedule.
	scheduleFailures = 3
	// scheduleNext is how many coming slots a view shows.
	scheduleNext = 3
)

type scheduler struct {
	srv   *Server
	clock clock
	id    string // this process, the owner of the runs it claims
	zone  zone

	// tick is held while slots are claimed and runs started, one at a time.
	// recovered is set after the first: until then an unfinished run of
	// another process is one that died with it.
	tick      sync.Mutex
	recovered bool

	mu      sync.Mutex
	started bool
	closed  bool
	stop    func()
	at      time.Time
	busy    sync.WaitGroup
}

var _ api.Schedules = (*scheduler)(nil)

// newScheduler returns nil where sessions may not be started by themselves: a
// shared server never opens paths a caller names.
func newScheduler(s *Server, c clock) *scheduler {
	if s.ext == nil || !s.ext.localProjects {
		return nil
	}
	if c == nil {
		c = realClock{}
	}
	return &scheduler{srv: s, clock: c, id: core.NewID("scd_")}
}

// start begins with what was missed while the daemon was down.
func (h *scheduler) start() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.started = true
	h.mu.Unlock()
	h.adopt(context.Background())
	h.arm(0)
}

// close stops the timer, waits for a tick in progress and records the runs the
// stop is about to cut off.
func (h *scheduler) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	if h.stop != nil {
		h.stop()
		h.stop = nil
	}
	h.mu.Unlock()
	h.busy.Wait()
	h.tick.Lock()
	defer h.tick.Unlock()
	ctx := context.Background()
	list, err := h.mine(ctx)
	if err != nil {
		return
	}
	for _, s := range list {
		s = h.settle(ctx, s)
		if last := s.LastRun(); last != nil && last.Outcome == core.ScheduleRunRunning && last.Owner == h.id {
			h.finish(ctx, s, core.ScheduleRunInterrupted, "the daemon was stopped while it ran")
		}
	}
}

// arm runs a tick after d, or earlier if one is already due by then.
func (h *scheduler) arm(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.started || h.closed {
		return
	}
	at := h.clock.Now().Add(max(0, d))
	if h.stop != nil {
		if !h.at.After(at) {
			return
		}
		h.stop()
	}
	h.at = at
	h.stop = h.clock.AfterFunc(max(0, d), h.fire)
}

func (h *scheduler) fire() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.stop = nil
	h.busy.Add(1)
	h.mu.Unlock()
	defer h.busy.Done()
	if d, ok := h.runTick(context.Background()); ok {
		h.arm(d)
	}
}

func (h *scheduler) machine() string {
	if h.srv.Config == nil {
		return ""
	}
	return h.srv.Config.MachineID
}

// mine lists this machine's schedules.
func (h *scheduler) mine(ctx context.Context) ([]*core.Schedule, error) {
	all, err := h.srv.Store.ListSchedules(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, s := range all {
		if s.MachineID == h.machine() {
			out = append(out, s)
		}
	}
	return out, nil
}

// runTick handles every schedule once and says when to look again; ok is
// false when nothing is active or under way.
func (h *scheduler) runTick(ctx context.Context) (next time.Duration, ok bool) {
	h.tick.Lock()
	defer h.tick.Unlock()
	list, err := h.mine(ctx)
	if err != nil {
		slog.Warn("schedules: list", "err", err)
		return schedulePoll, true
	}
	defer func() { h.recovered = true }()
	next = schedulePoll
	for _, s := range list {
		s = h.step(ctx, s)
		last := s.LastRun()
		if s.Status != core.ScheduleActive && (last == nil || last.Finished()) {
			continue
		}
		ok = true
		if s.Status == core.ScheduleActive && s.NextAt != nil {
			// A slot that is due and deferred is tried again at the poll.
			if d := s.NextAt.Sub(h.clock.Now()); d > 0 && d < next {
				next = d
			}
		}
	}
	return next, ok
}

// step settles the schedule's last run and starts what is due. It returns the
// schedule as it now is.
func (h *scheduler) step(ctx context.Context, s *core.Schedule) *core.Schedule {
	s = h.settle(ctx, s)
	now := h.clock.Now()
	if last := s.LastRun(); last != nil && !last.Finished() {
		if last.Owner != h.id {
			return s // another process has it
		}
		if last.Outcome == core.ScheduleRunClaimed && s.Status == core.SchedulePaused {
			return h.finish(ctx, s, core.ScheduleRunCancelled, "paused before it started")
		}
		if last.Outcome == core.ScheduleRunClaimed && !h.srv.API.Draining() {
			// Claimed just before a crash, and nothing of it is known: it
			// starts now, with the ids it was given.
			a := &attempt{h: h, s: s, run: *last, now: now, claimed: true}
			a.start(ctx)
			return a.s
		}
		return s
	}
	if s.Status != core.ScheduleActive || s.NextAt == nil {
		return s
	}
	if s.NextAt.After(now) {
		return h.straighten(ctx, s, now)
	}
	if s.ExpiresAt != nil && now.After(*s.ExpiresAt) {
		if s.Reminder != "" {
			_ = h.Delete(ctx, s.ID)
			return &core.Schedule{Status: core.ScheduleEnded}
		}
		return h.halt(ctx, s, core.ScheduleEnded, "expired")
	}
	if s, skipped := h.skipClosed(ctx, s, now); skipped {
		return s
	}
	if h.srv.API.Draining() {
		return s
	}
	slot, _, late := s.Due(now, scheduleGrace, h.zone.now())
	a := h.attempt(s, now)
	a.run.Slot, a.run.Missed = slot, late
	if s.At != nil {
		a.run.Slot = *s.At // NextAt is a later try's
	}
	a.start(ctx)
	return a.s
}

// straighten moves the next slot after the computer's clock was set back or its
// time zone changed. While neither happens, the next slot seen from now is the
// stored one until it has come.
func (h *scheduler) straighten(ctx context.Context, s *core.Schedule, now time.Time) *core.Schedule {
	next, ok := s.NextSlot(now, h.zone.now())
	if !ok || next.Equal(*s.NextAt) || slices.ContainsFunc(s.Runs, func(r core.ScheduleRun) bool { return !r.Manual && r.Slot.Equal(next) }) {
		return s // or it ran already, and the clock went back over it
	}
	slog.Info("schedule: the clock or the time zone changed", "schedule_id", s.ID, "was", s.NextAt, "next", next)
	was := *s.NextAt
	return h.amend(ctx, s, func(c *core.Schedule) bool {
		if c.Status != core.ScheduleActive || c.NextAt == nil || !c.NextAt.Equal(was) {
			return false
		}
		c.NextAt = &next
		return true
	})
}

// targetGone says why the schedule cannot run any more, "" when it can. A
// store that cannot answer is no reason.
func (h *scheduler) targetGone(ctx context.Context, s *core.Schedule) string {
	if s.SessionID != "" {
		if _, err := h.srv.Store.GetSession(ctx, s.SessionID); errors.Is(err, store.ErrNotFound) {
			return "session " + s.SessionID + " was deleted"
		}
		return ""
	}
	if fi, err := os.Stat(s.ProjectDir); err != nil || !fi.IsDir() {
		return "folder " + s.ProjectDir + " is missing"
	}
	return ""
}

// attempt is one run on its way to a start.
type attempt struct {
	h       *scheduler
	s       *core.Schedule
	run     core.ScheduleRun
	now     time.Time
	claimed bool
}

func (h *scheduler) attempt(s *core.Schedule, now time.Time) *attempt {
	return &attempt{h: h, s: s, now: now, run: core.ScheduleRun{Slot: now, Outcome: core.ScheduleRunClaimed, Owner: h.id,
		TaskID: core.NewID(core.PrefixTask), SessionID: firstNonEmpty(s.SessionID, core.NewID(core.PrefixSession))}}
}

// claim records the run and moves the schedule to its next slot, in one
// compare-and-swap that only one scheduler can win. It is on disk before
// anything starts: a crash in between must not repeat the slot.
func (a *attempt) claim(ctx context.Context) error {
	if a.claimed {
		return nil
	}
	s, err := a.h.update(ctx, a.s, func(c *core.Schedule) {
		c.AddRun(a.run)
		if a.run.Manual {
			return
		}
		c.NextAt = nil
		if next, ok := c.NextSlot(a.now, a.h.zone.now()); ok {
			c.NextAt = &next
			return
		}
		c.Status, c.StatusReason = core.ScheduleEnded, "expired"
		if !c.Repeats() {
			c.StatusReason = "ran once"
		}
	})
	if err != nil {
		return err
	}
	a.s, a.claimed = s, true
	if err := a.h.save(); err != nil {
		return errs.Errorf("save the claim: %w", err)
	}
	return nil
}

// start runs the attempt. Nothing is claimed when its session is busy or
// another scheduler took the slot; anything else that goes wrong is the run's
// outcome.
func (a *attempt) start(ctx context.Context) {
	h := a.h
	if reason := h.targetGone(ctx, a.s); reason != "" {
		if a.s.Reminder != "" {
			_ = h.Delete(ctx, a.s.ID)
			a.s = &core.Schedule{Status: core.ScheduleEnded}
			return
		}
		if a.claimed {
			a.s = h.finish(ctx, a.s, core.ScheduleRunFailed, reason)
		}
		if a.s.Status == core.ScheduleActive {
			a.s = h.halt(ctx, a.s, core.SchedulePaused, reason)
		}
		return
	}
	var err error
	if a.s.SessionID == "" {
		err = a.startNew(ctx)
	} else {
		err = a.startIn(ctx)
	}
	switch {
	case !a.claimed:
		if err != nil && !errors.Is(err, errSessionBusy) && !errors.Is(err, store.ErrConflict) && !errors.Is(err, store.ErrNotFound) {
			slog.Warn("schedule: claim", "schedule_id", a.s.ID, "err", err)
		}
	case errors.Is(err, errSessionBusy): // claimed before a crash: it waits
	case err != nil:
		a.s = h.finish(ctx, a.s, core.ScheduleRunFailed, "could not start: "+err.Error())
	default:
		a.s = h.amend(ctx, a.s, func(c *core.Schedule) bool {
			r := findRun(c, a.run.TaskID)
			if r == nil || r.Finished() {
				return false
			}
			at := a.now.UTC()
			r.Outcome, r.StartedAt = core.ScheduleRunRunning, &at
			return true
		})
		if err := h.save(); err != nil {
			slog.Warn("schedule: save the start", "schedule_id", a.s.ID, "err", err)
		}
		slog.Info("schedule: run started", "schedule_id", a.s.ID, "name", a.s.Name, "session_id", a.run.SessionID, "task_id", a.run.TaskID, "missed", a.run.Missed)
		a.s = h.settle(ctx, a.s) // it may have failed at once
	}
}

func (a *attempt) startNew(ctx context.Context) error {
	if err := a.claim(ctx); err != nil {
		return err
	}
	s, mode := a.s, a.s.PermissionMode
	perms, err := taskPermissionSettings(&core.Task{Metadata: map[string]string{ProjectDirKey: s.ProjectDir}})
	if err != nil {
		return err
	}
	if d, _ := core.ParsePermissionMode(perms.DefaultMode); mode == "" && d == core.PermBypass {
		mode = core.PermAuto // bypassPermissions has to be named by the schedule itself
	}
	_, err = (&spawner{exec: a.h.srv.executor}).spawnHere(ctx,
		runtime.SpawnRequest{Prompt: a.prompt(), Name: s.Name, Model: s.Model, Effort: s.Effort, PermissionMode: string(mode), Isolation: s.Isolation},
		spawnHow{dir: s.ProjectDir, meta: a.meta(), taskID: a.run.TaskID, sessionID: a.run.SessionID, edit: a.limit})
	return err
}

// startIn starts the run in the schedule's own session once that is idle; the
// check, the claim and the task are one step under the session's gate.
func (a *attempt) startIn(ctx context.Context) error {
	srv, sid := a.h.srv, a.s.SessionID
	sess, err := srv.Store.GetSession(ctx, sid)
	if err != nil {
		return err
	}
	tasks, _, err := srv.turns.idle(ctx, sid)
	if err != nil {
		return err
	}
	r := &recipient{Recipient: runtime.Recipient{Name: sess.Title, SessionID: sid}, agentID: sess.AgentID, last: clientTask(tasks)}
	if r.last == nil && len(tasks) > 0 {
		r.last = tasks[len(tasks)-1]
	}
	if r.last, _, _, err = standing(r.last, tasks); err != nil {
		return err
	}
	_, err = srv.executor.startTurnWith(ctx, r, a.prompt(), a.s.ID, turnStart{
		taskID: a.run.TaskID,
		extra:  a.meta(),
		admit: func() error {
			if _, idle, err := srv.turns.idle(ctx, sid); err != nil {
				return err
			} else if !idle {
				return errSessionBusy
			}
			if a.s.ModeCeiling != "" { // no workflow is at work whose phases a choice was for
				srv.modes.ClearCeilingOverride(sid)
			}
			return a.claim(ctx)
		},
		edit: func(t *core.Task) {
			a.limit(t)
			if a.s.Reminder != "" && r.last != nil {
				asOwnTurn(t, r.last, a.s.ID)
			} else if r.last != nil {
				for _, k := range carriedKeys {
					if v := r.last.Metadata[k]; v != "" {
						t.Metadata[k] = v
					}
				}
			}
			keepLimits(t, a.s)
			if _, set := srv.modes.Get(sid); set {
				t.Execution.PermissionMode = "" // the session's current one
			}
		},
	})
	return err
}

func (a *attempt) prompt() string {
	if a.run.Manual || a.s.Reminder != "" || a.now.Sub(a.run.Slot) <= scheduleGrace {
		return a.s.Prompt
	}
	return a.s.LatePrompt(a.run.Slot, a.now, a.h.zone.now())
}

// meta marks the task: nobody is there to answer or approve, and nobody wakes
// it for its background agents.
func (a *attempt) meta() map[string]string {
	return map[string]string{core.MetaSchedule: a.s.ID, InteractiveKey: "false", NoApprovalQueueKey: "true", "await_background_agents": "true"}
}

func (a *attempt) limit(t *core.Task) {
	if a.s.MaxTurns > 0 {
		t.Execution.MaxTurns = a.s.MaxTurns
	}
	if a.s.MaxRuntime > 0 {
		t.Execution.MaxRuntimeSec = a.s.MaxRuntime
	}
	if a.s.MaxBudget > 0 {
		t.Execution.MaxBudgetUSD = a.s.MaxBudget
	}
}

func findRun(s *core.Schedule, taskID string) *core.ScheduleRun {
	for i := range s.Runs {
		if s.Runs[i].TaskID == taskID {
			return &s.Runs[i]
		}
	}
	return nil
}

// settle records how the last run ended, if it did. A run that any trace of
// is known without its task running here was cut off: it is interrupted, never
// started again.
func (h *scheduler) settle(ctx context.Context, s *core.Schedule) *core.Schedule {
	run := s.LastRun()
	if run == nil || run.Finished() || h.srv.executor.Tracked(run.TaskID) {
		return s
	}
	const cut = "the daemon stopped while it ran"
	t, err := h.srv.Store.GetTask(ctx, run.TaskID)
	if run.Owner != h.id && (err != nil || !t.State.Terminal()) {
		if h.recovered {
			return s // alive in another process, as far as can be told
		}
		taskID := run.TaskID
		adopted, uerr := h.update(ctx, s, func(c *core.Schedule) { findRun(c, taskID).Owner = h.id })
		if uerr != nil {
			return s
		}
		s, run = adopted, adopted.LastRun()
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		// A kill can lose the task's record while its events, written at
		// once, show that it ran.
		evs, err := h.srv.Store.ListEvents(ctx, run.TaskID, 0, 1)
		if err != nil {
			slog.Warn("schedule: read a run's events", "schedule_id", s.ID, "task_id", run.TaskID, "err", err)
			return s
		}
		if len(evs) == 0 && run.Outcome == core.ScheduleRunClaimed {
			return s
		}
		return h.finish(ctx, s, core.ScheduleRunInterrupted, cut+", or its session was deleted")
	case err != nil:
		slog.Warn("schedule: read a run's task", "schedule_id", s.ID, "task_id", run.TaskID, "err", err)
		return s
	case store.Interrupted(t):
		return h.finish(ctx, s, core.ScheduleRunInterrupted, cut)
	case t.State == core.TaskCompleted:
		return h.finish(ctx, s, core.ScheduleRunCompleted, "")
	case t.State == core.TaskCancelled:
		return h.finish(ctx, s, core.ScheduleRunCancelled, t.Error)
	case t.State.Terminal():
		return h.finish(ctx, s, core.ScheduleRunFailed, t.Error)
	}
	// Not terminal and not running here: free its session.
	h.srv.executor.fail(ctx, t, errors.New(cut))
	return h.finish(ctx, s, core.ScheduleRunInterrupted, cut)
}

// finish records the last run's outcome and pauses a schedule that keeps
// failing.
func (h *scheduler) finish(ctx context.Context, s *core.Schedule, outcome, reason string) *core.Schedule {
	taskID := s.LastRun().TaskID
	var shells []string
	for _, sh := range h.srv.shells.List(s.LastRun().SessionID) {
		if sh.TaskID == taskID && sh.Background && sh.State == runtime.ShellRunning {
			shells = append(shells, sh.ID+" ("+capText(sh.Title(), 200)+")")
		}
	}
	away := false // a provider that is down for a while is no fault of the schedule
	if outcome == core.ScheduleRunFailed {
		failure, _ := workflowHost{h.srv}.Failure(ctx, taskID)
		away = model.Passes(failure)
	}
	again := away && h.didNothing(ctx, taskID)
	s = h.amend(ctx, s, func(c *core.Schedule) bool {
		r := findRun(c, taskID)
		if r == nil || r.Finished() {
			return false
		}
		now := h.clock.Now().UTC()
		r.Outcome, r.Reason, r.FinishedAt, r.Shells = outcome, capText(reason, 500), &now, shells
		switch outcome {
		case core.ScheduleRunCompleted:
			c.Failures = 0
		case core.ScheduleRunFailed:
			if !away {
				c.Failures++
			}
		}
		if again && c.At != nil && !r.Manual && c.Status == core.ScheduleEnded {
			// Each wait is as long as all before it: ten tries in the day.
			next := now.Add(min(max(now.Sub(r.Slot), scheduleRetryMin), scheduleRetryMax))
			if next.Sub(r.Slot) <= scheduleRetryFor {
				c.Status, c.StatusReason, c.NextAt = core.ScheduleActive, "", &next
			} else {
				c.StatusReason = "its provider was away for a day"
			}
		}
		if c.Failures >= scheduleFailures && c.Status == core.ScheduleActive {
			c.Status, c.NextAt = core.SchedulePaused, nil
			c.StatusReason = fmt.Sprintf("%d failures in a row; the last: %s", c.Failures, r.Reason)
		}
		return true
	})
	if err := h.save(); err != nil {
		slog.Warn("schedule: save an outcome", "schedule_id", s.ID, "err", err)
	}
	if s.Reminder != "" && s.Status == core.ScheduleEnded {
		_ = h.Delete(ctx, s.ID)
	}
	return s
}

// A prompt for one time is sent again while its provider is away.
const (
	scheduleRetryMin = 15 * time.Minute
	scheduleRetryMax = 4 * time.Hour
	scheduleRetryFor = 24 * time.Hour
)

// didNothing reports that a run failed before it called a tool: only then may
// its prompt run a second time.
func (h *scheduler) didNothing(ctx context.Context, taskID string) bool {
	evs, err := h.srv.Store.ListEvents(ctx, taskID, 0, 0)
	return err == nil && !slices.ContainsFunc(evs, func(e *core.Event) bool { return strings.HasPrefix(e.Type, "tool.") })
}

// halt pauses or ends a schedule.
func (h *scheduler) halt(ctx context.Context, s *core.Schedule, status core.ScheduleStatus, reason string) *core.Schedule {
	slog.Info("schedule: "+string(status), "schedule_id", s.ID, "name", s.Name, "reason", reason)
	return h.amend(ctx, s, func(c *core.Schedule) bool {
		if c.Status == core.ScheduleEnded {
			return false
		}
		c.Status, c.StatusReason, c.NextAt = status, reason, nil
		return true
	})
}

// update applies fn to s if nobody changed it since it was read.
func (h *scheduler) update(ctx context.Context, s *core.Schedule, fn func(*core.Schedule)) (*core.Schedule, error) {
	c := s.Clone()
	fn(c)
	c.Version, c.UpdatedAt = s.Version+1, h.clock.Now().UTC()
	if err := h.srv.Store.UpdateSchedule(ctx, c, s.Version); err != nil {
		return nil, err
	}
	h.srv.API.PublishNotification(api.Notification{Type: "schedule.changed", ScheduleID: c.ID, State: string(c.Status)})
	return c, nil
}

// amend is update that reads the schedule again when it was changed
// meanwhile. fn returns false to leave it as it is.
func (h *scheduler) amend(ctx context.Context, s *core.Schedule, fn func(*core.Schedule) bool) *core.Schedule {
	for range 10 {
		if !fn(s.Clone()) {
			return s
		}
		c, err := h.update(ctx, s, func(c *core.Schedule) { fn(c) })
		if err == nil {
			return c
		}
		if errors.Is(err, store.ErrConflict) {
			if s, err = h.srv.Store.GetSchedule(ctx, s.ID); err == nil {
				continue
			}
		}
		if !errors.Is(err, store.ErrNotFound) { // removed meanwhile: nothing to record
			slog.Warn("schedule: update", "err", err)
		}
		break
	}
	if s == nil { // removed: nothing more happens to it
		return &core.Schedule{Status: core.ScheduleEnded}
	}
	return s
}

// save writes the state file now rather than at the next autosave.
//
//go:noinline
func (h *scheduler) save() error {
	if m, ok := h.srv.Store.(interface{ Save() error }); ok {
		return m.Save()
	}
	return nil
}

// taskEnded looks at a schedule's run as soon as it is over.
func (h *scheduler) taskEnded(t *core.Task) {
	if h != nil && t.Metadata[core.MetaSchedule] != "" {
		h.arm(0)
	}
}

//go:noinline
func (h *scheduler) view(s *core.Schedule) *core.ScheduleView {
	return s.View(scheduleNext, h.zone.now())
}

// Create implements api.Schedules.
func (h *scheduler) Create(ctx context.Context, in core.ScheduleRequest, dryRun bool) (*core.ScheduleView, error) {
	s, err := core.NewSchedule(in, h.clock.Now(), h.zone.now())
	if err != nil {
		return nil, err
	}
	s.MachineID = h.machine()
	if s.SessionID != "" {
		sess, err := h.srv.Store.GetSession(ctx, s.SessionID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && sess.Remote != nil) {
			return nil, errs.Errorf("%w: no session %s on this machine", core.ErrInvalidSchedule, s.SessionID)
		}
		if err != nil {
			return nil, err
		}
	}
	h.tick.Lock()
	defer h.tick.Unlock()
	list, err := h.mine(ctx)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, o := range list {
		if o.Status != core.ScheduleEnded && o.Reminder == "" {
			n++
		}
	}
	if n >= core.MaxSchedules && s.Reminder == "" {
		return nil, errs.Errorf("%w: there are %d schedules already, the most there may be; remove one first", core.ErrInvalidSchedule, n)
	}
	if dryRun {
		return h.view(s), nil
	}
	if err := h.srv.Store.CreateSchedule(ctx, s); err != nil {
		return nil, err
	}
	if err := h.save(); err != nil {
		slog.Warn("schedule: save", "schedule_id", s.ID, "err", err)
	}
	slog.Info("schedule: created", "schedule_id", s.ID, "name", s.Name, "when", s.When(), "session_id", s.SessionID, "project_dir", s.ProjectDir, "permission_mode", string(s.PermissionMode))
	h.srv.API.PublishNotification(api.Notification{Type: "schedule.changed", ScheduleID: s.ID, State: string(s.Status)})
	h.arm(0)
	return h.view(s), nil
}

// List implements api.Schedules.
func (h *scheduler) List(ctx context.Context) ([]*core.ScheduleView, error) {
	list, err := h.mine(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*core.ScheduleView, 0, len(list))
	for _, s := range list {
		out = append(out, h.view(h.told(ctx, s)))
	}
	return out, nil
}

// Get implements api.Schedules.
func (h *scheduler) Get(ctx context.Context, id string) (*core.ScheduleView, error) {
	s, err := h.get(ctx, id)
	if err != nil {
		return nil, err
	}
	return h.view(h.told(ctx, s)), nil
}

func (h *scheduler) get(ctx context.Context, id string) (*core.Schedule, error) {
	s, err := h.srv.Store.GetSchedule(ctx, id)
	if err == nil && s.MachineID != h.machine() {
		err = errs.Errorf("schedule %s belongs to machine %s: %w", id, s.MachineID, store.ErrNotFound)
	}
	return s, err
}

// Delete implements api.Schedules: a run under way goes on, and the sessions
// it made stay.
func (h *scheduler) Delete(ctx context.Context, id string) error {
	if _, err := h.get(ctx, id); err != nil {
		return err
	}
	if err := h.srv.Store.DeleteSchedule(ctx, id); err != nil {
		return err
	}
	h.srv.API.PublishNotification(api.Notification{Type: "schedule.changed", ScheduleID: id, State: "deleted"})
	return h.save()
}

// change applies a person's action, reading again if a run changed it.
func (h *scheduler) change(ctx context.Context, id string, fn func(*core.Schedule) error) (*core.ScheduleView, error) {
	for {
		s, err := h.get(ctx, id)
		if err != nil {
			return nil, err
		}
		if err := fn(s.Clone()); err != nil {
			return nil, err
		}
		c, err := h.update(ctx, s, func(c *core.Schedule) { _ = fn(c) })
		if errors.Is(err, store.ErrConflict) && ctx.Err() == nil {
			continue
		}
		if err != nil {
			return nil, err
		}
		h.arm(0)
		return h.view(c), h.save()
	}
}

func scheduleConflict(format string, args ...any) error {
	return api.NewError(http.StatusConflict, "conflict", fmt.Sprintf(format, args...))
}

// Pause implements api.Schedules.
func (h *scheduler) Pause(ctx context.Context, id string) (*core.ScheduleView, error) {
	return h.change(ctx, id, func(s *core.Schedule) error {
		if s.Status == core.ScheduleEnded {
			return scheduleConflict("the schedule has ended (%s)", s.StatusReason)
		}
		s.Status, s.StatusReason, s.NextAt = core.SchedulePaused, "paused by you", nil
		return nil
	})
}

// Resume implements api.Schedules: it goes on from the next slot to come.
func (h *scheduler) Resume(ctx context.Context, id string) (*core.ScheduleView, error) {
	return h.change(ctx, id, func(s *core.Schedule) error {
		switch s.Status {
		case core.ScheduleActive:
			return nil
		case core.ScheduleEnded:
			return scheduleConflict("the schedule has ended (%s); add it again", s.StatusReason)
		}
		next, ok := s.NextSlot(h.clock.Now(), h.zone.now())
		if !ok {
			return scheduleConflict("the schedule has no time left to run at; add it again")
		}
		s.Status, s.StatusReason, s.NextAt, s.Failures = core.ScheduleActive, "", &next, 0
		return nil
	})
}

// RunNow implements api.Schedules: a run now, which leaves next_at alone.
func (h *scheduler) RunNow(ctx context.Context, id string) (*core.ScheduleView, error) {
	h.tick.Lock()
	defer h.tick.Unlock()
	s, err := h.get(ctx, id)
	if err != nil {
		return nil, err
	}
	s = h.settle(ctx, s)
	if last := s.LastRun(); last != nil && !last.Finished() {
		return nil, scheduleConflict("its last run is still going (session %s)", last.SessionID)
	}
	if h.srv.API.Draining() {
		return nil, api.NewError(http.StatusServiceUnavailable, "daemon_handover", "the daemon is switching to another version; retry shortly")
	}
	if reason := h.targetGone(ctx, s); reason != "" {
		return nil, scheduleConflict("%s", reason)
	}
	a := h.attempt(s, h.clock.Now())
	a.run.Manual = true
	a.start(ctx)
	if !a.claimed {
		return nil, scheduleConflict("it did not start: its session is busy, or the schedule was changed just now")
	}
	h.arm(0)
	return h.view(a.s), nil
}

// Active implements api.Schedules.
func (h *scheduler) Active(ctx context.Context) (n int, next time.Time) {
	if h == nil {
		return 0, next
	}
	list, err := h.mine(ctx)
	if err != nil {
		return 1, next // unknown: do not let the daemon go
	}
	for _, s := range list {
		if s.Status != core.ScheduleActive || s.Reminder != "" && !h.open(ctx, s.SessionID) {
			continue
		}
		n++
		if s.NextAt != nil && (next.IsZero() || s.NextAt.Before(next)) {
			next = *s.NextAt
		}
	}
	return n, next
}
