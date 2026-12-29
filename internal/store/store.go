// Package store defines the persistence contracts for OnlyBash and provides
// in-memory and PostgreSQL implementations.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Common errors.
var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict: version mismatch or duplicate")
	ErrLeaseExpired     = errors.New("lease expired")
	ErrDuplicateIDemKey = errors.New("duplicate idempotency key")
	// ErrNoEventWait is returned by a store whose event waiter is not
	// available; callers fall back to polling.
	ErrNoEventWait = errors.New("event wait unsupported")
)

// Page is a keyset cursor. It continues a list after the row with
// (AfterCreatedAt, AfterID), matching the (created_at, id) order every list
// uses. Because the cursor is self-contained, a row deleted between pages
// does not break the next page.
type Page struct {
	AfterCreatedAt time.Time
	AfterID        string
}

// AgentFilter narrows agent listing.
type AgentFilter struct {
	Name  string
	Label map[string]string
	// ExcludeAuto skips agents labelled auto=true (the ones a CLI session
	// creates for itself; PRD-035).
	ExcludeAuto bool
	// Descending reverses the (created_at, id) order; Page is compared
	// against that order.
	Descending bool
	Page       *Page
	Limit      int
}

// AgentReapOptions selects the auto-created agents a reap may delete
// (PRD-035). Only agents labelled auto=true are ever candidates: hand-made
// agents are never reaped.
type AgentReapOptions struct {
	// CreatedBy limits the reap to agents whose created_by label is one of
	// these session ids. PurgeSession passes the sessions it removed so a
	// purge only touches the agents those sessions owned. Empty means any
	// auto agent.
	CreatedBy []string
	// Before deletes only agents created before it. Zero means no age
	// limit.
	Before time.Time
	// DryRun reports the agents that would be deleted without deleting
	// them.
	DryRun bool
}

// AgentRetentionCutoff is the creation-time bound for a retention window in
// days: -1 disables the reaper (ok=false), 0 reaps any unreferenced agent, and
// n keeps agents younger than n days.
func AgentRetentionCutoff(days int, now time.Time) (before time.Time, ok bool) {
	if days < 0 {
		return time.Time{}, false
	}
	return now.Add(-time.Duration(days) * 24 * time.Hour), true
}

// TaskFilter narrows task listing.
type TaskFilter struct {
	_         [0]func()
	AgentID   string
	SessionID string
	State     core.TaskState
	// ParentTaskID narrows to subagent tasks spawned by this task.
	ParentTaskID string
	// ProjectDir keeps tasks whose metadata project_dir is that folder or
	// below it.
	ProjectDir string
	// ExactDir narrows ProjectDir to the folder itself, without the folders
	// below it.
	ExactDir bool
	// Resumable keeps what a person can resume: top-level tasks that belong
	// to a session and were not run with no_session_persistence.
	Resumable bool
	// Roots keeps top-level tasks only (parent_task_id == "").
	Roots bool
	// LatestPerSession keeps one task per session: the newest by
	// (created_at, id). Applied after the other filters, before Page and
	// Limit.
	LatestPerSession bool
	// Descending reverses the (created_at, id) order; Page is compared
	// against that order.
	Descending bool
	Page       *Page
	Limit      int
	// NoTexts is for who does not look at Input, Result and Error: they may be
	// missing then, and need not be read from the disk. Such a task must not be
	// given back to UpdateTask.
	NoTexts bool
}

// SessionFilter narrows session listing.
type SessionFilter struct {
	_         [0]func()
	AgentID   string
	MachineID string
	// SpawnedBy keeps the sessions started by spawn_session from this
	// session (core.Session.SpawnedBy.SessionID).
	SpawnedBy string
	Status    core.SessionStatus
	AliveOnly bool
	// Named keeps the sessions that have a title.
	Named bool
	// Archived keeps those that are archived.
	Archived bool
	// ProjectDir keeps sessions whose workspace is that folder or below it.
	ProjectDir string
	// Descending reverses the (created_at, id) order; Page is compared
	// against that order.
	Descending bool
	Page       *Page
	Limit      int
}

