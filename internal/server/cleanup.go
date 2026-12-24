package server

// Old conversations are deleted after the days the person set
// (cleanupPeriodDays, card #286). Without the setting nothing ever is. This
// removes people's data, so whatever is unclear keeps it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	cleanupEvery = 24 * time.Hour
	cleanupTick  = time.Hour       // how often the clock and the open conversations are noted
	cleanupDelay = 2 * time.Minute // after the start, whose work comes first
	// clockGap is how long the daemon may not have run before the time in
	// between is doubted, and clockProof how long it is.
	clockGap   = 25 * time.Hour
	clockProof = 24 * time.Hour
)

// cleanupClock is the file cleanup.json: what was seen of the clock since the
// setting has its value. A clock that jumped makes every conversation look
// old, and a computer that was off looks the same.
type cleanupClock struct {
	Days int       `json:"days"`
	Seen time.Time `json:"seen"` // the last look
	// The clock went from From to To unseen; a zero From says that nothing
	// is known from before To.
	From time.Time `json:"from,omitzero"`
	To   time.Time `json:"to"`
}

// next is the record after a look at now, and the time to go by: now, or for
// a day after a gap the time as if the gap had not been. It is zero when
// nothing may be deleted: for a day after the setting got its value or the
// clock went back.
func (k cleanupClock) next(now time.Time, days int) (cleanupClock, time.Time) {
	switch {
	case k.Days != days || k.Seen.IsZero() || k.To.IsZero() || k.To.After(now) || now.Before(k.Seen.Add(-5*time.Minute)):
		k = cleanupClock{Days: days, To: now}
	case now.Sub(k.Seen) > clockGap:
		if now.Sub(k.To) >= clockProof {
			k.From = k.Seen
		}
		k.To = now
	}
	k.Seen = now
	switch since := now.Sub(k.To); {
	case since >= clockProof:
		return k, now
	case k.From.IsZero():
		return k, time.Time{}
	default:
		return k, k.From.Add(since)
	}
}

// cleanupTime reads the setting and says which time to go by, zero with the
// reason when nothing may be deleted. note records the look at the clock.
func (s *Server) cleanupTime(now time.Time, note bool) (days int, at time.Time, waiting string) {
	days, err := config.CleanupDays()
	if err != nil {
		return 0, time.Time{}, "the settings cannot be used: " + err.Error()
	}
	if days == 0 {
		return 0, time.Time{}, ""
	}
	root, err := s.DataDir()
	if err != nil {
		return days, time.Time{}, err.Error()
	}
	path := filepath.Join(root, "cleanup.json")
	var k cleanupClock
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &k) != nil {
		k = cleanupClock{}
	}
	k, at = k.next(now, days)
	if note {
		b, _ := json.Marshal(k)
		tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
		err := os.WriteFile(tmp, b, 0o600)
		if err == nil {
			err = os.Rename(tmp, path)
		}
		if err != nil {
			_ = os.Remove(tmp)
			return days, time.Time{}, "the time cannot be noted: " + err.Error()
		}
	}
	if at.IsZero() {
		waiting = "the first deletion is a day after the setting is first seen, at " + k.To.Add(clockProof).Local().Format("2006-01-02 15:04") + " or later"
	}
	return days, at, waiting
}

// StartCleanup deletes old conversations soon after the start and once a day,
// until ctx ends or the server closes.
func (s *Server) StartCleanup(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.closers = append(s.closers, func() error { cancel(); <-done; return nil })
	go func() {
		defer close(done)
		wait := time.NewTimer(cleanupDelay)
		defer wait.Stop()
		var last time.Time // with the monotonic clock: no jump of the wall's counts
		for {
			select {
			case <-ctx.Done():
				return
			case <-wait.C:
			}
			for _, id := range s.API.Viewed() {
				s.noteUse(id)
			}
			if last.IsZero() || time.Since(last) >= cleanupEvery {
				last = time.Now()
				s.cleanUp(ctx, time.Now())
			} else {
				s.cleanupTime(time.Now(), true)
			}
			wait.Reset(cleanupTick)
		}
	}()
}

// noteUse marks a conversation as used now although nothing was asked: it is
// open in a terminal. The folder's date outlives this server and is seen by
// others that share the folder.
func (s *Server) noteUse(id string) {
	if dir, ok := s.sessionFolder(id); ok {
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
	}
}

func (s *Server) sessionFolder(id string) (string, bool) {
	root, err := s.DataDir()
	if err != nil || id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", false
	}
	return filepath.Join(root, "sessions", id), true
}

// cleaning is one look at which conversations are old.
type cleaning struct {
	s         *Server
	now       time.Time
	before    time.Time
	schedules []*core.Schedule
}

