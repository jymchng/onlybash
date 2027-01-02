package runtime

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// How a permission mode gets from memory to the store.
//
// A choice applies in memory first, whatever the store does. One that allows
// less than the mode before it is then noted (Keep) before it is stored, so
// that a daemon killed in between, or whose store refuses, does not come back
// with the looser one. What could not be stored is tried again until it is.

const (
	// modeSaveWait is how long a choice waits for the store. A terminal waits
	// 5 seconds for the whole answer.
	modeSaveWait = 2 * time.Second
	// modeRetryWait is that of a try in the background, which nobody waits for.
	modeRetryWait = 10 * time.Second
	modeRetryMax  = 30 * time.Second
)

// ModeUnstored is a mode that applies but is not stored. OnlyBash goes on
// trying.
type ModeUnstored struct {
	Mode core.PermissionMode
	Kept bool // a note of it is on disk, which the next daemon follows
	Err  error
}

func (e *ModeUnstored) Error() string {
	return "permission mode " + string(e.Mode) + " applies but is not stored: " + e.Err.Error()
}

func (e *ModeUnstored) Unwrap() error { return e.Err }

// unstored is what is known about a mode that waits to be stored.
type unstored struct {
	chosen bool  // by a person, the agent or a hook, not brought by a turn
	less   bool  // it allows less than what may be stored
	noted  bool  // Keep has it, or one that allows less still
	err    error // of the last try
}

// modeSaving lets one Save of a session run at a time, so that the last mode is
// the stored one. The sessions do not wait for each other.
type modeSaving struct {
	turn chan struct{} // holds one entry while a Save runs
	note sync.Mutex    // for Keep and Drop
	uses int           // guarded by Modes.mu
}

func (r *Modes) savingOf(sessionID string) (s *modeSaving, done func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s = r.saving[sessionID]; s == nil {
		if r.saving == nil {
			r.saving = map[string]*modeSaving{}
		}
		s = &modeSaving{turn: make(chan struct{}, 1)}
		r.saving[sessionID] = s
	}
	s.uses++
	return s, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if s.uses--; s.uses == 0 {
			delete(r.saving, sessionID)
		}
	}
}

// Set records a session's mode and stores it. A *ModeUnstored means that it
// applies but could not be stored yet.
//
//go:noinline
func (r *Modes) Set(sessionID string, m core.PermissionMode) error {
	r.Choose(sessionID, m)
	return r.Store(sessionID)
}

// Adopt is Set for the mode that a turn brought. The stored turn has it too, so
// a restart finds it there and no note is needed before the store has it.
func (r *Modes) Adopt(sessionID string, m core.PermissionMode) error {
	r.choose(sessionID, m, false)
	return r.Store(sessionID)
}

// Choose makes a mode apply from now on, and notes one that allows less than
// the one before. Store has to follow.
func (r *Modes) Choose(sessionID string, m core.PermissionMode) { r.choose(sessionID, m, true) }

func (r *Modes) choose(sessionID string, m core.PermissionMode, chosen bool) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	was := r.modes[sessionID] // "" too when a mode is stored but was not read
	if m != core.PermPlan {
		delete(r.noQuestions, sessionID)
		delete(r.beforePlan, sessionID)
	} else if was == core.PermDontAsk {
		if r.noQuestions == nil {
			r.noQuestions = map[string]bool{}
		}
		r.noQuestions[sessionID] = true
	}
	delete(r.lent, sessionID)
	r.modes[sessionID] = m
	if was == m && r.unsaved[sessionID] == nil || r.Save == nil {
		r.mu.Unlock()
		return
	}
	u := r.unsaved[sessionID]
	if u == nil {
		u = &unstored{}
		r.unsaved[sessionID] = u
	}
	u.chosen = u.chosen || chosen
	less := was == "" || core.NarrowPermissionMode(was, m) == m
	if less { // what a wider choice leaves noted, a restart may follow
		u.less, u.noted = true, false
	}
	r.mu.Unlock()
	if chosen && less {
		r.noteMode(sessionID)
	}
}

