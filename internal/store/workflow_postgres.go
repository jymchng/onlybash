package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// isUniqueViolation reports a Postgres unique-constraint error (23505).
func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Code == "23505"
	}
	var coder interface{ SQLState() string }
	return errors.As(err, &coder) && coder.SQLState() == "23505"
}

// CreateWorkflowRun implements WorkflowStore. The partial unique index
// enforces one active run per session in the database.
func (p *Postgres) CreateWorkflowRun(ctx context.Context, r *core.WorkflowRun) error {
	if err := checkRun(r); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return errs.Errorf("create workflow run: encode: %w", err)
	}
	_, err = p.db.ExecContext(ctx,
		`INSERT INTO workflow_runs (id, session_id, workflow, state, version, created_at, data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		r.ID, r.SessionID, r.Workflow, string(r.State), r.Version, r.CreatedAt, data)
	if isUniqueViolation(err) {
		return errs.Errorf("workflow run %s: exists or session %s has an active run: %w", r.ID, r.SessionID, ErrConflict)
	}
	if err != nil {
		return errs.Errorf("create workflow run: %w", err)
	}
	return nil
}

// GetWorkflowRun implements WorkflowStore.
func (p *Postgres) GetWorkflowRun(ctx context.Context, id string) (*core.WorkflowRun, error) {
	var data []byte
	if err := p.db.QueryRowContext(ctx, `SELECT data FROM workflow_runs WHERE id=$1`, id).Scan(&data); err != nil {
		return nil, notFoundOr("workflow run "+id, err)
	}
	var r core.WorkflowRun
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, errs.Errorf("workflow run %s: decode: %w", id, err)
	}
	return &r, nil
}

// UpdateWorkflowRun implements WorkflowStore (CAS on version).
func (p *Postgres) UpdateWorkflowRun(ctx context.Context, r *core.WorkflowRun, expected int64) error {
	if err := checkRun(r); err != nil {
		return err
	}
	if r.Version <= expected {
		return errs.Errorf("workflow run %s: version must grow past %d: %w", r.ID, expected, ErrInvalidArgument)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return errs.Errorf("update workflow run: encode: %w", err)
	}
	tag, err := p.db.ExecContext(ctx,
		`UPDATE workflow_runs SET state=$3, version=$4, data=$5 WHERE id=$1 AND version=$2`,
		r.ID, expected, string(r.State), r.Version, data)
	if isUniqueViolation(err) {
		return errs.Errorf("session %s already has an active workflow run: %w", r.SessionID, ErrConflict)
	}
	if err != nil {
		return errs.Errorf("update workflow run: %w", err)
	}
	if rowsAffected(tag) == 0 {
		if _, gerr := p.GetWorkflowRun(ctx, r.ID); gerr != nil {
			return gerr
		}
		return errs.Errorf("workflow run %s is not at version %d: %w", r.ID, expected, ErrConflict)
	}
	return nil
}

// ListWorkflowRuns implements WorkflowStore, oldest first.
func (p *Postgres) ListWorkflowRuns(ctx context.Context, f WorkflowRunFilter) ([]*core.WorkflowRun, error) {
	q := `SELECT data FROM workflow_runs WHERE 1=1`
	var args []any
	if f.SessionID != "" {
		args = append(args, f.SessionID)
		q += fmt.Sprintf(" AND session_id=$%d", len(args))
	}
	if f.Workflow != "" {
		args = append(args, f.Workflow)
		q += fmt.Sprintf(" AND workflow=$%d", len(args))
	}
	if len(f.States) > 0 {
		states := make([]string, len(f.States))
		for i, s := range f.States {
			states[i] = string(s)
		}
		args = append(args, states)
		q += fmt.Sprintf(" AND state = ANY($%d)", len(args))
	}
	q += " ORDER BY created_at, id"
	rows, err := p.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, errs.Errorf("list workflow runs: %w", err)
	}
	defer rows.Close()
	var out []*core.WorkflowRun
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var r core.WorkflowRun
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, errs.Errorf("list workflow runs: decode: %w", err)
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}

// ActiveWorkflowRun implements WorkflowStore.
func (p *Postgres) ActiveWorkflowRun(ctx context.Context, sessionID string) (*core.WorkflowRun, error) {
	runs, err := p.ListWorkflowRuns(ctx, WorkflowRunFilter{SessionID: sessionID,
		States: []core.WorkflowRunState{core.WorkflowRunning, core.WorkflowPaused, core.WorkflowFailed}})
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, errs.Errorf("session %s has no active workflow run: %w", sessionID, ErrNotFound)
	}
	return runs[0], nil
}
