package fabric

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
)

// defaultLeaseTTL is used when a caller does not supply a positive lease.
const defaultLeaseTTL = 30 * time.Second

// registry implements Registry on top of durable session rows plus an
// in-memory index for O(1) session lookups and fast agent selection.
//
// The index is a cache, never the source of truth: a miss falls back to the
// store so registrations written by another process on another machine are
// still resolvable.
type registry struct {
	st         store.Store
	machineID  string
	defaultTTL time.Duration
	now        func() time.Time

	mu        sync.RWMutex
	bySession map[string]*core.Session
	byAgent   map[string]map[string]*core.Session
}

// NewRegistry returns a Registry backed by st. Registrations are persisted as
// sessions, so they survive process restarts. defaultTTL is used when
// Register or Heartbeat receives a non-positive lease. An empty machineID is
// left on the session unchanged.
func NewRegistry(st store.Store, machineID string, defaultTTL time.Duration) Registry {
	return newRegistryWithClock(st, machineID, defaultTTL, time.Now)
}

// newRegistryWithClock is the testable constructor; production callers use
// NewRegistry.
func newRegistryWithClock(st store.Store, machineID string, defaultTTL time.Duration, now func() time.Time) *registry {
	if defaultTTL <= 0 {
		defaultTTL = defaultLeaseTTL
	}
	if now == nil {
		now = time.Now
	}
	return &registry{
		st:         st,
		machineID:  machineID,
		defaultTTL: defaultTTL,
		now:        now,
		bySession:  make(map[string]*core.Session),
		byAgent:    make(map[string]map[string]*core.Session),
	}
}

// Register advertises a session. It stamps a fresh lease and heartbeat, marks
// the session running and persists it before publishing it in the index.
func (r *registry) Register(ctx context.Context, s *core.Session, leaseTTL time.Duration) error {
	if s == nil || s.ID == "" {
		return errors.New("fabric: register: session id is required")
	}
	ttl := r.leaseTTL(leaseTTL)
	now := r.now()

	reg := cloneSession(s)
	if reg.MachineID == "" {
		reg.MachineID = r.machineID
	}
	reg.Status = core.SessionRunning
	reg.HeartbeatAt = now
	reg.LeaseExpiry = now.Add(ttl)
	reg.UpdatedAt = now
	if reg.CreatedAt.IsZero() {
		reg.CreatedAt = now
	}
	if reg.Endpoint.Subject == "" {
		reg.Endpoint.Subject = core.SubjectFor(reg.ID)
	}

	if err := r.persist(ctx, reg); err != nil {
		return err
	}

	r.mu.Lock()
	r.upsertLocked(reg)
	r.mu.Unlock()
	return nil
}

// persist writes the registration, creating the session row if it does not
// exist and otherwise updating it with optimistic concurrency. A version
// conflict is retried a few times because registrations are idempotent.
func (r *registry) persist(ctx context.Context, s *core.Session) error {
	const attempts = 3
	for i := 0; i < attempts; i++ {
		existing, err := r.st.GetSession(ctx, s.ID)
		switch {
		case err == nil:
			s.Version = existing.Version
			if s.CreatedAt.IsZero() {
				s.CreatedAt = existing.CreatedAt
			}
			if err := r.st.UpdateSession(ctx, s, existing.Version); err != nil {
				if errors.Is(err, store.ErrConflict) {
					continue
				}
				return errs.Errorf("fabric: update session %s registration: %w", s.ID, err)
			}
			s.Version = existing.Version + 1
			return nil
		case errors.Is(err, store.ErrNotFound):
			if s.Version == 0 {
				s.Version = 1
			}
			if err := r.st.CreateSession(ctx, s); err != nil {
				if errors.Is(err, store.ErrConflict) {
					continue
				}
				return errs.Errorf("fabric: create session %s registration: %w", s.ID, err)
			}
			return nil
		default:
			return errs.Errorf("fabric: load session %s registration: %w", s.ID, err)
		}
	}
	return errs.Errorf("fabric: register session %s: %w", s.ID, store.ErrConflict)
}