func (s *Server) newCleaning(ctx context.Context, now, at time.Time, days int) (*cleaning, []*core.Session, error) {
	c := &cleaning{s: s, now: now, before: at.Add(-time.Duration(days) * 24 * time.Hour)}
	var err error
	if c.schedules, err = s.Store.ListSchedules(ctx); err != nil {
		return nil, nil, fmt.Errorf("the schedules cannot be read: %w", err)
	}
	list, err := s.Store.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return nil, nil, fmt.Errorf("the conversations cannot be read: %w", err)
	}
	for _, x := range list {
		if x.Remote == nil && lastOf(x).After(now.Add(time.Hour)) {
			return nil, nil, fmt.Errorf("conversation %s has a date in the future, so the clock cannot be trusted", x.ID)
		}
	}
	return c, list, nil
}

func newest(ts ...time.Time) time.Time { return slices.MaxFunc(ts, time.Time.Compare) }

func lastOf(x *core.Session) time.Time {
	return newest(x.CreatedAt, x.UpdatedAt, x.HeartbeatAt, x.PermissionModeAt)
}

// verdict is what a look at one conversation found. Only one that is old and
// has no reason to stay goes.
type verdict struct {
	old  bool
	keep string
	last time.Time
	name string
	ids  []string // it and its subagents' sessions
}

// look examines a conversation and everything that is deleted with it.
func (c *cleaning) look(ctx context.Context, x *core.Session) (v verdict) {
	v.last, v.name = lastOf(x), x.Title
	// A mirror's conversation is on another host. On a shared database only
	// the machine that has the files may delete them.
	_, own := c.s.Store.(interface{ Save() error })
	if v.last.After(c.before) || x.Remote != nil || !own && x.MachineID != c.s.Config.MachineID {
		return v
	}
	stay := func(why string) verdict { v.old, v.keep = true, why; return v }
	dir, ok := c.s.sessionFolder(x.ID)
	if !ok {
		return v
	}
	if v.last.IsZero() {
		return stay("it has no date")
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) && !own {
		return v
	}
	seen := map[string]bool{}
	for todo := []string{x.ID}; len(todo) > 0; todo = todo[1:] {
		id := todo[0]
		if seen[id] {
			continue
		}
		seen[id] = true
		v.ids = append(v.ids, id)
		tasks, err := c.s.Store.ListTasks(ctx, store.TaskFilter{SessionID: id})
		if err != nil {
			return stay("its turns cannot be read")
		}
		for _, k := range tasks {
			if v.last = newest(v.last, k.CreatedAt, deref(k.StartedAt), deref(k.FinishedAt)); v.last.After(c.before) {
				return v
			}
			if !k.State.Terminal() || c.s.executor.active(k.ID) {
				return stay("a turn is not finished")
			}
			if v.name == "" && id == x.ID {
				v.name = k.Input
			}
			if id == x.ID && k.ParentTaskID != "" {
				// A subagent's session goes with the one that started it.
				if p, err := c.s.Store.GetTask(ctx, k.ParentTaskID); err == nil && p.SessionID != id {
					return verdict{}
				} else if err != nil && !errors.Is(err, store.ErrNotFound) {
					return stay("its turns cannot be read")
				}
			}
			kids, err := c.s.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: k.ID})
			if err != nil {
				return stay("its turns cannot be read")
			}
			for _, kid := range kids {
				if kid.SessionID != "" {
					todo = append(todo, kid.SessionID)
				} else if !kid.State.Terminal() {
					return stay("a turn is not finished")
				}
			}
		}
		sub := x
		if id != x.ID {
			if sub, err = c.s.Store.GetSession(ctx, id); errors.Is(err, store.ErrNotFound) {
				sub = &core.Session{ID: id}
			} else if err != nil {
				return stay("it cannot be read")
			}
		}
		last, why := c.inUse(ctx, sub)
		if v.last = newest(v.last, last); v.last.After(c.before) {
			return v
		}
		if why != "" {
			return stay(why)
		}
	}
	v.old = true
	return v
}

// inUse says why a session stays whatever its age, and when its files were
// last used.
func (c *cleaning) inUse(ctx context.Context, x *core.Session) (last time.Time, why string) {
	id := x.ID
	if last = lastOf(x); last.After(c.before) {
		return last, ""
	}
	runs, err := c.s.Store.ListWorkflowRuns(ctx, store.WorkflowRunFilter{SessionID: id})
	if err != nil {
		return last, "its goal-max runs cannot be read"
	}
	sh := c.s.shells
	switch {
	case x.Pinned:
		return last, "it is pinned"
	case x.Goal != nil:
		return last, "it has a goal"
	case slices.Contains(c.s.API.Viewed(), id):
		return last, "it is open in a terminal"
	case sh.Running(id) > 0 || sh.RunningAgents(id) > 0 || sh.PendingWake(id) != "":
		return last, "a background command or agent runs"
	case slices.ContainsFunc(runs, func(r *core.WorkflowRun) bool { return !r.State.Terminal() }):
		return last, "a goal-max run is not finished"
	case slices.ContainsFunc(c.schedules, func(p *core.Schedule) bool {
		r := p.LastRun()
		return p.SessionID == id && p.Status != core.ScheduleEnded || r != nil && r.SessionID == id && !r.Finished()
	}):
		return last, "it has a schedule"
	case c.s.turns.inTurn(id):
		return last, "a turn is not finished"
	}
	dir, ok := c.s.sessionFolder(id)
	if !ok {
		return last, "its folder cannot be told"
	}
	for _, p := range []string{dir, filepath.Join(dir, "memory", "transcript.json")} {
		fi, err := os.Stat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return last, "its files cannot be read"
		}
		if last = newest(last, fi.ModTime()); last.After(c.before) {
			return last, ""
		}
		if p == dir {
			continue
		}
		if _, unsaved := c.s.transcripts.Get(p); unsaved {
			return last, "its transcript is not saved yet"
		}
		if b, err := os.ReadFile(p); err != nil || !json.Valid(b) {
			return last, "its transcript cannot be read"
		}
	}
	return last, ""
}

