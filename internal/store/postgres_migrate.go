package store

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// migrate brings the tables of an older version, or none at all, to today's.
// Each step can be repeated: a server that was stopped in the middle leaves
// the rest to the next one that starts.
//
// Servers that start at once do it one after the other (card #489): CREATE
// TABLE IF NOT EXISTS fails when another connection creates the same table
// meanwhile. The lock ends with its transaction, so also with the connection
// of a server that was killed, and behind a connection pooler.
func (p *Postgres) migrate(ctx context.Context) error {
	turn, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("store: wait to create schema: %w", err)
	}
	defer turn.Rollback()
	if _, err := turn.ExecContext(ctx,
		`SELECT pg_advisory_xact_lock(hashtext('onlybash schema ' || COALESCE(current_schema(), '')))`); err != nil {
		return errs.Errorf("store: wait to create schema: %w", err)
	}
	// One statement at a time. All in one transaction would hold the locks of
	// several tables and could deadlock with a server that is at work.
	for _, statement := range strings.Split(schema, ";\n") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := p.db.ExecContext(ctx, statement); err != nil {
			return errs.Errorf("store: create schema: %w", err)
		}
	}
	// (task_id, seq) must be unique before batched appends rely on it; old
	// databases may hold duplicates from the unlocked MAX(seq)+1 race.
	if err := migrateEventSequences(ctx, p.db); err != nil {
		return err
	}
	if err := p.migrateSpending(ctx); err != nil {
		return errs.Errorf("store: create spending: %w", err)
	}
	return nil
}