// noteMode has Keep note the mode of now.
func (r *Modes) noteMode(sessionID string) {
	if r.Keep == nil {
		return
	}
	s, done := r.savingOf(sessionID)
	defer done()
	s.note.Lock()
	defer s.note.Unlock()
	r.mu.Lock()
	m, u := r.modes[sessionID], r.unsaved[sessionID]
	r.mu.Unlock()
	if u == nil {
		return // stored meanwhile
	}
	err := r.Keep(sessionID, m)
	if err != nil {
		slog.Warn("note the permission mode", "session_id", sessionID, "err", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	u.noted = err == nil
}

// Store saves the mode that applies, unless that was done. When the store does
// not take it, it is tried again in the background, and the error says what
// holds until then.
func (r *Modes) Store(sessionID string) error {
	if r == nil || sessionID == "" || r.Save == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), modeSaveWait)
	defer cancel()
	err := r.store(ctx, sessionID)
	if err == nil {
		return nil
	}
	r.keepTrying()
	r.noteLost(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.unsaved[sessionID]
	if u == nil {
		return nil // the background was quicker
	}
	return &ModeUnstored{Mode: r.modes[sessionID], Kept: u.noted || !u.less, Err: err}
}

// noteLost notes a mode that could not be stored, if a restart needs that.
func (r *Modes) noteLost(sessionID string) {
	r.mu.Lock()
	u := r.unsaved[sessionID]
	needed := u != nil && u.less && !u.noted
	r.mu.Unlock()
	if needed {
		r.noteMode(sessionID)
	}
}

func (r *Modes) store(ctx context.Context, sessionID string) error {
	s, done := r.savingOf(sessionID)
	defer done()
	fail := func(err error) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if u := r.unsaved[sessionID]; u != nil {
			u.err = err
			return err
		}
		return nil
	}
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return fail(errs.Errorf("an earlier change is still being stored: %w", ctx.Err()))
	}
	r.mu.Lock()
	m, known := r.modes[sessionID]
	u := r.unsaved[sessionID]
	chosen := u != nil && u.chosen
	r.mu.Unlock()
	if u == nil {
		return nil
	}
	if !known {
		return fail(errors.New("the stored mode cannot be read"))
	}
	if err := r.Save(ctx, sessionID, m, chosen); err != nil {
		return fail(err)
	}
	s.note.Lock()
	defer s.note.Unlock()
	r.mu.Lock()
	same := r.modes[sessionID] == m
	if same {
		delete(r.unsaved, sessionID)
	}
	r.mu.Unlock()
	if same && r.Drop != nil { // a newer choice has a Store of its own
		r.Drop(sessionID)
	}
	return nil
}

// keepTrying stores what waits, in the background, until nothing does.
func (r *Modes) keepTrying() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.trying || r.closed {
		return
	}
	ctx := r.tryContextLocked()
	r.trying = true
	r.tries.Add(1)
	go func() {
		defer r.tries.Done()
		for wait := time.Second; ; wait = min(2*wait, modeRetryMax) {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			if r.tryAll(ctx, modeRetryWait) {
				return
			}
		}
	}()
}

// tryAll stores what waits. It gives up after the first that runs out of time:
// the others would, too.
func (r *Modes) tryAll(ctx context.Context, wait time.Duration) (done bool) {
	for _, id := range r.Unsaved() {
		r.mu.Lock()
		_, known := r.modes[id]
		r.mu.Unlock()
		if !known { // noted by the daemon before
			_, _ = r.Get(id)
		}
		try, cancel := context.WithTimeout(ctx, wait)
		err := r.store(try, id)
		late := try.Err() != nil
		cancel()
		if err == nil {
			slog.Info("the permission mode is stored now", "session_id", id)
			continue
		}
		slog.Warn("store the permission mode; trying again", "session_id", id, "err", err)
		r.noteLost(id)
		if late {
			break
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.unsaved) == 0 {
		r.trying = false
		return true
	}
	return false
}

// tryContextLocked is the context of the tries; Close ends it.
func (r *Modes) tryContextLocked() context.Context {
	if r.tryCtx == nil {
		r.tryCtx, r.stop = context.WithCancel(context.Background())
	}
	return r.tryCtx
}

// Unsaved lists the sessions whose mode is not stored yet.
func (r *Modes) Unsaved() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.unsaved))
	for id := range r.unsaved {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Recover stores the modes that the daemon before noted. Load follows the
// notes meanwhile.
func (r *Modes) Recover(sessionIDs []string) {
	if len(sessionIDs) == 0 {
		return
	}
	r.mu.Lock()
	for _, id := range sessionIDs {
		if r.unsaved[id] == nil {
			r.unsaved[id] = &unstored{chosen: true, less: true, noted: true}
		}
	}
	r.mu.Unlock()
	r.keepTrying()
}

// Close tries a last time and ends the tries.
func (r *Modes) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.tryContextLocked()
	r.stop()
	r.mu.Unlock()
	r.tries.Wait()
	if r.tryAll(context.Background(), modeSaveWait) {
		return nil
	}
	return errs.Errorf("the permission modes of %d conversations could not be stored", len(r.Unsaved()))
}

// Knows reports whether this process has a mode of the session.
func (r *Modes) Knows(sessionID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.modes[sessionID]
	return ok
}

// ModeUnsaved says for the person that a mode is not stored, and what that
// means; err is what Set or Store returned.
func ModeUnsaved(err error) string {
	var u *ModeUnstored
	if !errors.As(err, &u) {
		return err.Error()
	}
	why := u.Err.Error()
	if reason, remedy := disk.Why(u.Err); reason != "" {
		why = reason + " (please " + remedy + ")"
	} else if errors.Is(u.Err, context.DeadlineExceeded) {
		why = "the store does not answer"
	}
	said := "The permission mode " + modeWord(u.Mode) + " applies now, but it could not be stored: " + why + ". OnlyBash goes on trying"
	if u.Kept {
		return said + ", and a restart does not allow more."
	}
	return said + ". Until that is done, do not stop OnlyBash or this computer: this conversation could come back in a mode that allows more."
}
