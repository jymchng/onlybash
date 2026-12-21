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

// AgentFilter narrows agent listing.
type AgentFilter struct {
	Name  string
	Label map[string]string
	Limit int
}

// TaskFilter narrows task listing.
type TaskFilter struct {
	AgentID   string
	SessionID string
	State     core.TaskState
	// ParentTaskID narrows to subagent tasks spawned by this task.
	ParentTaskID string
	Limit        int
}

// SessionFilter narrows session listing.
type SessionFilter struct {
	AgentID   string
	MachineID string
	// SpawnedBy keeps the sessions started by spawn_session from this
	// session (core.Session.SpawnedBy.SessionID).
	SpawnedBy string
	Status    core.SessionStatus
	AliveOnly bool
	Limit     int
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
}

// SessionStore manages session registrations and leases.
type SessionStore interface {
	CreateSession(ctx context.Context, s *core.Session) error
	GetSession(ctx context.Context, id string) (*core.Session, error)
	UpdateSession(ctx context.Context, s *core.Session, expectedVersion int64) error
	HeartbeatSession(ctx context.Context, id string, at time.Time, leaseTTL time.Duration) error
	DeleteSession(ctx context.Context, id string) error
	// PurgeSession deletes a session completely: its record, its tasks and
	// their subagent tasks (with those subagents' sessions), and every
	// event, artifact, checkpoint and approval of them. It returns the
	// session ids removed, or ErrNotFound when nothing belonged to id.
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
