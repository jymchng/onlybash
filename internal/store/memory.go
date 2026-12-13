package store

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Memory is a concurrency-safe, in-process Store implementation. It deep-copies
// every value on the way in and on the way out, so callers can never mutate
// stored state. It is intended for tests, local development and as the
// reference implementation of the store semantics.
type Memory struct {
	mu sync.RWMutex

	agents      map[string]*core.Agent
	sessions    map[string]*core.Session
	tasks       map[string]*core.Task
	events      []*core.Event
	eventSeq    map[string]int64
	artifacts   map[string]*core.Artifact
	checkpoints map[string]*core.Checkpoint
	approvals   map[string]*core.Approval
	idempotency map[string]time.Time

	closed bool

	// path, when set, is the file the store is saved to and restored from
	// (memory_persist.go); saved is the fingerprint of the last save.
	path  string
	saved string
	save  sync.Mutex
}

// Compile-time assertion that Memory satisfies the full Store interface.
var _ Store = (*Memory)(nil)

// NewMemory returns an empty, ready-to-use in-memory store.
func NewMemory() *Memory {
	m := &Memory{}
	m.initLocked()
	return m
}

// initLocked allocates the internal maps. It must be called with mu held (or
// before the value is shared).
func (m *Memory) initLocked() {
	if m.agents == nil {
		m.agents = make(map[string]*core.Agent)
	}
	if m.sessions == nil {
		m.sessions = make(map[string]*core.Session)
	}
	if m.tasks == nil {
		m.tasks = make(map[string]*core.Task)
	}
	if m.eventSeq == nil {
		m.eventSeq = make(map[string]int64)
	}
	if m.artifacts == nil {
		m.artifacts = make(map[string]*core.Artifact)
	}
	if m.checkpoints == nil {
		m.checkpoints = make(map[string]*core.Checkpoint)
	}
	if m.approvals == nil {
		m.approvals = make(map[string]*core.Approval)
	}
	if m.idempotency == nil {
		m.idempotency = make(map[string]time.Time)
	}
}

// Ping always succeeds for the in-memory store.
func (m *Memory) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