// Store is the full persistence interface. Implementations must be safe for
// concurrent use.
type Store interface {
	AgentStore
	SessionStore
	TaskStore
	EventStore
	ArtifactStore
	CheckpointStore
	ApprovalStore
	IdempotencyStore
	WorkflowStore
	ScheduleStore
	SpendingStore
	Ping(ctx context.Context) error
	Close() error
}

// AgentStore manages agent definitions.
type AgentStore interface {
	CreateAgent(ctx context.Context, a *core.Agent) error
	GetAgent(ctx context.Context, id string) (*core.Agent, error)
	UpdateAgent(ctx context.Context, a *core.Agent, expectedVersion int64) error
	DeleteAgent(ctx context.Context, id string) error
	ListAgents(ctx context.Context, f AgentFilter) ([]*core.Agent, error)
	// ReapAgents deletes auto-created agents that no session, task or
	// approval references, returning their ids (oldest first). It is the
	// periodic reaper and the agent half of a session purge (PRD-035).
	ReapAgents(ctx context.Context, opts AgentReapOptions) ([]string, error)
}

// SessionStore manages session registrations and leases.
type SessionStore interface {
	CreateSession(ctx context.Context, s *core.Session) error
	GetSession(ctx context.Context, id string) (*core.Session, error)
	UpdateSession(ctx context.Context, s *core.Session, expectedVersion int64) error
	HeartbeatSession(ctx context.Context, id string, at time.Time, leaseTTL time.Duration) error
	DeleteSession(ctx context.Context, id string) error
	// PurgeSession deletes a session completely: its record, its tasks and
	// their subagent tasks (with those subagents' sessions), every event,
	// artifact, checkpoint and approval of them, and the auto-created agents
	// those sessions owned that nothing else references (PRD-035). It
	// returns the session ids removed, or ErrNotFound when nothing belonged
	// to id.
	PurgeSession(ctx context.Context, id string) ([]string, error)
	ListSessions(ctx context.Context, f SessionFilter) ([]*core.Session, error)
	// ExpireSessions marks sessions whose lease elapsed as offline, returning
	// the IDs that were expired.
	ExpireSessions(ctx context.Context, now time.Time) ([]string, error)
}

// SubagentStore is an optional TaskStore extension for listing a task's
// direct children without scanning every task. Stores that do not implement
// it are handled by a fallback list scan.
type SubagentStore interface {
	ListSubagents(ctx context.Context, parentTaskID string, limit int) ([]*core.Task, error)
}

// TaskLookupStore is an optional TaskStore extension for O(1) idempotent
// replay lookup. Stores that do not implement it fall back to ListTasks.
type TaskLookupStore interface {
	FindTaskByIdempotencyKey(ctx context.Context, key string) (*core.Task, error)
}

// TaskStore manages tasks and their state machine.
type TaskStore interface {
	CreateTask(ctx context.Context, t *core.Task) error
	GetTask(ctx context.Context, id string) (*core.Task, error)
	// CompareAndSwapTask applies the state transition only if the stored
	// task is at expectedState with expectedVersion.
	CompareAndSwapTask(ctx context.Context, t *core.Task, expectedState core.TaskState, expectedVersion int64) error
	UpdateTask(ctx context.Context, t *core.Task, expectedVersion int64) error
	ListTasks(ctx context.Context, f TaskFilter) ([]*core.Task, error)
}

// TaskLeaseStore is implemented by stores several servers share. The server
// that runs a task holds a lease on it and renews it, so the others can tell a
// running task from one whose server died. A store without it has one server.
type TaskLeaseStore interface {
	// ClaimTask gives owner the task for ttl. While any lease on it is live,
	// the owner's own included, it returns ErrConflict: of callers at the
	// same moment one wins.
	ClaimTask(ctx context.Context, id, owner string, ttl time.Duration) error
	// RenewTask extends owner's lease, or returns ErrConflict when it was
	// released or another owner has claimed the task since.
	RenewTask(ctx context.Context, id, owner string, ttl time.Duration) error
	// ReleaseTask ends owner's lease, so the task can be claimed at once. It
	// does nothing when owner no longer has it.
	ReleaseTask(ctx context.Context, id, owner string) error
}

