package store

import (
	"context"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// Memory is a concurrency-safe, in-process Store implementation. It deep-copies
// every value on the way in and on the way out, so callers can never mutate
// stored state. It is intended for tests, local development and as the
// reference implementation of the store semantics.
type Memory struct {
	mu sync.RWMutex

	agents   map[string]*core.Agent
	sessions map[string]*core.Session
	tasks    map[string]*core.Task
	events   []*core.Event
	// newTask wakes the autosave (nil without one): a new task, or a session
	// that is gone.
	newTask chan struct{}
	// interrupted holds the tasks that restore found running, until
	// FinishInterrupted.
	interrupted []cutTask
	// Indexes: eventsByTask is per-task ordered by Seq, tasksBySession and
	// tasksByParent narrow ListTasks, taskByKey answers idempotent replay in
	// O(1), sessionsByAgent narrows ListSessions.
	eventsByTask    map[string][]*core.Event
	tasksBySession  map[string]map[string]bool
	tasksByParent   map[string]map[string]bool
	taskByKey       map[string]string
	tasksOfAgent    map[string]int // how many tasks name the agent
	sessionsByAgent map[string]map[string]bool
	eventSeq        map[string]int64
	artifacts       map[string]*core.Artifact
	checkpoints     map[string]*core.Checkpoint
	checkpointsOf   checkpointOrder // checkpoints_kept.go
	approvals       map[string]*core.Approval
	idempotency     map[string]time.Time
	workflowRuns    map[string]*core.WorkflowRun
	schedules       map[string]*core.Schedule
	scheduleDeletes int64 // so that a deletion is always saved

	closed bool

	spending spendingBook // has its own lock and file (spending.go)

	// path, when set, is the file the store is saved to and restored from
	// (memory_persist.go); saved is the fingerprint of the last save.
	path  string
	saved string
	save  sync.Mutex

	// waiters are the WaitEvents calls that wait for an event, by task: an
	// event wakes those of its own task and nobody else. Guarded by waitMu,
	// which is taken after mu.
	waitMu  sync.Mutex
	waiters map[string]*taskWait
	wakes   int // waiting calls woken so far, for tests

	// appendMu is held while events get their sequence, are written to the
	// session logs and appear in the indexes, so that mu is not held for the
	// disk. It is taken before mu.
	appendMu sync.Mutex

	// logs, when set, keeps events in per-session files (memory_persist.go,
	// PRD-029): firstSeq is the oldest retained sequence per task,
	// streamBytes the retained stream-frame bytes per task, and pruned the
	// events dropped from the live indexes but not yet from events.
	// Guarded by mu.
	logs        *SessionLogs
	firstSeq    map[string]int64
	streamBytes map[string]int
	pruned      map[string]bool
	// unloaded are the finished tasks whose events are in these session logs
	// only (event_unload.go); unlogged are tasks with an event no log took.
	unloaded  map[string][]string
	unlogged  map[string]bool
	migrating bool // events of the state file are not all in the logs yet; guarded by save

	outputs outputEvents

	// encodeCache/encodeSpare is Save's cache of encoded records and encodes how many records the last save had to
	// encode. Guarded by save: a write to a record never touches them.
	encodeCache map[encKey]encoded
	encodeSpare map[encKey]encoded
	unknown     *unknownRecords // of a newer version; set when the store is opened
	encodes     int
	journal     stateJournal // state_journal.go
	texts       taskTexts    // task_texts.go

	// The last good copy (rebuild.go): deletes counts what a person deleted,
	// guarded by mu; the others are guarded by save.
	deletes, goodDeletes int
	goodAt               time.Time
}

// Compile-time assertion that Memory satisfies the full Store interface.
var _ Store = (*Memory)(nil)

// And the optional batched event path (PRD-030).
var _ EventBatchStore = (*Memory)(nil)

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
	if m.workflowRuns == nil {
		m.workflowRuns = make(map[string]*core.WorkflowRun)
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
	if m.eventsByTask == nil {
		m.eventsByTask = make(map[string][]*core.Event)
	}
	if m.tasksBySession == nil {
		m.tasksBySession = make(map[string]map[string]bool)
	}
	if m.tasksByParent == nil {
		m.tasksByParent = make(map[string]map[string]bool)
	}
	if m.tasksOfAgent == nil {
		m.tasksOfAgent = make(map[string]int)
	}
	if m.taskByKey == nil {
		m.taskByKey = make(map[string]string)
	}
	if m.sessionsByAgent == nil {
		m.sessionsByAgent = make(map[string]map[string]bool)
	}
	if m.firstSeq == nil {
		m.firstSeq = make(map[string]int64)
	}
	if m.streamBytes == nil {
		m.streamBytes = make(map[string]int)
	}
	if m.pruned == nil {
		m.pruned = make(map[string]bool)
	}
	if m.unloaded == nil {
		m.unloaded = make(map[string][]string)
	}
	if m.unlogged == nil {
		m.unlogged = make(map[string]bool)
	}
}

// indexEventLocked adds an event to its per-task slice. Events arrive in
// non-decreasing Seq order per task, so the slice stays sorted.
func (m *Memory) indexEventLocked(e *core.Event) {
	m.initLocked()
	m.eventsByTask[e.TaskID] = append(m.eventsByTask[e.TaskID], e)
}

// indexTaskLocked records a task's secondary index entries (session, parent,
// idempotency key). Call after m.tasks[id] is set.
func (m *Memory) indexTaskLocked(t *core.Task) {
	m.initLocked()
	if t.SessionID != "" {
		set := m.tasksBySession[t.SessionID]
		if set == nil {
			set = make(map[string]bool)
			m.tasksBySession[t.SessionID] = set
		}
		set[t.ID] = true
	}
	if t.ParentTaskID != "" {
		set := m.tasksByParent[t.ParentTaskID]
		if set == nil {
			set = make(map[string]bool)
			m.tasksByParent[t.ParentTaskID] = set
		}
		set[t.ID] = true
	}
	if t.AgentID != "" {
		m.tasksOfAgent[t.AgentID]++
	}
	if t.IdempotencyKey != "" {
		if old, ok := m.taskByKey[t.IdempotencyKey]; !ok || old == t.ID {
			m.taskByKey[t.IdempotencyKey] = t.ID
		}
	}
}

//go:noinline
func (m *Memory) unindexTaskLocked(t *core.Task) {
	if t == nil {
		return
	}
	if t.SessionID != "" {
		delete(m.tasksBySession[t.SessionID], t.ID)
	}
	if t.ParentTaskID != "" {
		delete(m.tasksByParent[t.ParentTaskID], t.ID)
	}
	if t.AgentID != "" {
		if m.tasksOfAgent[t.AgentID]--; m.tasksOfAgent[t.AgentID] <= 0 {
			delete(m.tasksOfAgent, t.AgentID)
		}
	}
	if t.IdempotencyKey != "" && m.taskByKey[t.IdempotencyKey] == t.ID {
		delete(m.taskByKey, t.IdempotencyKey)
	}
}

func (m *Memory) indexSessionLocked(s *core.Session) {
	m.initLocked()
	if s.AgentID != "" {
		set := m.sessionsByAgent[s.AgentID]
		if set == nil {
			set = make(map[string]bool)
			m.sessionsByAgent[s.AgentID] = set
		}
		set[s.ID] = true
	}
}

func (m *Memory) rebuildIndexesLocked() {
	m.eventsByTask = make(map[string][]*core.Event)
	for _, e := range m.events {
		if m.pruned[e.ID] {
			continue // dropped from the live window, compacted at the next save
		}
		m.indexEventLocked(e)
	}
	m.tasksBySession = make(map[string]map[string]bool)
	m.tasksByParent = make(map[string]map[string]bool)
	m.taskByKey = make(map[string]string)
	m.tasksOfAgent = make(map[string]int)
	for _, t := range m.tasks {
		m.indexTaskLocked(t)
	}
	m.sessionsByAgent = make(map[string]map[string]bool)
	for _, s := range m.sessions {
		m.indexSessionLocked(s)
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
		m.save.Lock()
		m.goodAt = time.Time{} // the copy is made again
		m.save.Unlock()
		m.mu.Lock()
		m.saved = "" // save even what the fingerprint cannot see
		m.mu.Unlock()
		err = m.Save() // keep the sessions for the next daemon
		m.save.Lock()
		again := m.journal.base != ""
		m.journal.base, m.journal.closing = "", true
		if again {
			m.goodAt = time.Time{}
		}
		m.save.Unlock()
		if err == nil && again { // one file, which older versions read too
			m.mu.Lock()
			m.saved = ""
			m.mu.Unlock()
			err = m.Save()
		}
	}
	m.texts.files.Lock()
	m.texts.shut()
	m.texts.files.Unlock()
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
		return errs.Errorf("create agent: nil agent: %w", ErrInvalidArgument)
	}
	if a.ID == "" {
		return errs.Errorf("create agent: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.agents[a.ID]; ok {
		return errs.Errorf("agent %s already exists: %w", a.ID, ErrConflict)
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
	a, ok := m.agents[id]
	m.mu.RUnlock()
	if !ok {
		return nil, errs.Errorf("agent %s: %w", id, ErrNotFound)
	}
	return cloneAgent(a), nil // records are replaced, never changed in place
}

// UpdateAgent replaces an agent if its stored version equals expectedVersion.
func (m *Memory) UpdateAgent(ctx context.Context, a *core.Agent, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil {
		return errs.Errorf("update agent: nil agent: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.agents[a.ID]
	if !ok {
		return errs.Errorf("agent %s: %w", a.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return errs.Errorf("agent %s version %d != %d: %w", a.ID, cur.Version, expectedVersion, ErrConflict)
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
		return errs.Errorf("agent %s: %w", id, ErrNotFound)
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
	out := make([]*core.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		if f.Name != "" && a.Name != f.Name {
			continue
		}
		if !labelsMatch(a.Labels, f.Label) {
			continue
		}
		if f.ExcludeAuto && a.Labels["auto"] == "true" {
			continue
		}
		out = append(out, a)
	}
	m.mu.RUnlock()
	out = pageOf(out, f.Page, f.Descending, f.Limit, func(a *core.Agent) (time.Time, string) { return a.CreatedAt, a.ID })
	return cloneAll(out, cloneAgent), nil
}

// ReapAgents implements AgentStore: it deletes auto-created agents that no
// session, task or approval references (PRD-035).
func (m *Memory) ReapAgents(ctx context.Context, opts AgentReapOptions) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reapAgentsLocked(opts), nil
}

// agentInUseLocked reports whether a session or a task names the agent. An
// approval names an agent only through its task or session. Hold mu.
func (m *Memory) agentInUseLocked(id string) bool {
	if m.tasksOfAgent[id] > 0 {
		return true
	}
	for sid := range m.sessionsByAgent[id] {
		if s := m.sessions[sid]; s != nil && s.AgentID == id {
			return true // the index may keep a session that changed agent
		}
	}
	return false
}

// reapAgentsLocked deletes (or, with DryRun, reports) unreferenced auto
// agents. Hold mu: the reference check and the delete are one critical
// section, so a concurrently created session cannot be orphaned.
func (m *Memory) reapAgentsLocked(opts AgentReapOptions) []string {
	if len(m.agents) == 0 {
		return nil
	}
	createdBy := make(map[string]bool, len(opts.CreatedBy))
	for _, id := range opts.CreatedBy {
		createdBy[id] = true
	}
	var out []string
	for id, a := range m.agents {
		if a.Labels["auto"] != "true" {
			continue // hand-made agents are never reaped
		}
		if len(createdBy) > 0 && !createdBy[a.Labels["created_by"]] {
			continue
		}
		if !opts.Before.IsZero() && !a.CreatedAt.Before(opts.Before) {
			continue
		}
		if m.agentInUseLocked(id) {
			continue
		}
		out = append(out, id)
		if !opts.DryRun {
			delete(m.agents, id)
		}
	}
	sort.Strings(out)
	return out
}

// CreateSession stores a new session. A duplicate ID returns ErrConflict.
func (m *Memory) CreateSession(ctx context.Context, s *core.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return errs.Errorf("create session: nil session: %w", ErrInvalidArgument)
	}
	if s.ID == "" {
		return errs.Errorf("create session: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.sessions[s.ID]; ok {
		return errs.Errorf("session %s already exists: %w", s.ID, ErrConflict)
	}
	m.sessions[s.ID] = cloneSession(s)
	m.indexSessionLocked(m.sessions[s.ID])
	return nil
}

// GetSession returns a deep copy of a session or ErrNotFound.
func (m *Memory) GetSession(ctx context.Context, id string) (*core.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	s, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok {
		return nil, errs.Errorf("session %s: %w", id, ErrNotFound)
	}
	return cloneSession(s), nil // records are replaced, never changed in place
}

// UpdateSession replaces a session if its stored version equals expectedVersion.
func (m *Memory) UpdateSession(ctx context.Context, s *core.Session, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return errs.Errorf("update session: nil session: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.sessions[s.ID]
	if !ok {
		return errs.Errorf("session %s: %w", s.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return errs.Errorf("session %s version %d != %d: %w", s.ID, cur.Version, expectedVersion, ErrConflict)
	}
	next := cloneSession(s)
	next.Version = expectedVersion + 1
	m.sessions[s.ID] = next
	m.indexSessionLocked(next)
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
		return errs.Errorf("session %s: %w", id, ErrNotFound)
	}
	next := cloneSession(s)
	next.HeartbeatAt = at
	next.LeaseExpiry = at.Add(leaseTTL)
	next.UpdatedAt = at
	next.Version++
	m.sessions[id] = next
	m.indexSessionLocked(next)
	return nil
}

// DeleteSession removes a session. A missing session returns ErrNotFound.
func (m *Memory) DeleteSession(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; !ok {
		return errs.Errorf("session %s: %w", id, ErrNotFound)
	} else if s.AgentID != "" {
		delete(m.sessionsByAgent[s.AgentID], id)
	}
	delete(m.sessions, id)
	m.deletes++
	return nil
}

// PurgeSession implements SessionStore.
func (m *Memory) PurgeSession(ctx context.Context, id string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.appendMu.Lock() // no event of the session is on its way to a log
	defer m.appendMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	sessions := map[string]bool{id: true}
	tasks := map[string]bool{}
	// Follow the indexes from the session to its tasks, their subagents'
	// tasks and those subagents' sessions.
	for todo := []map[string]bool{m.tasksBySession[id]}; len(todo) > 0; {
		found := todo[0]
		todo = todo[1:]
		for tid := range found {
			t := m.tasks[tid]
			if t == nil || tasks[tid] {
				continue
			}
			tasks[tid] = true
			todo = append(todo, m.tasksByParent[tid])
			if t.SessionID != "" && !sessions[t.SessionID] {
				sessions[t.SessionID] = true
				todo = append(todo, m.tasksBySession[t.SessionID])
			}
		}
	}
	_, found := m.sessions[id]
	if !found && len(tasks) == 0 {
		return nil, errs.Errorf("session %s: %w", id, ErrNotFound)
	}
	defer m.saveSoon() // what was deleted does not stay in the file
	m.deletes++
	removed := make([]string, 0, len(sessions))
	for sid := range sessions {
		s, ok := m.sessions[sid]
		if ok || sid == id {
			removed = append(removed, sid)
		}
		if ok {
			delete(m.sessionsByAgent[s.AgentID], sid)
		}
		delete(m.sessions, sid)
		delete(m.tasksBySession, sid)
	}
	for tid := range tasks {
		m.unindexTaskLocked(m.tasks[tid])
		delete(m.tasksByParent, tid)
		delete(m.eventsByTask, tid)
		m.texts.forget(tid)
		delete(m.tasks, tid)
		delete(m.eventSeq, tid)
		delete(m.firstSeq, tid)
		delete(m.streamBytes, tid)
		delete(m.unloaded, tid)
		delete(m.unlogged, tid)
	}
	kept := m.events[:0]
	for _, e := range m.events {
		if !tasks[e.TaskID] && !(e.TaskID == "" && sessions[e.SessionID]) {
			kept = append(kept, e)
			continue
		}
		delete(m.pruned, e.ID)
	}
	for i := len(kept); i < len(m.events); i++ {
		m.events[i] = nil
	}
	m.events = kept
	if loose := m.eventsByTask[""]; len(loose) > 0 {
		m.eventsByTask[""] = slices.DeleteFunc(loose, func(e *core.Event) bool { return sessions[e.SessionID] })
	}
	for aid, a := range m.artifacts {
		if tasks[a.TaskID] {
			delete(m.artifacts, aid)
		}
	}
	for cid, c := range m.checkpoints {
		if sessions[c.SessionID] || tasks[c.TaskID] {
			delete(m.checkpoints, cid)
			delete(m.checkpointsOf, c.TaskID)
		}
	}
	for aid, a := range m.approvals {
		if tasks[a.TaskID] {
			delete(m.approvals, aid)
		}
	}
	for rid, r := range m.workflowRuns {
		if sessions[r.SessionID] {
			delete(m.workflowRuns, rid)
		}
	}
	if m.logs != nil {
		for sid := range sessions {
			_ = m.logs.Delete(sid)
		}
		// Events from before a task had its session (a subagent's
		// task.accepted).
		_ = m.logs.dropTasks(unassignedLog, tasks)
	}
	// The sessions' own auto-created agents go with them, unless something
	// that remains still references them (PRD-035).
	m.reapAgentsLocked(AgentReapOptions{CreatedBy: removed})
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
	var candidates []*core.Session
	if f.AgentID != "" {
		for id := range m.sessionsByAgent[f.AgentID] {
			if s, ok := m.sessions[id]; ok {
				candidates = append(candidates, s)
			}
		}
	} else {
		candidates = make([]*core.Session, 0, len(m.sessions))
		for _, s := range m.sessions {
			candidates = append(candidates, s)
		}
	}
	m.mu.RUnlock()
	out := make([]*core.Session, 0, len(candidates))
	for _, s := range candidates {
		if f.AgentID != "" && s.AgentID != f.AgentID {
			continue
		}
		if f.MachineID != "" && s.MachineID != f.MachineID {
			continue
		}
		if f.SpawnedBy != "" && (s.SpawnedBy == nil || s.SpawnedBy.SessionID != f.SpawnedBy) {
			continue
		}
		if f.Status != "" && s.Status != f.Status {
			continue
		}
		if f.AliveOnly && !s.IsAlive(now) {
			continue
		}
		if f.Named && s.Title == "" || f.Archived && !s.Archived {
			continue
		}
		if !pathWithin(s.Workspace, f.ProjectDir) {
			continue
		}
		out = append(out, s)
	}
	out = pageOf(out, f.Page, f.Descending, f.Limit, func(s *core.Session) (time.Time, string) { return s.CreatedAt, s.ID })
	return cloneAll(out, cloneSession), nil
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
		m.indexSessionLocked(next)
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
		return errs.Errorf("create task: nil task: %w", ErrInvalidArgument)
	}
	if t.ID == "" {
		return errs.Errorf("create task: empty id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.tasks[t.ID]; ok {
		return errs.Errorf("task %s already exists: %w", t.ID, ErrConflict)
	}
	m.tasks[t.ID] = cloneTask(t)
	m.indexTaskLocked(m.tasks[t.ID])
	m.saveSoon()
	return nil
}

// saveSoon wakes the autosave.
func (m *Memory) saveSoon() {
	select {
	case m.newTask <- struct{}{}:
	default:
	}
}

// GetTask returns a deep copy of a task or ErrNotFound.
func (m *Memory) GetTask(ctx context.Context, id string) (*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.texts.files.RLock()
	defer m.texts.files.RUnlock()
	m.mu.RLock()
	t, ok := m.tasks[id]
	away := m.texts.away[id]
	m.mu.RUnlock()
	if !ok {
		return nil, errs.Errorf("task %s: %w", id, ErrNotFound)
	}
	return m.taskWithText(t, away) // records are replaced, never changed in place
}

// CompareAndSwapTask applies t only when the stored task is at expectedState
// with expectedVersion, bumping the version. Otherwise it returns ErrConflict.
// Missing tasks return ErrNotFound.
func (m *Memory) CompareAndSwapTask(ctx context.Context, t *core.Task, expectedState core.TaskState, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return errs.Errorf("compare-and-swap task: nil task: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tasks[t.ID]
	if !ok {
		return errs.Errorf("task %s: %w", t.ID, ErrNotFound)
	}
	if cur.State != expectedState || cur.Version != expectedVersion {
		return errs.Errorf("task %s state/version %s/%d != %s/%d: %w",
			t.ID, cur.State, cur.Version, expectedState, expectedVersion, ErrConflict)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	m.unindexTaskLocked(m.tasks[t.ID])
	m.texts.forget(t.ID)
	m.tasks[t.ID] = next
	m.indexTaskLocked(next)
	return nil
}

// UpdateTask replaces a task if its stored version equals expectedVersion.
func (m *Memory) UpdateTask(ctx context.Context, t *core.Task, expectedVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return errs.Errorf("update task: nil task: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tasks[t.ID]
	if !ok {
		return errs.Errorf("task %s: %w", t.ID, ErrNotFound)
	}
	if cur.Version != expectedVersion {
		return errs.Errorf("task %s version %d != %d: %w", t.ID, cur.Version, expectedVersion, ErrConflict)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	m.unindexTaskLocked(m.tasks[t.ID])
	m.texts.forget(t.ID)
	m.tasks[t.ID] = next
	m.indexTaskLocked(next)
	return nil
}

// ListTasks returns tasks matching the filter, ordered by creation time.
func (m *Memory) ListTasks(ctx context.Context, f TaskFilter) ([]*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	var candidates []*core.Task
	switch {
	case f.ParentTaskID != "":
		for id := range m.tasksByParent[f.ParentTaskID] {
			if t, ok := m.tasks[id]; ok {
				candidates = append(candidates, t)
			}
		}
	case f.SessionID != "":
		for id := range m.tasksBySession[f.SessionID] {
			if t, ok := m.tasks[id]; ok {
				candidates = append(candidates, t)
			}
		}
	default:
		candidates = make([]*core.Task, 0, len(m.tasks))
		for _, t := range m.tasks {
			candidates = append(candidates, t)
		}
	}
	m.mu.RUnlock()
	out := make([]*core.Task, 0, len(candidates))
	for _, t := range candidates {
		if f.AgentID != "" && t.AgentID != f.AgentID {
			continue
		}
		if f.SessionID != "" && t.SessionID != f.SessionID {
			continue
		}
		if f.ParentTaskID != "" && t.ParentTaskID != f.ParentTaskID {
			continue
		}
		if f.State != "" && t.State != f.State {
			continue
		}
		if f.Roots && t.ParentTaskID != "" {
			continue
		}
		if f.Resumable && (t.ParentTaskID != "" || t.SessionID == "" || t.Metadata["no_session_persistence"] == "true") {
			continue
		}
		if f.ExactDir && f.ProjectDir != "" && t.Metadata["project_dir"] != f.ProjectDir {
			continue
		}
		if !pathWithin(t.Metadata["project_dir"], f.ProjectDir) {
			continue
		}
		out = append(out, t)
	}
	if f.LatestPerSession {
		out = latestPerSession(out)
	}
	out = pageOf(out, f.Page, f.Descending, f.Limit, func(t *core.Task) (time.Time, string) { return t.CreatedAt, t.ID })
	if f.NoTexts {
		return cloneAll(out, cloneTask), nil
	}
	m.texts.files.RLock()
	defer m.texts.files.RUnlock()
	return m.tasksWithText(out)
}

// listLess orders rows by (created_at, id), ascending or descending.
func listLess(at time.Time, aid string, bt time.Time, bid string, desc bool) bool {
	if !at.Equal(bt) {
		if desc {
			return at.After(bt)
		}
		return at.Before(bt)
	}
	if desc {
		return aid > bid
	}
	return aid < bid
}

// pageOf orders rows and returns the page behind the cursor (nil for the
// first), up to limit. It reorders and overwrites rows. For a short page of
// many rows only the page is kept in order, not everything.
func pageOf[T any](rows []T, page *Page, desc bool, limit int, key func(T) (time.Time, string)) []T {
	less := func(a, b T) bool {
		at, aid := key(a)
		bt, bid := key(b)
		return listLess(at, aid, bt, bid, desc)
	}
	if page != nil {
		rows = slices.DeleteFunc(rows, func(v T) bool {
			at, id := key(v)
			return !listLess(page.AfterCreatedAt, page.AfterID, at, id, desc)
		})
	}
	if limit <= 0 || limit > len(rows)/8 {
		sort.Slice(rows, func(i, j int) bool { return less(rows[i], rows[j]) })
		if limit > 0 && len(rows) > limit {
			rows = rows[:limit]
		}
		return rows
	}
	top := make([]T, 0, limit+1)
	for _, v := range rows {
		if len(top) == limit && !less(v, top[limit-1]) {
			continue
		}
		at := sort.Search(len(top), func(i int) bool { return less(v, top[i]) })
		top = slices.Insert(top, at, v)
		top = top[:min(len(top), limit)]
	}
	return top
}

// latestPerSession keeps the newest task (by created_at, id) of each session.
func latestPerSession(in []*core.Task) []*core.Task {
	newest := make(map[string]*core.Task, len(in))
	for _, t := range in {
		if o := newest[t.SessionID]; o == nil || listLess(o.CreatedAt, o.ID, t.CreatedAt, t.ID, false) {
			newest[t.SessionID] = t
		}
	}
	return slices.DeleteFunc(in, func(t *core.Task) bool { return newest[t.SessionID] != t })
}

// pathWithin reports whether p is dir itself or a folder below it. An empty
// dir matches everything.
func pathWithin(p, dir string) bool {
	if dir == "" {
		return true
	}
	if p == dir {
		return true
	}
	rest, ok := strings.CutPrefix(p, dir)
	return ok && (os.IsPathSeparator(dir[len(dir)-1]) || os.IsPathSeparator(rest[0]))
}

// AppendEvent records an event, assigning a per-task sequence number when the
// event does not carry a newer one.
func (m *Memory) AppendEvent(ctx context.Context, e *core.Event) error {
	return m.AppendEvents(ctx, []*core.Event{e})
}

// AppendEvents records a batch of events, assigning per-task sequence numbers
// in input order (PRD-030). They are in the session logs before a reader sees
// them or the call returns.
func (m *Memory) AppendEvents(ctx context.Context, events []*core.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, e := range events {
		if e == nil {
			return errs.Errorf("append event: nil event: %w", ErrInvalidArgument)
		}
	}
	if len(events) == 0 {
		return nil
	}
	m.appendMu.Lock()
	defer m.appendMu.Unlock()
	stored := make([]*core.Event, len(events))
	logOf := make([]string, len(events))
	last := make(map[string]int64, 1)
	var sessions []string
	bySession := map[string][]*core.Event{}
	m.mu.RLock()
	for i, e := range events {
		cp := cloneEvent(e)
		if cp.ID == "" {
			cp.ID = core.NewID(core.PrefixEvent)
		}
		seq, ok := last[cp.TaskID]
		if !ok {
			seq = m.eventSeq[cp.TaskID]
		}
		cp.Seq = max(cp.Seq, seq+1)
		last[cp.TaskID] = cp.Seq
		stored[i] = cp
		if m.logs != nil {
			sid := m.sessionOfLocked(cp)
			logOf[i] = sid
			if bySession[sid] == nil {
				sessions = append(sessions, sid)
			}
			bySession[sid] = append(bySession[sid], cp)
		}
	}
	m.mu.RUnlock()
	// A full disk is no error: the log keeps what it could not write, and goes
	// on when there is room.
	var err error
	refused := map[string]bool{}
	for _, sid := range sessions {
		if e := m.logs.AppendAll(sid, bySession[sid]); e != nil {
			refused[sid] = true
			if err == nil {
				err = errs.Errorf("append event to session log: %w", e)
			}
		}
	}
	m.mu.Lock()
	m.initLocked()
	for i, cp := range stored {
		events[i].Seq = cp.Seq
		m.appendEventLocked(cp, logOf[i])
		if refused[logOf[i]] {
			m.unlogged[cp.TaskID] = true
		}
	}
	m.mu.Unlock()
	for task := range last {
		m.wakeWaiters(task)
	}
	return err
}

// appendEventLocked makes a stored event visible. log is the session log it
// was written to. Hold mu.
func (m *Memory) appendEventLocked(cp *core.Event, log string) {
	m.eventSeq[cp.TaskID] = cp.Seq
	m.events = append(m.events, cp)
	m.indexEventLocked(cp)
	if drop := m.outputs.add(cp); drop != 0 {
		m.dropEventLocked(cp.TaskID, drop)
	}
	if m.logs != nil {
		m.retainLocked(cp)
		if at, ok := m.unloaded[cp.TaskID]; ok && !slices.Contains(at, log) {
			m.unloaded[cp.TaskID] = append(at, log)
		}
	}
}

// dropEventLocked forgets a superseded event. It is among the newest, so both
// lists are searched from their end. Hold mu.
func (m *Memory) dropEventLocked(task string, seq int64) {
	drop := func(events []*core.Event) []*core.Event {
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Seq == seq && events[i].TaskID == task {
				return slices.Delete(events, i, i+1)
			}
		}
		return events
	}
	m.eventsByTask[task] = drop(m.eventsByTask[task])
	m.events = drop(m.events)
}

// sessionOfLocked is the session an event belongs to: its own, else its
// task's, else the shared "_unassigned" log. Hold mu.
func (m *Memory) sessionOfLocked(e *core.Event) string {
	if e.SessionID != "" {
		return e.SessionID
	}
	if t := m.tasks[e.TaskID]; t != nil && t.SessionID != "" {
		return t.SessionID
	}
	return unassignedLog
}

// retainLocked bounds the live stream-frame tail of an event's task to the
// session log's DeltaBytes. The dropped events stay in m.events until the
// next Save compacts them (PRD-029). Hold mu.
func (m *Memory) retainLocked(e *core.Event) {
	task := e.TaskID
	if task == "" {
		return
	}
	if m.firstSeq[task] == 0 {
		m.firstSeq[task] = e.Seq
	}
	if !core.EventIsStreamFrame(e) {
		return
	}
	m.streamBytes[task] += eventLineLen(e)
	bound := m.logs.DeltaBytes
	if m.streamBytes[task] <= bound {
		return
	}
	all := m.eventsByTask[task]
	keep := all[:0]
	kept := 0
	// Newest first: find the frames to keep, then filter in order.
	drop := make(map[string]bool)
	for i := len(all) - 1; i >= 0; i-- {
		old := all[i]
		if core.EventIsStreamFrame(old) {
			n := eventLineLen(old)
			if kept > 0 && kept+n > bound/2 {
				drop[old.ID] = true
				continue
			}
			kept += n
		}
	}
	for _, old := range all {
		if drop[old.ID] {
			m.pruned[old.ID] = true
			continue
		}
		keep = append(keep, old)
	}
	m.eventsByTask[task] = keep
	m.streamBytes[task] = kept
	m.firstSeq[task] = 0
	for _, old := range keep {
		if m.firstSeq[task] == 0 || old.Seq < m.firstSeq[task] {
			m.firstSeq[task] = old.Seq
		}
	}
}

// gapEvent tells a reader once that its cursor is below the retained window.
func gapEvent(taskID string, afterSeq, oldest int64) *core.Event {
	return &core.Event{
		TaskID: taskID,
		Seq:    oldest,
		Type:   "events.gap",
		Data:   map[string]any{"requested_after": afterSeq, "oldest_seq": oldest},
		At:     time.Now().UTC(),
	}
}

// taskWait is the WaitEvents calls that wait for one task.
type taskWait struct {
	calls int
	ch    chan struct{} // closed when an event of the task is there
}

// waiter joins the calls that wait for the task. Hold mu, for reading at
// least, since the look that found no event.
func (m *Memory) waiter(taskID string) *taskWait {
	m.waitMu.Lock()
	defer m.waitMu.Unlock()
	w := m.waiters[taskID]
	if w == nil {
		if m.waiters == nil {
			m.waiters = make(map[string]*taskWait)
		}
		w = &taskWait{ch: make(chan struct{})}
		m.waiters[taskID] = w
	}
	w.calls++
	return w
}

// leave takes a call that gave up out of the waiting ones.
func (m *Memory) leave(taskID string, w *taskWait) {
	m.waitMu.Lock()
	defer m.waitMu.Unlock()
	if w.calls--; w.calls == 0 && m.waiters[taskID] == w {
		delete(m.waiters, taskID)
	}
}

func (m *Memory) wakeWaiters(taskID string) {
	m.waitMu.Lock()
	defer m.waitMu.Unlock()
	if w := m.waiters[taskID]; w != nil {
		m.wakes += w.calls
		close(w.ch)
		delete(m.waiters, taskID)
	}
}

// eventsAfterLocked is what the store holds of a task after afterSeq, up to
// limit, and the oldest sequence it holds. The slice is a copy, but the
// events are the stored ones: clone them before they leave the store. Hold mu.
func (m *Memory) eventsAfterLocked(taskID string, afterSeq int64, limit int) ([]*core.Event, int64) {
	all := m.eventsByTask[taskID]
	i := sort.Search(len(all), func(i int) bool { return all[i].Seq > afterSeq })
	end := len(all)
	if limit > 0 && end-i > limit {
		end = i + limit
	}
	return slices.Clone(all[i:end]), m.firstSeq[taskID]
}

// readerPage clones events for a reader and tells it first if its cursor is
// below the oldest one retained.
func readerPage(taskID string, events []*core.Event, afterSeq, first int64) []*core.Event {
	out := make([]*core.Event, 0, len(events)+1)
	if len(events) > 0 && first > 1 && afterSeq < first {
		out = append(out, gapEvent(taskID, afterSeq, first))
	}
	for _, e := range events {
		out = append(out, cloneEvent(e))
	}
	return out
}

// WaitEvents implements EventNotifier: it blocks until events after afterSeq
// exist for taskID or ctx ends, with no polling.
func (m *Memory) WaitEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	for {
		// As ListEvents does: a caller that goes on until one of the two has
		// something would never end when they disagree.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m.mu.RLock()
		if logs, ok := m.unloaded[taskID]; ok {
			more, w := m.eventSeq[taskID] > afterSeq, m.waiter(taskID)
			m.mu.RUnlock()
			if more {
				after, first, err := m.loggedEvents(taskID, logs, afterSeq)
				if err != nil || len(after) > 0 {
					m.leave(taskID, w)
					return pageEvents(taskID, after, afterSeq, first, limit), err
				}
			}
			select {
			case <-ctx.Done():
				m.leave(taskID, w)
				return nil, ctx.Err()
			case <-w.ch:
			}
			continue
		}
		events, first := m.eventsAfterLocked(taskID, afterSeq, limit)
		if len(events) > 0 {
			m.mu.RUnlock()
			return readerPage(taskID, events, afterSeq, first), nil
		}
		w := m.waiter(taskID)
		m.mu.RUnlock()
		select {
		case <-ctx.Done():
			m.leave(taskID, w)
			return nil, ctx.Err()
		case <-w.ch:
		}
	}
}

// ListEvents returns events for a task with Seq > afterSeq, ordered by Seq.
func (m *Memory) ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	if logs, ok := m.unloaded[taskID]; ok {
		more := m.eventSeq[taskID] > afterSeq
		m.mu.RUnlock()
		if !more {
			return []*core.Event{}, nil
		}
		after, first, err := m.loggedEvents(taskID, logs, afterSeq)
		if err != nil {
			return nil, errs.Errorf("list events of %s: %w", taskID, err)
		}
		return pageEvents(taskID, after, afterSeq, first, limit), nil
	}
	events, first := m.eventsAfterLocked(taskID, afterSeq, limit)
	m.mu.RUnlock()
	return readerPage(taskID, events, afterSeq, first), nil
}

// SessionEvents implements SessionEventStore over the per-session logs.
func (m *Memory) SessionEvents(ctx context.Context, sessionID string) ([]*core.Event, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if m.logs == nil {
		return nil, false, nil
	}
	events, err := m.logs.Load(sessionID)
	if err != nil {
		return nil, true, err
	}
	return events, true, nil
}

// PutArtifact stores or replaces an artifact reference by ID.
func (m *Memory) PutArtifact(ctx context.Context, a *core.Artifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || a.ID == "" {
		return errs.Errorf("put artifact: missing id: %w", ErrInvalidArgument)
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
		return nil, errs.Errorf("artifact %s: %w", id, ErrNotFound)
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
		return errs.Errorf("put checkpoint: nil checkpoint: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	cp := cloneCheckpoint(c)
	if cp.ID == "" {
		cp.ID = core.NewID(core.PrefixCheckpoint)
	}
	m.checkpoints[cp.ID] = cp
	m.noteCheckpointLocked(cp)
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
		return nil, errs.Errorf("checkpoint for session %s: %w", sessionID, ErrNotFound)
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
		return errs.Errorf("create approval: missing id: %w", ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	if _, ok := m.approvals[a.ID]; ok {
		return errs.Errorf("approval %s already exists: %w", a.ID, ErrConflict)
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
		return nil, errs.Errorf("approval %s: %w", id, ErrNotFound)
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
		return errs.Errorf("approval %s: %w", id, ErrNotFound)
	}
	if a.State != core.ApprovalPending {
		return errDecided(a)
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
		return errs.Errorf("approval %s: %w", id, ErrNotFound)
	}
	if a.State != core.ApprovalPending {
		return errDecided(a)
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

// ListSubagents implements SubagentStore: child tasks of parentTaskID in
// creation order, without scanning unrelated tasks.
func (m *Memory) ListSubagents(ctx context.Context, parentTaskID string, limit int) ([]*core.Task, error) {
	return m.ListTasks(ctx, TaskFilter{ParentTaskID: parentTaskID, Limit: limit})
}

// FindTaskByIdempotencyKey implements TaskLookupStore in O(1).
func (m *Memory) FindTaskByIdempotencyKey(ctx context.Context, key string) (*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	id, ok := m.taskByKey[key]
	m.mu.RUnlock()
	if !ok {
		return nil, errs.Errorf("idempotent task: %w", ErrNotFound)
	}
	t, err := m.GetTask(ctx, id)
	if err != nil {
		return nil, errs.Errorf("idempotent task: %w", err)
	}
	return t, nil
}

// ErrInvalidArgument is returned when a store operation receives a nil or
// incomplete value.
var ErrInvalidArgument = errs.Errorf("invalid argument")

func labelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

// cloneAll replaces each stored record of a list by the caller's own copy. It
// is the last step of a list, so that a page costs its rows and not the store.
func cloneAll[T any](in []*T, clone func(*T) *T) []*T {
	for i, v := range in {
		in[i] = clone(v)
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
	c.Capabilities, c.SkillHooks, c.PullRequests = cloneStrings(s.Capabilities), cloneStrings(s.SkillHooks), cloneStrings(s.PullRequests)
	c.SkillFolders = cloneStrings(s.SkillFolders)
	if s.Opened != nil {
		c.Opened = &core.SessionOpened{At: s.Opened.At, Metadata: maps.Clone(s.Opened.Metadata)}
	}
	if s.Goal != nil {
		g := *s.Goal
		c.Goal = &g
	}
	if s.Worktree != nil {
		w := *s.Worktree
		c.Worktree = &w
	}
	if s.SpawnedBy != nil {
		o := *s.SpawnedBy
		c.SpawnedBy = &o
	}
	if s.Remote != nil {
		r := *s.Remote
		r.Notified = cloneStrings(s.Remote.Notified)
		r.Askers = cloneStrings(s.Remote.Askers)
		r.Joined = slices.Clone(s.Remote.Joined)
		c.Remote = &r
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