// Heartbeat extends a session lease and refreshes its heartbeat timestamp.
func (r *registry) Heartbeat(ctx context.Context, sessionID string, ttl time.Duration) error {
	if sessionID == "" {
		return errors.New("fabric: heartbeat: session id is required")
	}
	ttl = r.leaseTTL(ttl)
	now := r.now()

	if err := r.st.HeartbeatSession(ctx, sessionID, now, ttl); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errs.Errorf("%w: session %q", ErrNoRoute, sessionID)
		}
		return errs.Errorf("fabric: heartbeat session %q: %w", sessionID, err)
	}

	r.mu.Lock()
	s, ok := r.bySession[sessionID]
	if ok {
		s.HeartbeatAt = now
		s.LeaseExpiry = now.Add(ttl)
		s.UpdatedAt = now
		if !statusLive(s.Status) {
			s.Status = core.SessionRunning
		}
	}
	r.mu.Unlock()
	if ok {
		return nil
	}

	// The session was registered by another process; refresh the index so
	// subsequent resolutions are local.
	if fresh, err := r.st.GetSession(ctx, sessionID); err == nil && fresh != nil {
		r.mu.Lock()
		r.upsertLocked(cloneSession(fresh))
		r.mu.Unlock()
	}
	return nil
}

// Unregister removes a session registration. Deleting an already-absent
// session is not an error.
func (r *registry) Unregister(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return errors.New("fabric: unregister: session id is required")
	}
	// Mark the durable registration as stopped rather than deleting it: the
	// session row is operational state that other endpoints and operators still
	// need, while routing must stop immediately. Deleting it would turn repeated
	// close/cancel calls into 404s instead of conflicts.
	if sess, err := r.st.GetSession(ctx, sessionID); err == nil {
		sess.Status = core.SessionStopped
		sess.UpdatedAt = r.now()
		if uerr := r.st.UpdateSession(ctx, sess, sess.Version); uerr != nil && !errors.Is(uerr, store.ErrConflict) && !errors.Is(uerr, store.ErrNotFound) {
			return errs.Errorf("fabric: unregister session %q: %w", sessionID, uerr)
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return errs.Errorf("fabric: unregister session %q: %w", sessionID, err)
	}
	r.mu.Lock()
	r.removeLocked(sessionID)
	r.mu.Unlock()
	return nil
}

// Resolve maps a destination party to a live session endpoint. Precedence is
// exact session id first, then agent id; an exact session id that is no longer
// live falls through to agent resolution.
func (r *registry) Resolve(ctx context.Context, dest core.Party) (core.Endpoint, *core.Session, error) {
	if dest.SessionID == "" && dest.AgentID == "" {
		return core.Endpoint{}, nil, errs.Errorf("%w: empty destination party", ErrNoRoute)
	}
	now := r.now()

	if dest.SessionID != "" {
		ep, s, err := r.resolveSession(ctx, dest.SessionID, now)
		if err != nil {
			return core.Endpoint{}, nil, err
		}
		if s != nil {
			return ep, s, nil
		}
	}
	if dest.AgentID != "" {
		ep, s, err := r.resolveAgent(ctx, dest.AgentID, now)
		if err != nil {
			return core.Endpoint{}, nil, err
		}
		if s != nil {
			return ep, s, nil
		}
	}
	return core.Endpoint{}, nil, errs.Errorf("%w: %s", ErrNoRoute, describeParty(dest))
}

// resolveSession returns (endpoint, session, nil) when the exact session is
// live, and (zero, nil, nil) when it is not.
func (r *registry) resolveSession(ctx context.Context, sessionID string, now time.Time) (core.Endpoint, *core.Session, error) {
	r.mu.RLock()
	s, ok := r.bySession[sessionID]
	if ok && sessionLive(s, now) {
		ep, cp := endpointFor(s), cloneSession(s)
		r.mu.RUnlock()
		return ep, cp, nil
	}
	r.mu.RUnlock()

	// Index miss (or a stale entry): consult durable state.
	stored, err := r.st.GetSession(ctx, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return core.Endpoint{}, nil, nil
		}
		return core.Endpoint{}, nil, errs.Errorf("fabric: resolve session %q: %w", sessionID, err)
	}
	if !sessionLive(stored, now) {
		return core.Endpoint{}, nil, nil
	}
	cp := cloneSession(stored)
	r.mu.Lock()
	r.upsertLocked(cp)
	r.mu.Unlock()
	return endpointFor(cp), cloneSession(cp), nil
}

