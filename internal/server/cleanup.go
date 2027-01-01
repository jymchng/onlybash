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
	"github.com/jymchng/onlybash/internal/disk"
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
	if b, err := disk.ReadFile(path); err == nil && json.Unmarshal(b, &k) != nil {
		k = cleanupClock{}
	}
	k, at = k.next(now, days)
	if note {
		b, _ := json.Marshal(k)
		tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
		err := os.WriteFile(tmp, b, 0o600)
		if err == nil {
			err = disk.Rename(tmp, path)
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
		s.executor.dropCutTrees(ctx, s.cut)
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
			if err := boundLog(filepath.Join(config.Home(), "daemon.log"), logMost); err != nil {
				s.Logger.Warn("daemon.log grows", "err", err)
			}
			if last.IsZero() || time.Since(last) >= cleanupEvery {
				last = time.Now()
				s.cleanUp(ctx, time.Now())
				s.tidy(ctx, time.Now())
			} else {
				s.cleanupTime(time.Now(), true)
			}
			s.API.CancelUnstarted(ctx, time.Now())
			wait.Reset(cleanupTick)
		}
	}()
}

// noteUse marks a conversation as used now although nothing was asked: it is
// open in a terminal, or another session told it something. The folder's date outlives this server and is seen by
// others that share the folder.
func (s *Server) noteUse(id string) {
	if dir := s.sessionFolder(id); dir != "" {
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
	}
}