// Close marks the store closed. The in-memory store holds no external
// resources, so Close is idempotent and never fails.
func (m *Memory) Close() error {
	var err error
	if m.path != "" {
		m.mu.Lock()
		m.saved = "" // save even what the fingerprint cannot see
		m.mu.Unlock()
		err = m.Save() // keep the sessions for the next daemon
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return err
}

// CreateAgent stores a new agent. A duplicate ID returns ErrConflict.
func (m *Memory) CreateAgent(ctx context.Context, a *core.Agent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil {
		return fmt.Errorf("create agent: nil agent: %w", ErrInvalidArgument)
	}
	if a.ID == "" {
		return fmt.Errorf("create agent: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.agents[a.ID]; ok {
		return fmt.Errorf("agent %s already exists: %w", a.ID, ErrConflict)
	}
	m.agents[a.ID] = cloneAgent(a)
	return nil
}

// GetAgent returns a deep copy of an agent or ErrNotFound.
func (m *Memory) GetAgent(ctx context.Context, id string) (*core.Agent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.agents[id]
	if !ok {
		return nil, fmt.Errorf("agent %s: %w", id, ErrNotFound)
	}
	return cloneAgent(a), nil
}

// UpdateAgent replaces an agent if its stored version equals expectedVersion.
func (m *Memory) UpdateAgent(ctx context.Context, a *core.Agent, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil {
		return fmt.Errorf("update agent: nil agent: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.agents[a.ID]
	if !ok {
		return fmt.Errorf("agent %s: %w", a.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return fmt.Errorf("agent %s version %d != %d: %w", a.ID, cur.Version, expectedVersion, ErrConflict)
	}
	next := cloneAgent(a)
	next.Version = expectedVersion + 1
	m.agents[a.ID] = next
	return nil
}

// DeleteAgent removes an agent. A missing agent returns ErrNotFound.
func (m *Memory) DeleteAgent(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.agents[id]; !ok {
		return fmt.Errorf("agent %s: %w", id, ErrNotFound)
	}
	delete(m.agents, id)
	return nil
}

// ListAgents returns agents matching the filter, ordered by creation time.
func (m *Memory) ListAgents(ctx context.Context, f AgentFilter) ([]*core.Agent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		if f.Name != "" && a.Name != f.Name {
			continue
		}
		if !labelsMatch(a.Labels, f.Label) {
			continue
		}
		out = append(out, cloneAgent(a))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return limitAgents(out, f.Limit), nil
}

// CreateSession stores a new session. A duplicate ID returns ErrConflict.
func (m *Memory) CreateSession(ctx context.Context, s *core.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("create session: nil session: %w", ErrInvalidArgument)
	}
	if s.ID == "" {
		return fmt.Errorf("create session: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.sessions[s.ID]; ok {
		return fmt.Errorf("session %s already exists: %w", s.ID, ErrConflict)
	}
	m.sessions[s.ID] = cloneSession(s)
	return nil
}

// GetSession returns a deep copy of a session or ErrNotFound.
func (m *Memory) GetSession(ctx context.Context, id string) (*core.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	return cloneSession(s), nil
}

// UpdateSession replaces a session if its stored version equals expectedVersion.
func (m *Memory) UpdateSession(ctx context.Context, s *core.Session, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("update session: nil session: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.sessions[s.ID]
	if !ok {
		return fmt.Errorf("session %s: %w", s.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return fmt.Errorf("session %s version %d != %d: %w", s.ID, cur.Version, expectedVersion, ErrConflict)
	}
	next := cloneSession(s)
	next.Version = expectedVersion + 1
	m.sessions[s.ID] = next
	return nil
}

// HeartbeatSession extends a session lease and records the heartbeat time.
func (m *Memory) HeartbeatSession(ctx context.Context, id string, at time.Time, leaseTTL time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	next := cloneSession(s)
	next.HeartbeatAt = at
	next.LeaseExpiry = at.Add(leaseTTL)
	next.UpdatedAt = at
	next.Version++
	m.sessions[id] = next
	return nil
}

// DeleteSession removes a session. A missing session returns ErrNotFound.
func (m *Memory) DeleteSession(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[id]; !ok {
		return fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	delete(m.sessions, id)
	return nil
}

// PurgeSession implements SessionStore.
func (m *Memory) PurgeSession(ctx context.Context, id string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sessions := map[string]bool{id: true}
	tasks := map[string]bool{}
	for grew := true; grew; {
		grew = false
		for tid, t := range m.tasks {
			if !tasks[tid] && (sessions[t.SessionID] || (t.ParentTaskID != "" && tasks[t.ParentTaskID])) {
				tasks[tid] = true
				if t.SessionID != "" {
					sessions[t.SessionID] = true
				}
				grew = true
			}
		}
	}
	_, found := m.sessions[id]
	if !found && len(tasks) == 0 {
		return nil, fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	removed := make([]string, 0, len(sessions))
	for sid := range sessions {
		if _, ok := m.sessions[sid]; ok || sid == id {
			removed = append(removed, sid)
		}
		delete(m.sessions, sid)
	}
	for tid := range tasks {
		delete(m.tasks, tid)
		delete(m.eventSeq, tid)
	}
	kept := m.events[:0]
	for _, e := range m.events {
		if !tasks[e.TaskID] && !(e.TaskID == "" && sessions[e.SessionID]) {
			kept = append(kept, e)
		}
	}
	for i := len(kept); i < len(m.events); i++ {
		m.events[i] = nil
	}
	m.events = kept
	for aid, a := range m.artifacts {
		if tasks[a.TaskID] {
			delete(m.artifacts, aid)
		}
	}
	for cid, c := range m.checkpoints {
		if sessions[c.SessionID] || tasks[c.TaskID] {
			delete(m.checkpoints, cid)
		}
	}
	for aid, a := range m.approvals {
		if tasks[a.TaskID] {
			delete(m.approvals, aid)
		}
	}
	sort.Strings(removed)
	return removed, nil
}

// ListSessions returns sessions matching the filter, ordered by creation time.
func (m *Memory) ListSessions(ctx context.Context, f SessionFilter) ([]*core.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if f.AgentID != "" && s.AgentID != f.AgentID {
			continue
		}
		if f.MachineID != "" && s.MachineID != f.MachineID {
			continue
		}
		if f.Status != "" && s.Status != f.Status {
			continue
		}
		if f.AliveOnly && !s.IsAlive(now) {
			continue
		}
		out = append(out, cloneSession(s))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return limitSessions(out, f.Limit), nil
}

// ExpireSessions marks sessions whose lease has elapsed as offline and returns
// their IDs.
func (m *Memory) ExpireSessions(ctx context.Context, now time.Time) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var expired []string
	for id, s := range m.sessions {
		if s.Status == core.SessionOffline {
			continue
		}
		if s.LeaseExpiry.IsZero() || !s.LeaseExpiry.Before(now) {
			continue
		}
		next := cloneSession(s)
		next.Status = core.SessionOffline
		next.UpdatedAt = now
		next.Version++
		m.sessions[id] = next
		expired = append(expired, id)
	}
	sort.Strings(expired)
	return expired, nil
}

// CreateTask stores a new task. A duplicate ID returns ErrConflict.
func (m *Memory) CreateTask(ctx context.Context, t *core.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return fmt.Errorf("create task: nil task: %w", ErrInvalidArgument)
	}
	if t.ID == "" {
		return fmt.Errorf("create task: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.tasks[t.ID]; ok {
		return fmt.Errorf("task %s already exists: %w", t.ID, ErrConflict)
	}
	m.tasks[t.ID] = cloneTask(t)
	return nil
}

// GetTask returns a deep copy of a task or ErrNotFound.
func (m *Memory) GetTask(ctx context.Context, id string) (*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil, fmt.Errorf("task %s: %w", id, ErrNotFound)
	}
	return cloneTask(t), nil
}

// CompareAndSwapTask applies t only when the stored task is at expectedState
// with expectedVersion, bumping the version. Otherwise it returns ErrConflict.
// Missing tasks return ErrNotFound.
func (m *Memory) CompareAndSwapTask(ctx context.Context, t *core.Task, expectedState core.TaskState, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return fmt.Errorf("compare-and-swap task: nil task: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tasks[t.ID]
	if !ok {
		return fmt.Errorf("task %s: %w", t.ID, ErrNotFound)
	}
	if cur.State != expectedState || cur.Version != expectedVersion {
		return fmt.Errorf("task %s state/version %s/%d != %s/%d: %w",
			t.ID, cur.State, cur.Version, expectedState, expectedVersion, ErrConflict)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	m.tasks[t.ID] = next
	return nil
}

// UpdateTask replaces a task if its stored version equals expectedVersion.
func (m *Memory) UpdateTask(ctx context.Context, t *core.Task, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return fmt.Errorf("update task: nil task: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tasks[t.ID]
	if !ok {
		return fmt.Errorf("task %s: %w", t.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return fmt.Errorf("task %s version %d != %d: %w", t.ID, cur.Version, expectedVersion, ErrConflict)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	m.tasks[t.ID] = next
	return nil
}

// ListTasks returns tasks matching the filter, ordered by creation time.
func (m *Memory) ListTasks(ctx context.Context, f TaskFilter) ([]*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		if f.AgentID != "" && t.AgentID != f.AgentID {
			continue
		}
		if f.SessionID != "" && t.SessionID != f.SessionID {
			continue
		}
		if f.State != "" && t.State != f.State {
			continue
		}
		out = append(out, cloneTask(t))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return limitTasks(out, f.Limit), nil
}

// AppendEvent records an event, assigning a per-task sequence number when the
// event does not carry a newer one.
func (m *Memory) AppendEvent(ctx context.Context, e *core.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e == nil {
		return fmt.Errorf("append event: nil event: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	cp := cloneEvent(e)
	if cp.ID == "" {
		cp.ID = core.NewID(core.PrefixEvent)
	}
	next := m.eventSeq[cp.TaskID] + 1
	if cp.Seq > next {
		next = cp.Seq
	}
	cp.Seq = next
	m.eventSeq[cp.TaskID] = next
	m.events = append(m.events, cp)
	return nil
}

// ListEvents returns events for a task with Seq > afterSeq, ordered by Seq.
func (m *Memory) ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Event, 0)
	for _, e := range m.events {
		if e.TaskID != taskID || e.Seq <= afterSeq {
			continue
		}
		out = append(out, cloneEvent(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// PutArtifact stores or replaces an artifact reference by ID.
func (m *Memory) PutArtifact(ctx context.Context, a *core.Artifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || a.ID == "" {
		return fmt.Errorf("put artifact: missing id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	m.artifacts[a.ID] = cloneArtifact(a)
	return nil
}

// GetArtifact returns a deep copy of an artifact or ErrNotFound.
func (m *Memory) GetArtifact(ctx context.Context, id string) (*core.Artifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.artifacts[id]
	if !ok {
		return nil, fmt.Errorf("artifact %s: %w", id, ErrNotFound)
	}
	return cloneArtifact(a), nil
}

// ListArtifacts returns artifacts for a task ordered by creation time.
func (m *Memory) ListArtifacts(ctx context.Context, taskID string) ([]*core.Artifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Artifact, 0)
	for _, a := range m.artifacts {
		if taskID != "" && a.TaskID != taskID {
			continue
		}
		out = append(out, cloneArtifact(a))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// PutCheckpoint stores or replaces a checkpoint by ID.
func (m *Memory) PutCheckpoint(ctx context.Context, c *core.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil {
		return fmt.Errorf("put checkpoint: nil checkpoint: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	cp := cloneCheckpoint(c)
	if cp.ID == "" {
		cp.ID = core.NewID(core.PrefixCheckpoint)
	}
	m.checkpoints[cp.ID] = cp
	return nil
}

// LatestCheckpoint returns the most recently created checkpoint for a session.
func (m *Memory) LatestCheckpoint(ctx context.Context, sessionID string) (*core.Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var latest *core.Checkpoint
	for _, c := range m.checkpoints {
		if c.SessionID != sessionID {
			continue
		}
		if latest == nil || c.CreatedAt.After(latest.CreatedAt) ||
			(c.CreatedAt.Equal(latest.CreatedAt) && c.ID > latest.ID) {
			latest = c
		}
	}
	if latest == nil {
		return nil, fmt.Errorf("checkpoint for session %s: %w", sessionID, ErrNotFound)
	}
	return cloneCheckpoint(latest), nil
}

// ListCheckpoints returns checkpoints for a session, newest first.
func (m *Memory) ListCheckpoints(ctx context.Context, sessionID string, limit int) ([]*core.Checkpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Checkpoint, 0)
	for _, c := range m.checkpoints {
		if c.SessionID != sessionID {
			continue
		}
		out = append(out, cloneCheckpoint(c))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// CreateApproval stores a new approval request. Duplicate IDs return ErrConflict.
func (m *Memory) CreateApproval(ctx context.Context, a *core.Approval) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || a.ID == "" {
		return fmt.Errorf("create approval: missing id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.approvals[a.ID]; ok {
		return fmt.Errorf("approval %s already exists: %w", a.ID, ErrConflict)
	}
	m.approvals[a.ID] = cloneApproval(a)
	return nil
}

// GetApproval returns a deep copy of an approval or ErrNotFound.
func (m *Memory) GetApproval(ctx context.Context, id string) (*core.Approval, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.approvals[id]
	if !ok {
		return nil, fmt.Errorf("approval %s: %w", id, ErrNotFound)
	}
	return cloneApproval(a), nil
}

// DecideApproval records a decision for a pending approval.
func (m *Memory) DecideApproval(ctx context.Context, id, decision, by string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.approvals[id]
	if !ok {
		return fmt.Errorf("approval %s: %w", id, ErrNotFound)
	}
	next := cloneApproval(a)
	next.State = decision
	next.DecidedBy = by
	decidedAt := at
	next.DecidedAt = &decidedAt
	m.approvals[id] = next
	return nil
}

// AnswerApproval records answers to a question approval.
func (m *Memory) AnswerApproval(ctx context.Context, id string, answers map[string]string, by string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.approvals[id]
	if !ok {
		return fmt.Errorf("approval %s: %w", id, ErrNotFound)
	}
	next := cloneApproval(a)
	next.State = core.ApprovalApproved
	next.DecidedBy = by
	decidedAt := at
	next.DecidedAt = &decidedAt
	next.Answers = make(map[string]string, len(answers))
	for k, v := range answers {
		next.Answers[k] = v
	}
	m.approvals[id] = next
	return nil
}

// ListApprovals returns approvals matching task and state, oldest first.
func (m *Memory) ListApprovals(ctx context.Context, taskID, state string) ([]*core.Approval, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Approval, 0)
	for _, a := range m.approvals {
		if taskID != "" && a.TaskID != taskID {
			continue
		}
		if state != "" && a.State != state {
			continue
		}
		out = append(out, cloneApproval(a))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].RequestedAt.Equal(out[j].RequestedAt) {
			return out[i].RequestedAt.Before(out[j].RequestedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// ClaimIdempotency atomically claims a key for ttl. It returns true when the
// key was newly claimed and false when a live claim already exists.
func (m *Memory) ClaimIdempotency(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	now := time.Now().UTC()
	if expiry, ok := m.idempotency[key]; ok && now.Before(expiry) {
		return false, nil
	}
	m.idempotency[key] = now.Add(ttl)
	return true, nil
}

// ErrInvalidArgument is returned when a store operation receives a nil or
// incomplete value.
var ErrInvalidArgument = fmt.Errorf("invalid argument")

func labelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

func limitAgents(in []*core.Agent, limit int) []*core.Agent {
	if limit > 0 && len(in) > limit {
		return in[:limit]
	}
	return in
}

func limitSessions(in []*core.Session, limit int) []*core.Session {
	if limit > 0 && len(in) > limit {
		return in[:limit]
	}
	return in
}

func limitTasks(in []*core.Task, limit int) []*core.Task {
	if limit > 0 && len(in) > limit {
		return in[:limit]
	}
	return in
}

func cloneAgent(a *core.Agent) *core.Agent {
	if a == nil {
		return nil
	}
	c := *a
	c.Capabilities = cloneStrings(a.Capabilities)
	c.Labels = cloneMap(a.Labels)
	c.Sandbox.AllowedEnv = cloneStrings(a.Sandbox.AllowedEnv)
	return &c
}

func cloneSession(s *core.Session) *core.Session {
	if s == nil {
		return nil
	}
	c := *s
	c.Capabilities = cloneStrings(s.Capabilities)
	if s.Goal != nil {
		g := *s.Goal
		c.Goal = &g
	}
	return &c
}

func cloneTask(t *core.Task) *core.Task {
	if t == nil {
		return nil
	}
	c := *t
	c.Artifacts = cloneStrings(t.Artifacts)
	c.Metadata = cloneMap(t.Metadata)
	c.AcceptedAt = cloneTimePtr(t.AcceptedAt)
	c.StartedAt = cloneTimePtr(t.StartedAt)
	c.FinishedAt = cloneTimePtr(t.FinishedAt)
	return &c
}

func cloneEvent(e *core.Event) *core.Event {
	if e == nil {
		return nil
	}
	c := *e
	c.Data = cloneAnyMap(e.Data)
	return &c
}

func cloneArtifact(a *core.Artifact) *core.Artifact {
	if a == nil {
		return nil
	}
	c := *a
	return &c
}

func cloneCheckpoint(c *core.Checkpoint) *core.Checkpoint {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

func cloneApproval(a *core.Approval) *core.Approval {
	if a == nil {
		return nil
	}
	c := *a
	c.DecidedAt = cloneTimePtr(a.DecidedAt)
	if a.Answers != nil {
		c.Answers = make(map[string]string, len(a.Answers))
		for k, v := range a.Answers {
			c.Answers[k] = v
		}
	}
	if a.Questions != nil {
		c.Questions = make([]core.Question, len(a.Questions))
		for i, q := range a.Questions {
			q.Options = append([]core.QuestionOption(nil), q.Options...)
			c.Questions[i] = q
		}
	}
	return &c
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string(nil), in...)
}

func cloneMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// cloneAnyMap copies the maps and slices that events commonly carry. Arbitrary
// nested values are copied structurally where possible; immutable scalars are
// shared safely.
func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneAny(v)
	}
	return out
}

func cloneAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneAnyMap(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneAny(e)
		}
		return out
	case []string:
		return cloneStrings(x)
	case map[string]string:
		return cloneMap(x)
	default:
		return v
	}
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}