// resolveAgent returns the best live session for an agent, or nil when none.
func (r *registry) resolveAgent(ctx context.Context, agentID string, now time.Time) (core.Endpoint, *core.Session, error) {
	r.mu.RLock()
	var candidates []*core.Session
	for _, s := range r.byAgent[agentID] {
		if sessionLive(s, now) {
			candidates = append(candidates, s)
		}
	}
	best := bestSession(candidates)
	if best != nil {
		ep, cp := endpointFor(best), cloneSession(best)
		r.mu.RUnlock()
		return ep, cp, nil
	}
	r.mu.RUnlock()

	// Index miss: ask durable state so sessions on other machines resolve.
	stored, err := r.st.ListSessions(ctx, store.SessionFilter{AgentID: agentID, AliveOnly: true})
	if err != nil {
		return core.Endpoint{}, nil, errs.Errorf("fabric: resolve agent %q: %w", agentID, err)
	}
	live := make([]*core.Session, 0, len(stored))
	for _, s := range stored {
		if s == nil || !sessionLive(s, now) {
			continue
		}
		live = append(live, s)
	}
	best = bestSession(live)
	if best == nil {
		return core.Endpoint{}, nil, nil
	}
	r.mu.Lock()
	for _, s := range live {
		r.upsertLocked(cloneSession(s))
	}
	r.mu.Unlock()
	return endpointFor(best), cloneSession(best), nil
}