func (s *Server) sessionFolder(id string) string {
	root, err := s.DataDir()
	if err != nil || !filepath.IsLocal(id) || id == "." || strings.ContainsAny(id, `/\`) {
		return ""
	}
	return filepath.Join(root, "sessions", id)
}

// awaiting finds the sessions another one may still write to: those that
// started or wrote to a session, here or on another host, whose turn or
// background work goes on. Deleted, they would never get its answer.
func (s *Server) awaiting(ctx context.Context) (map[string]bool, error) {
	busy, waits := map[string]bool{}, map[string]bool{}
	for _, state := range []core.TaskState{core.TaskCreated, core.TaskAccepted, core.TaskRunning, core.TaskWaitingApproval, core.TaskWaitingAgent, core.TaskRecovering} {
		tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{State: state})
		if err != nil {
			return nil, err
		}
		for _, k := range tasks {
			busy[k.SessionID] = true
			waits[k.Metadata["message_from"]] = true
		}
	}
	list, err := s.Store.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return nil, err
	}
	// The answer to one that waits starts a turn of it, whose end is told to
	// the one that started it, and so on.
	for again := true; again; {
		again = false
		for _, x := range list {
			on := busy[x.ID] || waits[x.ID] || s.shells.Running(x.ID)+s.shells.RunningAgents(x.ID) > 0 || s.shells.PendingWake(x.ID) != ""
			var tell []string
			if by := x.SpawnedBy; by != nil {
				tell = append(tell, by.SessionID)
			}
			if r := x.Remote; r != nil {
				// What an unreachable host said last counts.
				on = on || !r.LastTaskState.Terminal() || r.Status == mirrorRunning || r.Status == mirrorNeedsInput || len(r.Joined) > 0
				tell = append(tell, r.Askers...)
				for _, j := range r.Joined {
					tell = append(tell, j.SessionID)
				}
			}
			for _, id := range tell {
				if on && !waits[id] {
					waits[id], again = true, true
				}
			}
		}
	}
	return waits, nil
}

// verdict is what a look at one conversation found: the ids of it and its
// subagents' sessions, and when it was last used. It goes when that is long ago
// and nothing keeps it.
type verdict struct {
	core.CleanupSession
	ids     []string
	running string // what runs in it, of the reasons to keep it
}

//go:noinline
func (v *verdict) keep(yes bool, why string) {
	if yes && v.Kept == "" {
		v.Kept = why
	}
}

//go:noinline
func (v *verdict) runs(yes bool, what string) {
	if yes && v.running == "" {
		v.running = what
	}
	v.keep(yes, what)
}

//go:noinline
func (v *verdict) used(t *time.Time) {
	if t != nil && t.After(v.LastUsed) {
		v.LastUsed = *t
	}
}

func (v *verdict) session(x *core.Session) {
	for _, t := range []*time.Time{&x.CreatedAt, &x.UpdatedAt, &x.HeartbeatAt, &x.PermissionModeAt} {
		v.used(t)
	}
}

// look examines a conversation and all that is deleted with it. nil: it is
// not old, or not this server's to delete.
func (s *Server) look(ctx context.Context, x *core.Session, before time.Time, waits map[string]bool) *verdict {
	v := &verdict{CleanupSession: core.CleanupSession{ID: x.ID, Name: x.Title}}
	v.session(x)
	// A mirror's conversation is on another host. On a shared database only
	// the machine that has the files may delete them.
	_, own := s.Store.(interface{ Save() error })
	dir := s.sessionFolder(x.ID)
	if v.LastUsed.After(before) || x.Remote != nil || dir == "" || !own && (x.MachineID != s.Config.MachineID || !exists(dir)) {
		return nil
	}
	v.keep(v.LastUsed.IsZero(), "it has no date")
	err := s.examine(ctx, v)
	for _, id := range v.ids {
		v.keep(waits[id], "a session it started or wrote to may still answer")
	}
	if v.LastUsed.After(before) || errors.Is(err, errSubagent) {
		return nil
	}
	// Whole transcripts are read only of those that would go.
	for _, id := range v.ids {
		if p := filepath.Join(s.sessionFolder(id), "memory", "transcript.json"); err == nil && v.Kept == "" && exists(p) {
			var b []byte
			if b, err = disk.ReadFile(p); err == nil {
				v.keep(!json.Valid(b), "its transcript is damaged")
			}
			_, unsaved := s.transcripts.Get(p)
			v.keep(unsaved, "its transcript is not saved yet")
		}
	}
	v.keep(err != nil, "it cannot be read")
	return v
}

// errSubagent: the session goes with the conversation that started it.
var errSubagent = errors.New("a subagent's session")

func exists(p string) bool { _, err := os.Lstat(p); return !os.IsNotExist(err) }

// examine follows a conversation to its subagents and notes when it was used
// and what keeps it.
func (s *Server) examine(ctx context.Context, v *verdict) error {
	schedules, err := s.Store.ListSchedules(ctx)
	if err != nil {
		return err
	}
	v.ids = []string{v.ID}
	for i := 0; i < len(v.ids); i++ {
		id := v.ids[i]
		x, err := s.Store.GetSession(ctx, id)
		if err == nil {
			v.session(x)
			v.keep(x.Pinned, "it is pinned")
			v.keep(x.Goal != nil, "it has a goal")
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		v.runs(slices.Contains(s.API.Viewed(), id), "it is open in a terminal")
		v.runs(s.shells.Running(id)+s.shells.RunningAgents(id) > 0 || s.shells.PendingWake(id) != "", "a background command or agent runs")
		v.runs(s.shells.NextMessage(id) != nil, "a message to it is not read")
		v.runs(s.turns.inTurn(id), "a turn is not finished")
		for _, p := range schedules {
			r := p.LastRun()
			v.keep(p.SessionID == id && p.Status != core.ScheduleEnded || r != nil && r.SessionID == id && !r.Finished(), "it has a schedule")
		}
		runs, err := s.Store.ListWorkflowRuns(ctx, store.WorkflowRunFilter{SessionID: id})
		if err != nil {
			return err
		}
		for _, r := range runs {
			v.keep(!r.State.Terminal(), "a goal-max run is not finished")
			v.runs(r.State == core.WorkflowRunning, "a goal-max run goes on")
		}
		dir := s.sessionFolder(id)
		if dir == "" {
			return errors.New("no folder")
		}
		for _, p := range []string{dir, filepath.Join(dir, "memory", "transcript.json")} {
			if fi, err := os.Stat(p); err == nil {
				t := fi.ModTime()
				v.used(&t)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: id})
		if err != nil {
			return err
		}
		for _, k := range tasks {
			if i == 0 && k.ParentTaskID != "" {
				if p, err := s.Store.GetTask(ctx, k.ParentTaskID); err == nil && p.SessionID != id {
					return errSubagent
				} else if err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			if v.Name == "" {
				v.Name = k.Input
			}
			kids, err := s.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: k.ID})
			if err != nil {
				return err
			}
			for _, k := range append(kids, k) {
				v.used(&k.CreatedAt)
				v.used(k.StartedAt)
				v.used(k.FinishedAt)
				v.runs(!k.State.Terminal() || s.executor.active(k.ID), "a turn is not finished")
				if k.SessionID != "" && !slices.Contains(v.ids, k.SessionID) {
					v.ids = append(v.ids, k.SessionID)
				}
			}
		}
	}
	return nil
}

// CleanupPlan lists what a cleanup now would delete.
func (s *Server) CleanupPlan(ctx context.Context) *core.CleanupPlan {
	return s.sweep(ctx, time.Now(), false)
}

// cleanUp deletes the conversations and typed prompts that are older than the
// setting says, and returns how many conversations went.
func (s *Server) cleanUp(ctx context.Context, now time.Time) (gone int) {
	p := s.sweep(ctx, now, true)
	for _, x := range p.Sessions {
		if x.Kept == "" {
			gone++
		}
	}
	if p.Days > 0 || p.Waiting != "" {
		s.Logger.Info("cleanup", "conversations", gone, "prompts", p.Prompts, "kept", len(p.Sessions)-gone, "days", p.Days, "stopped", p.Waiting)
	}
	return gone
}

// sweep goes through all conversations and lists the old ones, and with
// remove deletes them, one at a time. Whatever goes wrong ends it.
func (s *Server) sweep(ctx context.Context, now time.Time, remove bool) *core.CleanupPlan {
	out := &core.CleanupPlan{Sessions: []core.CleanupSession{}}
	var at time.Time
	out.Days, at, out.Waiting = s.cleanupTime(now, remove)
	if at.IsZero() && (remove || out.Days == 0) {
		return out
	}
	if at.IsZero() {
		at = now // what it will be about
	}
	out.Before = at.AddDate(0, 0, -out.Days)
	list, err := s.Store.ListSessions(ctx, store.SessionFilter{})
	for _, x := range list {
		v := &verdict{}
		if v.session(x); x.Remote == nil && v.LastUsed.After(now.Add(time.Hour)) {
			err = errors.New("the clock cannot be trusted: a date is in the future in " + x.ID)
		}
	}
	var waits map[string]bool
	var asOf time.Time
	for _, x := range list {
		if err == nil && time.Since(asOf) > 10*time.Second { // deleting may take long
			asOf = time.Now()
			waits, err = s.awaiting(ctx)
		}
		if err != nil || ctx.Err() != nil {
			break
		}
		v := s.look(ctx, x, out.Before, waits)
		if v == nil {
			continue
		}
		if remove && v.Kept == "" {
			if d, serr := config.CleanupDays(); serr != nil || d != out.Days || s.API.Draining() {
				err = errors.New("the setting changed, or the server stops")
				break
			}
			var ok bool
			if ok, err = s.cleanOne(ctx, x.ID, v.ids, out.Before, waits); !ok {
				continue
			}
			s.cleanupPause(ctx)
		}
		v.Name = shortName(v.Name)
		out.Sessions = append(out.Sessions, v.CleanupSession)
	}
	if err == nil {
		err = ctx.Err()
	}
	if d, serr := config.CleanupDays(); err == nil && serr == nil && d == out.Days {
		out.Prompts, err = config.OldPrompts(out.Before, remove)
		if remove {
			config.DropReports(out.Before)
		}
	}
	if err != nil {
		out.Waiting = err.Error()
	}
	return out
}

// shortName is a conversation's name in a list.
func shortName(name string) string {
	r := []rune(strings.Join(strings.Fields(name), " "))
	if len(r) > 50 {
		r = append(r[:49], '…')
	}
	return string(r)
}

// cleanOne looks again while no turn can start in the sessions, and deletes.
func (s *Server) cleanOne(ctx context.Context, id string, ids []string, before time.Time, waits map[string]bool) (bool, error) {
	slices.Sort(ids)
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
	v := s.look(ctx, x, before, waits)
	if v == nil || v.Kept != "" {
		return false, nil
	}
	if slices.Sort(v.ids); !slices.Equal(v.ids, ids) {
		return false, nil
	}
	ctx = context.WithoutCancel(ctx) // whole or not at all
	err = s.API.PurgeSession(ctx, id)
	if err != nil {
		_, gerr := s.Store.GetSession(ctx, id)
		return errors.Is(gerr, store.ErrNotFound), err
	}
	return true, nil
}

// pauseCleaning leaves the machine to others between two deletions.
func pauseCleaning(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(20 * time.Millisecond):
	}
}