// AbandonedTaskStore is a TaskLeaseStore that finds the tasks nobody runs.
type AbandonedTaskStore interface {
	TaskLeaseStore
	// AbandonedTasks are the tasks whose turn has begun and not ended, and whose
	// lease has lapsed or was given back. The value changes when the lease does.
	AbandonedTasks(ctx context.Context) (map[string]string, error)
}

// TaskClaimStore is a TaskLeaseStore that hands out the task with its lease,
// so it need not be read after that.
type TaskClaimStore interface {
	TaskLeaseStore
	// ClaimedTask is ClaimTask that returns the task as it then is.
	ClaimedTask(ctx context.Context, id, owner string, ttl time.Duration) (*core.Task, error)
	// RenewTasks is RenewTask for many tasks, by owner. It returns the owners
	// that have no lease any more.
	RenewTasks(ctx context.Context, tasks map[string]string, ttl time.Duration) (lost []string, err error)
}

// EventNotifier is implemented by stores that can wake a waiter when a new
// event is appended for a task, so live streams do not poll. Stores that do
// not implement it are backed by ListEvents polling.
type EventNotifier interface {
	// WaitEvents blocks until an event with Seq > afterSeq exists for taskID
	// (returning at least one) or ctx ends. It returns all events after
	// afterSeq currently stored, up to limit (0 = all).
	WaitEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error)
}

// EventStore persists ordered task/session events.
type EventStore interface {
	AppendEvent(ctx context.Context, e *core.Event) error
	// ListEvents returns events with Seq > afterSeq, up to limit (0 = all).
	ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error)
}

// SessionEventStore is implemented by stores that keep a log of events per
// session. It has events of tasks whose record was lost in a crash.
type SessionEventStore interface {
	// SessionEvents returns the session's retained events in the order they
	// were recorded. ok is false when the store keeps no such log.
	SessionEvents(ctx context.Context, sessionID string) (events []*core.Event, ok bool, err error)
}

// LoggedEventStore is implemented by stores that read the events of a
// finished task from a file, where they stand as they are answered.
type LoggedEventStore interface {
	// LoggedEvents is ListEvents, each event as its JSON. ok is false when the
	// caller has to ask ListEvents.
	LoggedEvents(ctx context.Context, taskID string, afterSeq int64, limit int) (events [][]byte, ok bool, err error)
}

// EventBatchStore is implemented by stores that persist events in batches.
// AppendEvents assigns each event its sequence and returns them in input
// order (e.Seq is set on the caller's value); on error no event is assumed
// stored.
type EventBatchStore interface {
	AppendEvents(ctx context.Context, events []*core.Event) error
}

// ArtifactStore records artifact references.
type ArtifactStore interface {
	PutArtifact(ctx context.Context, a *core.Artifact) error
	GetArtifact(ctx context.Context, id string) (*core.Artifact, error)
	ListArtifacts(ctx context.Context, taskID string) ([]*core.Artifact, error)
}

// CheckpointStore persists infrastructure-owned operational state.
type CheckpointStore interface {
	PutCheckpoint(ctx context.Context, c *core.Checkpoint) error
	LatestCheckpoint(ctx context.Context, sessionID string) (*core.Checkpoint, error)
	ListCheckpoints(ctx context.Context, sessionID string, limit int) ([]*core.Checkpoint, error)
}

// ApprovalStore persists human approval requests.
type ApprovalStore interface {
	CreateApproval(ctx context.Context, a *core.Approval) error
	GetApproval(ctx context.Context, id string) (*core.Approval, error)
	// DecideApproval and AnswerApproval decide a pending approval; one that is
	// decided is ErrConflict.
	DecideApproval(ctx context.Context, id, decision, by string, at time.Time) error
	// AnswerApproval records the user's answers to a question approval and
	// marks it approved.
	AnswerApproval(ctx context.Context, id string, answers map[string]string, by string, at time.Time) error
	ListApprovals(ctx context.Context, taskID, state string) ([]*core.Approval, error)
}

// IdempotencyStore records processed message/task keys so at-least-once
// delivery does not duplicate side effects.
type IdempotencyStore interface {
	// ClaimIdempotency returns true if this key was newly claimed, false if it
	// was already present. Records expire after ttl.
	ClaimIdempotency(ctx context.Context, key string, ttl time.Duration) (bool, error)
}