// Sweep expires stale registrations through the store, prunes the in-memory
// index and returns the union of expired session IDs, sorted for determinism.
func (r *registry) Sweep(ctx context.Context, now time.Time) ([]string, error) {
	storedIDs, err := r.st.ExpireSessions(ctx, now)
	if err != nil {
		return nil, errs.Errorf("fabric: sweep sessions: %w", err)
	}

	expired := make(map[string]struct{}, len(storedIDs))
	for _, id := range storedIDs {
		expired[id] = struct{}{}
	}

	r.mu.Lock()
	for id, s := range r.bySession {
		if !sessionLive(s, now) {
			expired[id] = struct{}{}
			r.removeLocked(id)
		}
	}
	r.mu.Unlock()

	ids := make([]string, 0, len(expired))
	for id := range expired {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// List returns all live sessions, refreshing the index from durable state
// first so the view spans machines (not just this process).
func (r *registry) List(ctx context.Context) ([]*core.Session, error) {
	now := r.now()
	stored, err := r.st.ListSessions(ctx, store.SessionFilter{AliveOnly: true})
	if err != nil {
		return nil, errs.Errorf("fabric: list sessions: %w", err)
	}

	r.mu.Lock()
	for _, s := range stored {
		if s == nil || !sessionLive(s, now) {
			continue
		}
		r.upsertLocked(cloneSession(s))
	}
	r.pruneLocked(now)
	out := make([]*core.Session, 0, len(r.bySession))
	for _, s := range r.bySession {
		if sessionLive(s, now) {
			out = append(out, cloneSession(s))
		}
	}
	r.mu.Unlock()

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// UpdateStatus changes a registered session's status (for example to idle or
// paused) and persists the change. It is deliberately not part of Registry:
// status is lifecycle state owned by the runtime, not by routing.
func (r *registry) UpdateStatus(ctx context.Context, sessionID string, status core.SessionStatus) error {
	if sessionID == "" {
		return errors.New("fabric: update status: session id is required")
	}
	if !validStatus(status) {
		return errs.Errorf("fabric: update status: unknown session status %q", status)
	}
	stored, err := r.st.GetSession(ctx, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errs.Errorf("%w: session %q", ErrNoRoute, sessionID)
		}
		return errs.Errorf("fabric: update status session %q: %w", sessionID, err)
	}
	upd := cloneSession(stored)
	upd.Status = status
	upd.UpdatedAt = r.now()
	if err := r.st.UpdateSession(ctx, upd, stored.Version); err != nil {
		return errs.Errorf("fabric: update status session %q: %w", sessionID, err)
	}
	upd.Version = stored.Version + 1
	r.mu.Lock()
	r.upsertLocked(upd)
	r.mu.Unlock()
	return nil
}

func (r *registry) leaseTTL(ttl time.Duration) time.Duration {
	if ttl > 0 {
		return ttl
	}
	return r.defaultTTL
}

//go:noinline
func (r *registry) upsertLocked(s *core.Session) {
	if s == nil || s.ID == "" {
		return
	}
	r.bySession[s.ID] = s
	agent := s.AgentID
	if agent == "" {
		return
	}
	m := r.byAgent[agent]
	if m == nil {
		m = make(map[string]*core.Session)
		r.byAgent[agent] = m
	}
	m[s.ID] = s
}

//go:noinline
func (r *registry) removeLocked(sessionID string) {
	s, ok := r.bySession[sessionID]
	if !ok {
		return
	}
	delete(r.bySession, sessionID)
	if s.AgentID == "" {
		return
	}
	if m := r.byAgent[s.AgentID]; m != nil {
		delete(m, sessionID)
		if len(m) == 0 {
			delete(r.byAgent, s.AgentID)
		}
	}
}

// pruneLocked drops sessions that are no longer live. The caller holds r.mu.
func (r *registry) pruneLocked(now time.Time) {
	for id, s := range r.bySession {
		if !sessionLive(s, now) {
			r.removeLocked(id)
		}
	}
}

// sessionLive reports whether a session can receive messages: it must have an
// unexpired lease and not be in a terminal lifecycle state.
func sessionLive(s *core.Session, now time.Time) bool {
	if s == nil || s.Remote != nil {
		// A mirror records a session that lives on another host; it is
		// never an endpoint here.
		return false
	}
	return s.IsAlive(now) && statusLive(s.Status)
}

func statusLive(s core.SessionStatus) bool {
	switch s {
	case core.SessionOffline, core.SessionStopped, core.SessionFailed:
		return false
	}
	return true
}

func validStatus(s core.SessionStatus) bool {
	switch s {
	case core.SessionStarting, core.SessionRunning, core.SessionIdle,
		core.SessionBusy, core.SessionPaused, core.SessionStopping,
		core.SessionStopped, core.SessionOffline, core.SessionFailed:
		return true
	}
	return false
}

// bestSession picks the preferred live session: idle first, then running, then
// everything else, breaking ties by most recent heartbeat and finally by id.
func bestSession(sessions []*core.Session) *core.Session {
	var best *core.Session
	for _, s := range sessions {
		if s == nil {
			continue
		}
		if best == nil || sessionBetter(s, best) {
			best = s
		}
	}
	return best
}

func sessionBetter(a, b *core.Session) bool {
	if ra, rb := statusRank(a.Status), statusRank(b.Status); ra != rb {
		return ra < rb
	}
	if !a.HeartbeatAt.Equal(b.HeartbeatAt) {
		return a.HeartbeatAt.After(b.HeartbeatAt)
	}
	if !a.LeaseExpiry.Equal(b.LeaseExpiry) {
		return a.LeaseExpiry.After(b.LeaseExpiry)
	}
	return a.ID < b.ID
}

func statusRank(s core.SessionStatus) int {
	switch s {
	case core.SessionIdle:
		return 0
	case core.SessionRunning:
		return 1
	default:
		return 2
	}
}

func endpointFor(s *core.Session) core.Endpoint {
	ep := s.Endpoint
	if ep.Subject == "" {
		ep.Subject = core.SubjectFor(s.ID)
	}
	return ep
}

func describeParty(p core.Party) string {
	switch {
	case p.SessionID != "" && p.AgentID != "":
		return fmt.Sprintf("session %q / agent %q", p.SessionID, p.AgentID)
	case p.SessionID != "":
		return fmt.Sprintf("session %q", p.SessionID)
	case p.AgentID != "":
		return fmt.Sprintf("agent %q", p.AgentID)
	default:
		return "empty party"
	}
}

// cloneSession returns a shallow copy of s with its slice fields copied so
// callers cannot mutate registry state through the returned pointer.
//
//go:noinline
func cloneSession(s *core.Session) *core.Session {
	if s == nil {
		return nil
	}
	cp := *s
	if s.Capabilities != nil {
		cp.Capabilities = append([]string(nil), s.Capabilities...)
	}
	return &cp
}
