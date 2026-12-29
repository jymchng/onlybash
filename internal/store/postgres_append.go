package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/lib/pq"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// eventBatch is events on their way into the database, and the last sequence
// each of their tasks had before.
type eventBatch struct {
	tasks  []string
	rows   []*core.Event // copies, with ids
	before map[string]int64
	drops  []int64 // superfluous command output, and its tasks
	dropOf []string
	values string // the rows of the last try
	args   []any
}

// AppendEvents implements EventBatchStore in one transaction: all events are
// stored or none. The events of a task are numbered in input order, and
// concurrent appenders (goroutines or servers) never pick the same number.
//
// This server mostly knows the last number of the tasks it runs. Then one
// statement does it all: it takes each task's advisory lock, checks the number
// and inserts. When it was wrong, or another appender has a lock, the numbers
// are read under the locks, in a transaction of five statements.
func (p *Postgres) AppendEvents(ctx context.Context, events []*core.Event) error {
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
	b := &eventBatch{}
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		if !seen[e.TaskID] {
			seen[e.TaskID] = true
			b.tasks = append(b.tasks, e.TaskID)
		}
		cp := cloneEvent(e)
		if cp.ID == "" {
			cp.ID = core.NewID(core.PrefixEvent)
		}
		b.rows = append(b.rows, cp)
	}
	// One lock order for every caller: two batches holding X and Y would
	// deadlock if they took them in opposite orders.
	sort.Strings(b.tasks)

	guess := p.tails.lasts(b.tasks)
	err := p.patiently(ctx, func(ctx context.Context, unsure bool) error {
		if !unsure {
			if ok, err := p.appendKnown(ctx, events, b, guess); err != nil || ok {
				return err
			}
		}
		return p.appendLocked(ctx, events, b)
	})
	if err != nil {
		return err
	}
	p.recent.events(b)
	byTask := make(map[string][]*core.Event, len(b.tasks))
	for i, cp := range b.rows {
		events[i].Seq = cp.Seq
		byTask[cp.TaskID] = append(byTask[cp.TaskID], cp)
		if drop := p.outputs.add(cp); drop != 0 {
			b.drops, b.dropOf = append(b.drops, drop), append(b.dropOf, cp.TaskID)
		}
	}
	for task, evs := range byTask {
		p.tails.add(task, b.before[task], evs)
	}
	if len(b.drops) > 0 {
		// Only room is lost when this fails.
		_, _ = p.appendsOn().ExecContext(ctx, `DELETE FROM events e USING unnest($1::text[], $2::bigint[]) AS d(task, seq)
			WHERE e.task_id = d.task AND e.seq = d.seq`, pq.Array(b.dropOf), pq.Array(b.drops))
	}
	return nil
}

// number gives the events their sequences after last, and returns them as rows
// of a VALUES list.
func (b *eventBatch) number(events []*core.Event, last map[string]int64) (string, []any, error) {
	b.before = last
	next := maps.Clone(last)
	for i, cp := range b.rows {
		cp.Seq = max(next[cp.TaskID]+1, events[i].Seq)
		next[cp.TaskID] = cp.Seq
	}
	return b.rowsAsStored()
}

func (b *eventBatch) rowsAsStored() (string, []any, error) {
	var values strings.Builder
	args := make([]any, 0, len(b.rows)*5+2)
	for i, cp := range b.rows {
		data, err := jsonText(cp)
		if err != nil {
			return "", nil, errs.Errorf("append events: encode: %w", err)
		}
		if i > 0 {
			values.WriteString(",")
		}
		n := i * 5
		fmt.Fprintf(&values, "($%d::text,$%d::text,$%d::bigint,$%d::timestamptz,$%d::jsonb)", n+1, n+2, n+3, n+4, n+5)
		args = append(args, cp.ID, cp.TaskID, cp.Seq, cp.At, data)
	}
	b.values, b.args = values.String(), args
	return b.values, args, nil
}