func deref(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// CleanupPlan lists what a cleanup now would delete.
func (s *Server) CleanupPlan(ctx context.Context) (*core.CleanupPlan, error) {
	now := time.Now()
	days, at, waiting := s.cleanupTime(now, false)
	out := &core.CleanupPlan{Days: days, Waiting: waiting, Sessions: []core.CleanupSession{}, Kept: []core.CleanupSession{}}
	if days == 0 {
		return out, nil
	}
	if at.IsZero() {
		at = now // what it will be about
	}
	c, list, err := s.newCleaning(ctx, now, at, days)
	if err != nil {
		out.Waiting = err.Error()
		return out, nil
	}
	out.Before = c.before
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v := c.look(ctx, x)
		if !v.old {
			continue
		}
		row := core.CleanupSession{ID: x.ID, Name: firstWords(v.name), LastUsed: v.last, Reason: v.keep}
		if v.keep != "" {
			out.Kept = append(out.Kept, row)
		} else {
			out.Sessions = append(out.Sessions, row)
		}
	}
	if out.Prompts, err = config.OldPrompts(c.before, false); err != nil {
		return nil, err
	}
	return out, nil
}

func firstWords(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 50 {
		r = append(r[:49], '…')
	}
	return string(r)
}

// cleanUp deletes the conversations and typed prompts that are older than the
// setting says, one at a time, and returns how many conversations went.
func (s *Server) cleanUp(ctx context.Context, now time.Time) (gone int) {
	days, at, waiting := s.cleanupTime(now, true)
	if waiting != "" {
		s.Logger.Info("cleanup: nothing deleted", "reason", waiting)
	}
	if at.IsZero() {
		return 0
	}
	c, list, err := s.newCleaning(ctx, now, at, days)
	if err != nil {
		s.Logger.Warn("cleanup: nothing deleted", "reason", err)
		return 0
	}
	kept := 0
	for _, x := range list {
		if ctx.Err() != nil || s.API.Draining() {
			break
		}
		v := c.look(ctx, x)
		if !v.old {
			continue
		}
		if v.keep != "" {
			kept++
			continue
		}
		if d, err := config.CleanupDays(); err != nil || d != days {
			s.Logger.Info("cleanup: stopped, the setting changed")
			break
		}
		ok, err := s.cleanOne(ctx, c, x.ID, v.ids)
		if ok {
			gone++
		}
		if err != nil {
			s.Logger.Warn("cleanup", "session_id", x.ID, "err", err)
			if !ok {
				break // the store has a problem
			}
		}
		if ok {
			s.cleanupPause(ctx)
		}
	}
	prompts := 0
	if d, err := config.CleanupDays(); err == nil && d == days && ctx.Err() == nil {
		if prompts, err = config.OldPrompts(c.before, true); err != nil {
			s.Logger.Warn("cleanup: the prompt history", "err", err)
			prompts = 0
		}
	}
	s.Logger.Info("cleanup", "conversations", gone, "prompts", prompts, "kept", kept, "days", days)
	return gone
}

// cleanOne looks again while no turn can start in the sessions, and deletes.
func (s *Server) cleanOne(ctx context.Context, c *cleaning, id string, ids []string) (bool, error) {
	ids = slices.Sorted(slices.Values(ids))
	for _, i := range ids {
		defer s.turns.lock(i)()
	}
	x, err := s.Store.GetSession(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if c.schedules, err = s.Store.ListSchedules(ctx); err != nil {
		return false, err
	}
	v := c.look(ctx, x)
	if !v.old || v.keep != "" || !slices.Equal(slices.Sorted(slices.Values(v.ids)), ids) {
		return false, nil
	}
	err = s.API.PurgeSession(context.WithoutCancel(ctx), id)
	if _, gerr := s.Store.GetSession(context.WithoutCancel(ctx), id); err != nil && !errors.Is(gerr, store.ErrNotFound) {
		return false, err
	}
	return true, err
}

// pauseCleaning leaves the machine to others between two deletions.
func pauseCleaning(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(20 * time.Millisecond):
	}
}
