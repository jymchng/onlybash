package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// ScheduleStore keeps schedules (PRD-063). Updates are compare-and-swap on
// Version, which is what makes a slot run at most once.
type ScheduleStore interface {
	CreateSchedule(ctx context.Context, s *core.Schedule) error
	GetSchedule(ctx context.Context, id string) (*core.Schedule, error)
	// ListSchedules returns every schedule, oldest first.
	ListSchedules(ctx context.Context) ([]*core.Schedule, error)
	// UpdateSchedule applies only if the stored Version equals expected.
	UpdateSchedule(ctx context.Context, s *core.Schedule, expectedVersion int64) error
	DeleteSchedule(ctx context.Context, id string) error
}

// Interrupted reports a task that failed because its daemon stopped or it crashed.
func Interrupted(t *core.Task) bool {
	return t.State == core.TaskFailed && strings.Contains(t.Error, core.InterruptedNext)
}

//go:noinline
func checkSchedule(s *core.Schedule) error {
	if s == nil || s.ID == "" {
		return errs.Errorf("schedule: id is required: %w", ErrInvalidArgument)
	}
	return nil
}

func checkScheduleVersion(s *core.Schedule, expected int64) error {
	if err := checkSchedule(s); err != nil {
		return err
	}
	if s.Version <= expected {
		return errs.Errorf("schedule %s: version must grow past %d: %w", s.ID, expected, ErrInvalidArgument)
	}
	return nil
}

// CreateSchedule implements ScheduleStore.
func (m *Memory) CreateSchedule(ctx context.Context, s *core.Schedule) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkSchedule(s); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.schedules[s.ID]; dup {
		return errs.Errorf("schedule %s exists: %w", s.ID, ErrConflict)
	}
	if m.schedules == nil {
		m.schedules = map[string]*core.Schedule{}
	}
	m.schedules[s.ID] = s.Clone()
	return nil
}

// GetSchedule implements ScheduleStore.
func (m *Memory) GetSchedule(ctx context.Context, id string) (*core.Schedule, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.schedules[id]
	if !ok {
		return nil, errs.Errorf("schedule %s: %w", id, ErrNotFound)
	}
	return s.Clone(), nil
}

// ListSchedules implements ScheduleStore.
func (m *Memory) ListSchedules(ctx context.Context) ([]*core.Schedule, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*core.Schedule, 0, len(m.schedules))
	for _, s := range m.schedules {
		out = append(out, s.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// UpdateSchedule implements ScheduleStore.
func (m *Memory) UpdateSchedule(ctx context.Context, s *core.Schedule, expected int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkScheduleVersion(s, expected); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.schedules[s.ID]
	if !ok {
		return errs.Errorf("schedule %s: %w", s.ID, ErrNotFound)
	}
	if cur.Version != expected {
		return errs.Errorf("schedule %s at version %d, not %d: %w", s.ID, cur.Version, expected, ErrConflict)
	}
	m.schedules[s.ID] = s.Clone()
	return nil
}

// DeleteSchedule implements ScheduleStore.
func (m *Memory) DeleteSchedule(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.schedules[id]; !ok {
		return errs.Errorf("schedule %s: %w", id, ErrNotFound)
	}
	delete(m.schedules, id)
	m.scheduleDeletes++
	return nil
}

// schedulesPrint is the schedules' part of the store's fingerprint. Hold mu.
func (m *Memory) schedulesPrintLocked() string {
	var v int64
	for _, s := range m.schedules {
		v += s.Version
	}
	return fmt.Sprintf("/%d/%d/%d", len(m.schedules), v, m.scheduleDeletes)
}

// CreateSchedule implements ScheduleStore.
func (p *Postgres) CreateSchedule(ctx context.Context, s *core.Schedule) error {
	if err := checkSchedule(s); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return errs.Errorf("create schedule: encode: %w", err)
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO schedules (id, version, created_at, data) VALUES ($1,$2,$3,$4)`, s.ID, s.Version, s.CreatedAt, data)
	if isUniqueViolation(err) {
		return errs.Errorf("schedule %s exists: %w", s.ID, ErrConflict)
	}
	if err != nil {
		return errs.Errorf("create schedule: %w", err)
	}
	return nil
}

// GetSchedule implements ScheduleStore.
func (p *Postgres) GetSchedule(ctx context.Context, id string) (*core.Schedule, error) {
	var data []byte
	if err := p.db.QueryRowContext(ctx, `SELECT data FROM schedules WHERE id=$1`, id).Scan(&data); err != nil {
		return nil, notFoundOr("schedule "+id, err)
	}
	var s core.Schedule
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, errs.Errorf("schedule %s: decode: %w", id, err)
	}
	return &s, nil
}

// ListSchedules implements ScheduleStore.
func (p *Postgres) ListSchedules(ctx context.Context) ([]*core.Schedule, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT data FROM schedules ORDER BY created_at, id`)
	if err != nil {
		return nil, errs.Errorf("list schedules: %w", err)
	}
	defer rows.Close()
	out := []*core.Schedule{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list schedules: %w", err)
		}
		var s core.Schedule
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, errs.Errorf("list schedules: decode: %w", err)
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// UpdateSchedule implements ScheduleStore.
func (p *Postgres) UpdateSchedule(ctx context.Context, s *core.Schedule, expected int64) error {
	if err := checkScheduleVersion(s, expected); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return errs.Errorf("update schedule: encode: %w", err)
	}
	tag, err := p.db.ExecContext(ctx, `UPDATE schedules SET version=$3, data=$4 WHERE id=$1 AND version=$2`, s.ID, expected, s.Version, data)
	if err != nil {
		return errs.Errorf("update schedule: %w", err)
	}
	if rowsAffected(tag) == 0 {
		if _, gerr := p.GetSchedule(ctx, s.ID); gerr != nil {
			return gerr
		}
		return errs.Errorf("schedule %s is not at version %d: %w", s.ID, expected, ErrConflict)
	}
	return nil
}

// DeleteSchedule implements ScheduleStore.
func (p *Postgres) DeleteSchedule(ctx context.Context, id string) error {
	tag, err := p.db.ExecContext(ctx, `DELETE FROM schedules WHERE id=$1`, id)
	if err != nil {
		return errs.Errorf("delete schedule: %w", err)
	}
	if rowsAffected(tag) == 0 {
		return errs.Errorf("schedule %s: %w", id, ErrNotFound)
	}
	return nil
}