// appendKnown stores the batch when last has each task's last sequence.
func (p *Postgres) appendKnown(ctx context.Context, events []*core.Event, b *eventBatch, last map[string]int64) (bool, error) {
	values, args, err := b.number(events, last)
	if err != nil {
		return false, err
	}
	lasts := make([]int64, len(b.tasks))
	for i, task := range b.tasks {
		lasts[i] = last[task]
	}
	n := len(args)
	// The lock is only tried: having waited for it, this statement would still
	// see the events as they were before.
	res, err := p.appendsOn().ExecContext(ctx, fmt.Sprintf(`WITH ok AS MATERIALIZED (
		SELECT bool_and(pg_try_advisory_xact_lock(hashtext(k.task))
		                AND COALESCE((SELECT MAX(seq) FROM events WHERE task_id = k.task), 0) = k.last) AS all_known
		FROM unnest($%d::text[], $%d::bigint[]) AS k(task, last))
		INSERT INTO events (id, task_id, seq, at, data)
		SELECT * FROM (VALUES `, n+1, n+2)+values+`) AS v WHERE (SELECT all_known FROM ok)`,
		append(args, pq.Array(b.tasks), pq.Array(lasts))...)
	if isUniqueViolation(err) {
		return false, nil // somebody was quicker by a hair
	}
	if err != nil {
		return false, errs.Errorf("append events: %w", err)
	}
	return rowsAffected(res) == int64(len(b.rows)), nil
}

// appendLocked stores the batch and asks for the last sequences under the locks.
func (p *Postgres) appendLocked(ctx context.Context, events []*core.Event, b *eventBatch) error {
	tx, err := p.appendsOn().BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("append events: begin: %w", err)
	}
	defer tx.Rollback()
	// One question for all tasks: a batch of hundreds of turns would take
	// longer than the turns otherwise. unnest keeps the order.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext(t)) FROM unnest($1::text[]) AS t`, pq.Array(b.tasks)); err != nil {
		return errs.Errorf("append events: lock %d tasks: %w", len(b.tasks), err)
	}
	// Under the locks: an earlier try, whose answer was lost, may have stored
	// them (also one of *sql.DB, which does not tell).
	if stored, err := eventsStored(ctx, tx, b); err != nil || stored {
		return err
	}
	last, err := lastSequences(ctx, tx, b.tasks) // sees what committed before the locks
	if err != nil {
		return errs.Errorf("append events: next seq: %w", err)
	}
	values, args, err := b.number(events, last)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (id, task_id, seq, at, data) VALUES `+values, args...); err != nil {
		return errs.Errorf("append events: insert: %w", err)
	}
	return tx.Commit()
}

// eventsStored reports whether an earlier try, whose answer was lost, stored
// the batch, and takes over the numbers it gave.
func eventsStored(ctx context.Context, tx *sql.Tx, b *eventBatch) (bool, error) {
	ids := make([]string, len(b.rows))
	for i, cp := range b.rows {
		ids[i] = cp.ID
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, seq FROM events WHERE id = ANY($1::text[])`, pq.Array(ids))
	if err != nil {
		return false, errs.Errorf("append events: look for them: %w", err)
	}
	defer rows.Close()
	seqs := map[string]int64{}
	for rows.Next() {
		var id string
		var seq int64
		if err := rows.Scan(&id, &seq); err != nil {
			return false, errs.Errorf("append events: look for them: %w", err)
		}
		seqs[id] = seq
	}
	if err := rows.Err(); err != nil || len(seqs) == 0 {
		return false, err
	}
	b.before, b.args = map[string]int64{}, nil
	for _, cp := range b.rows {
		cp.Seq = seqs[cp.ID]
		if _, ok := b.before[cp.TaskID]; !ok {
			b.before[cp.TaskID] = cp.Seq - 1
		}
	}
	return true, nil
}
