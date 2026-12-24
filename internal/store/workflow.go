package store

import (
	"context"
	"sort"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// WorkflowRunFilter narrows ListWorkflowRuns.
type WorkflowRunFilter struct {
	SessionID string
	Workflow  string
	States    []core.WorkflowRunState
}

// WorkflowStore keeps workflow runs (PRD-022). At most one non-terminal
// run exists per session; updates are compare-and-swap on Version.
type WorkflowStore interface {
	CreateWorkflowRun(ctx context.Context, r *core.WorkflowRun) error
	GetWorkflowRun(ctx context.Context, id string) (*core.WorkflowRun, error)
	// UpdateWorkflowRun applies only if the stored Version equals expected.
	UpdateWorkflowRun(ctx context.Context, r *core.WorkflowRun, expectedVersion int64) error
	ListWorkflowRuns(ctx context.Context, f WorkflowRunFilter) ([]*core.WorkflowRun, error)
	// ActiveWorkflowRun returns the session's non-terminal run, or ErrNotFound.
	ActiveWorkflowRun(ctx context.Context, sessionID string) (*core.WorkflowRun, error)
}

func (f WorkflowRunFilter) match(r *core.WorkflowRun) bool {
	if f.SessionID != "" && r.SessionID != f.SessionID {
		return false
	}
	if f.Workflow != "" && r.Workflow != f.Workflow {
		return false
	}
	if len(f.States) == 0 {
		return true
	}
	for _, s := range f.States {
		if r.State == s {
			return true
		}
	}
	return false
}

func checkRun(r *core.WorkflowRun) error {
	if r == nil || r.ID == "" || r.SessionID == "" || r.Workflow == "" {
		return errs.Errorf("workflow run: id, session_id and workflow are required: %w", ErrInvalidArgument)
	}
	if !r.State.Valid() {
		return errs.Errorf("workflow run %s: state %q: %w", r.ID, r.State, ErrInvalidArgument)
	}
	return nil
}

// CreateWorkflowRun implements WorkflowStore.
func (m *Memory) CreateWorkflowRun(ctx context.Context, r *core.WorkflowRun) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkRun(r); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.workflowRuns[r.ID]; dup {
		return errs.Errorf("workflow run %s exists: %w", r.ID, ErrConflict)
	}
	if !r.State.Terminal() {
		for _, o := range m.workflowRuns {
			if o.SessionID == r.SessionID && !o.State.Terminal() {
				return errs.Errorf("session %s already has an active workflow run: %w", r.SessionID, ErrConflict)
			}
		}
	}
	m.workflowRuns[r.ID] = r.Clone()
	return nil
}

// GetWorkflowRun implements WorkflowStore.
func (m *Memory) GetWorkflowRun(ctx context.Context, id string) (*core.WorkflowRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.workflowRuns[id]
	if !ok {
		return nil, errs.Errorf("workflow run %s: %w", id, ErrNotFound)
	}
	return r.Clone(), nil
}

// UpdateWorkflowRun implements WorkflowStore.
func (m *Memory) UpdateWorkflowRun(ctx context.Context, r *core.WorkflowRun, expected int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkRun(r); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.workflowRuns[r.ID]
	if !ok {
		return errs.Errorf("workflow run %s: %w", r.ID, ErrNotFound)
	}
	if cur.Version != expected {
		return errs.Errorf("workflow run %s at version %d, not %d: %w", r.ID, cur.Version, expected, ErrConflict)
	}
	if r.Version <= expected {
		return errs.Errorf("workflow run %s: version must grow past %d: %w", r.ID, expected, ErrInvalidArgument)
	}
	m.workflowRuns[r.ID] = r.Clone()
	return nil
}

// ListWorkflowRuns implements WorkflowStore, oldest first.
func (m *Memory) ListWorkflowRuns(ctx context.Context, f WorkflowRunFilter) ([]*core.WorkflowRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*core.WorkflowRun
	for _, r := range m.workflowRuns {
		if f.match(r) {
			out = append(out, r.Clone())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// ActiveWorkflowRun implements WorkflowStore.
func (m *Memory) ActiveWorkflowRun(ctx context.Context, sessionID string) (*core.WorkflowRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.workflowRuns {
		if r.SessionID == sessionID && !r.State.Terminal() {
			return r.Clone(), nil
		}
	}
	return nil, errs.Errorf("session %s has no active workflow run: %w", sessionID, ErrNotFound)
}
