package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// Postgres is a durable Store backed by PostgreSQL via database/sql. It implements the
// same semantics as Memory: optimistic concurrency, atomic idempotency claims
// and lease expiry. The schema is created idempotently on open.
type Postgres struct {
	db      *sql.DB
	urgent  *sql.DB // postgres_conns.go; nil: db does it
	appends *sql.DB
	recent  *recentWrites // postgres_failover.go
	outputs outputEvents
	tails   eventTails // postgres_wait.go
}

// Compile-time assertion that Postgres satisfies the full Store interface.
var _ Store = (*Postgres)(nil)

// And the optional batched event path (PRD-030).
var _ EventBatchStore = (*Postgres)(nil)

// Several servers may share the database.
var _ TaskLeaseStore = (*Postgres)(nil)

// schema is the idempotent DDL applied on open. It is intentionally portable to
// plain PostgreSQL without extensions.
const schema = `
CREATE TABLE IF NOT EXISTS agents (
	id           text PRIMARY KEY,
	name         text NOT NULL DEFAULT '',
	version      bigint NOT NULL DEFAULT 0,
	created_at   timestamptz NOT NULL,
	updated_at   timestamptz,
	data         jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS agents_created_idx ON agents (created_at, id);
CREATE INDEX IF NOT EXISTS agents_manual_idx ON agents (created_at, id) WHERE COALESCE(data->'labels'->>'auto','') <> 'true';
CREATE INDEX IF NOT EXISTS agents_name_idx ON agents (name);
CREATE INDEX IF NOT EXISTS agents_labels_idx ON agents USING gin ((data->'labels') jsonb_path_ops);

CREATE TABLE IF NOT EXISTS sessions (
	id           text PRIMARY KEY,
	agent_id     text NOT NULL DEFAULT '',
	machine_id   text NOT NULL DEFAULT '',
	status       text NOT NULL DEFAULT '',
	lease_expiry timestamptz,
	created_at   timestamptz NOT NULL,
	updated_at   timestamptz,
	version      bigint NOT NULL DEFAULT 0,
	data         jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_lease_idx ON sessions (lease_expiry);
CREATE INDEX IF NOT EXISTS sessions_spawned_by_idx ON sessions ((data->'spawned_by'->>'session_id'));
CREATE INDEX IF NOT EXISTS sessions_agent_idx ON sessions (agent_id);
CREATE INDEX IF NOT EXISTS sessions_status_idx ON sessions (status);
CREATE INDEX IF NOT EXISTS sessions_machine_idx ON sessions (machine_id);
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS workspace text GENERATED ALWAYS AS (data->>'workspace') STORED;
CREATE INDEX IF NOT EXISTS sessions_workspace_idx ON sessions (workspace text_pattern_ops);
CREATE INDEX IF NOT EXISTS sessions_named_idx ON sessions (created_at, id) WHERE COALESCE(data->>'title','') <> '';
CREATE INDEX IF NOT EXISTS sessions_archived_idx ON sessions (created_at, id) WHERE data->>'archived' = 'true';

CREATE TABLE IF NOT EXISTS tasks (
	id              text PRIMARY KEY,
	agent_id        text NOT NULL DEFAULT '',
	session_id      text NOT NULL DEFAULT '',
	parent_task_id  text NOT NULL DEFAULT '',
	idempotency_key text NOT NULL DEFAULT '',
	state           text NOT NULL DEFAULT '',
	created_at      timestamptz NOT NULL,
	version         bigint NOT NULL DEFAULT 0,
	data            jsonb NOT NULL
);
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS parent_task_id text NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS idempotency_key text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS tasks_agent_idx ON tasks (agent_id);
CREATE INDEX IF NOT EXISTS tasks_session_idx ON tasks (session_id);
CREATE INDEX IF NOT EXISTS tasks_state_idx ON tasks (state);
CREATE INDEX IF NOT EXISTS tasks_parent_idx ON tasks (parent_task_id);
CREATE INDEX IF NOT EXISTS tasks_idem_key_idx ON tasks (idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS tasks_created_idx ON tasks (created_at, id);
CREATE INDEX IF NOT EXISTS sessions_created_idx ON sessions (created_at, id);
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS project_dir text GENERATED ALWAYS AS (data->'metadata'->>'project_dir') STORED;
CREATE INDEX IF NOT EXISTS tasks_project_dir_idx ON tasks (project_dir text_pattern_ops);
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS lease_owner text;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS lease_expiry timestamptz;
-- The newest task of each session, read from the index alone (the agents hub).
-- It replaces tasks_session_created_idx, which has the same key.
CREATE INDEX IF NOT EXISTS tasks_session_latest_idx ON tasks (session_id, created_at, id) INCLUDE (parent_task_id, project_dir);
DROP INDEX IF EXISTS tasks_session_created_idx;

CREATE TABLE IF NOT EXISTS events (
	id       text PRIMARY KEY,
	task_id  text NOT NULL DEFAULT '',
	seq      bigint NOT NULL,
	at       timestamptz NOT NULL,
	data     jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS events_task_seq_idx ON events (task_id, seq);

CREATE TABLE IF NOT EXISTS artifacts (
	id         text PRIMARY KEY,
	task_id    text NOT NULL DEFAULT '',
	created_at timestamptz NOT NULL,
	data       jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS artifacts_task_idx ON artifacts (task_id);

CREATE TABLE IF NOT EXISTS checkpoints (
	id         text PRIMARY KEY,
	session_id text NOT NULL DEFAULT '',
	task_id    text NOT NULL DEFAULT '',
	created_at timestamptz NOT NULL,
	data       jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS checkpoints_session_idx ON checkpoints (session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS checkpoints_task_idx ON checkpoints (task_id);

CREATE TABLE IF NOT EXISTS approvals (
	id           text PRIMARY KEY,
	task_id      text NOT NULL DEFAULT '',
	state        text NOT NULL DEFAULT '',
	requested_at timestamptz NOT NULL,
	data         jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS approvals_task_idx ON approvals (task_id, state);
CREATE INDEX IF NOT EXISTS approvals_requested_idx ON approvals (requested_at, id);

CREATE TABLE IF NOT EXISTS workflow_runs (
	id          text PRIMARY KEY,
	session_id  text NOT NULL,
	workflow    text NOT NULL,
	state       text NOT NULL,
	version     bigint NOT NULL,
	created_at  timestamptz NOT NULL,
	data        jsonb NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS workflow_runs_one_active_idx ON workflow_runs (session_id)
	WHERE state IN ('running','paused','failed');
CREATE INDEX IF NOT EXISTS workflow_runs_state_idx ON workflow_runs (state);
CREATE INDEX IF NOT EXISTS workflow_runs_session_idx ON workflow_runs (session_id);

CREATE TABLE IF NOT EXISTS schedules (
	id          text PRIMARY KEY,
	version     bigint NOT NULL,
	created_at  timestamptz NOT NULL,
	data        jsonb NOT NULL
);

CREATE TABLE IF NOT EXISTS idempotency (
	key         text PRIMARY KEY,
	expires_at  timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idempotency_expiry_idx ON idempotency (expires_at);
`

// OpenPostgres connects to dsn, verifies the connection and applies the
// idempotent schema.
func OpenPostgres(ctx context.Context, dsn string) (*Postgres, error) {
	p, err := openPools(dsn)
	if err != nil {
		return nil, errs.Errorf("store: open postgres: %w", err)
	}
	if err := p.db.PingContext(ctx); err != nil {
		p.Close()
		return nil, errs.Errorf("store: ping postgres: %w", err)
	}
	if err := p.migrate(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// migrateEventSequences de-duplicates (task_id, seq) rows and makes the pair
// unique (PRD-030). It keeps the lowest event id of each pair: before the fix a
// duplicate was already unreachable through after_seq, so no readable event is
// lost. The table lock serialises servers opening the same database; the
// migration is idempotent.
func migrateEventSequences(ctx context.Context, db *sql.DB) error {
	// The common case: nothing to do once the index exists.
	var done bool
	if err := db.QueryRowContext(ctx,
		`SELECT to_regclass('events_task_seq_uniq') IS NOT NULL`).Scan(&done); err != nil {
		return errs.Errorf("store: migrate event sequences: check: %w", err)
	}
	if done {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("store: migrate event sequences: begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE events IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return errs.Errorf("store: migrate event sequences: lock: %w", err)
	}
	tag, err := tx.ExecContext(ctx,
		`DELETE FROM events e USING events d
		 WHERE e.task_id = d.task_id AND e.seq = d.seq AND e.id > d.id`)
	if err != nil {
		return errs.Errorf("store: migrate event sequences: dedupe: %w", err)
	}
	if n := rowsAffected(tag); n > 0 {
		slog.Warn("store: removed duplicate event sequences", "rows", n)
	}
	if _, err := tx.ExecContext(ctx,
		`CREATE UNIQUE INDEX IF NOT EXISTS events_task_seq_uniq ON events (task_id, seq)`); err != nil {
		return errs.Errorf("store: migrate event sequences: unique index: %w", err)
	}
	return tx.Commit()
}

// Ping verifies database connectivity.
func (p *Postgres) Ping(ctx context.Context) error {
	return p.db.PingContext(ctx)
}

// Close releases the connection pool.
func (p *Postgres) Close() error {
	if p.recent != nil {
		p.recent.leave()
		p.recent.close()
	}
	for _, db := range p.pools() {
		db.Close()
	}
	return nil
}

// CreateAgent stores a new agent, returning ErrConflict on a duplicate ID.
func (p *Postgres) CreateAgent(ctx context.Context, a *core.Agent) error {
	if a == nil || a.ID == "" {
		return errs.Errorf("create agent: missing id: %w", ErrInvalidArgument)
	}
	data, err := jsonText(a)
	if err != nil {
		return errs.Errorf("create agent: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`INSERT INTO agents (id, name, version, created_at, updated_at, data)
		 VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (id) DO NOTHING`,
		a.ID, a.Name, a.Version, a.CreatedAt, nullTime(a.UpdatedAt), data)
	if err != nil {
		return errs.Errorf("create agent: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "agents", a.ID, data)) {
		return errs.Errorf("agent %s already exists: %w", a.ID, ErrConflict)
	}
	return nil
}

// GetAgent returns an agent or ErrNotFound.
func (p *Postgres) GetAgent(ctx context.Context, id string) (*core.Agent, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM agents WHERE id=$1`, []any{id}, &data)
	if err != nil {
		return nil, notFoundOr("agent "+id, err)
	}
	var a core.Agent
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, errs.Errorf("get agent %s: decode: %w", id, err)
	}
	return &a, nil
}

// UpdateAgent replaces an agent when its stored version equals expectedVersion.
func (p *Postgres) UpdateAgent(ctx context.Context, a *core.Agent, expectedVersion int64) error {
	if a == nil {
		return errs.Errorf("update agent: nil agent: %w", ErrInvalidArgument)
	}
	next := cloneAgent(a)
	next.Version = expectedVersion + 1
	data, err := jsonText(next)
	if err != nil {
		return errs.Errorf("update agent: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`UPDATE agents SET data=$1, name=$2, version=$3, updated_at=$4
		 WHERE id=$5 AND version=$6`,
		data, next.Name, next.Version, nullTime(next.UpdatedAt), next.ID, expectedVersion)
	if err != nil {
		return errs.Errorf("update agent: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "agents", a.ID, data)) {
		return p.missingOrConflict(ctx, "agents", a.ID)
	}
	return nil
}

// DeleteAgent removes an agent or returns ErrNotFound.
func (p *Postgres) DeleteAgent(ctx context.Context, id string) error {
	n, unsure, err := p.exec(ctx, `DELETE FROM agents WHERE id=$1`, id)
	if err != nil {
		return errs.Errorf("delete agent: %w", err)
	}
	if n == 0 && !unsure {
		return errs.Errorf("agent %s: %w", id, ErrNotFound)
	}
	return nil
}

// ListAgents returns agents matching the filter ordered by creation time.
func (p *Postgres) ListAgents(ctx context.Context, f AgentFilter) ([]*core.Agent, error) {
	order, cmp := listOrderSQL(f.Descending)
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT data FROM agents
		 WHERE ($1::text = '' OR name = $1::text)
		   AND ($2::jsonb IS NULL OR data->'labels' @> $2::jsonb)
		   AND (NOT $3::boolean OR COALESCE(data->'labels'->>'auto','') <> 'true')
		   AND ($4::timestamptz IS NULL OR (created_at, id) `+cmp+` ($4::timestamptz, $5::text))
		 ORDER BY created_at `+order+`, id `+order+`
		 LIMIT $6::bigint`,
		f.Name, jsonFilter(f.Label), f.ExcludeAuto, pageTime(f.Page), pageID(f.Page), limitOrAll(f.Limit))
	if err != nil {
		return nil, errs.Errorf("list agents: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Agent, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list agents: scan: %w", err)
		}
		var a core.Agent
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, errs.Errorf("list agents: decode: %w", err)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// reapAgentsWhere selects auto-created agents that nothing references. The
// anti-joins use sessions_agent_idx (sessions) and tasks_agent_idx (tasks)
// (PRD-035).
const reapAgentsWhere = `a.data->'labels'->>'auto' = 'true'
	AND ($1::jsonb[] IS NULL OR a.data->'labels' @> ANY($1::jsonb[]))
	AND ($2::timestamptz IS NULL OR a.created_at < $2::timestamptz)
	AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.agent_id = a.id)
	AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.agent_id = a.id)
	AND NOT EXISTS (SELECT 1 FROM approvals ap JOIN tasks t ON t.id = ap.task_id WHERE t.agent_id = a.id)`

// ReapAgents implements AgentStore: it deletes auto-created agents that no
// session, task or approval references, in one transaction.
func (p *Postgres) ReapAgents(ctx context.Context, opts AgentReapOptions) ([]string, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errs.Errorf("reap agents: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ids, err := reapAgentsTx(ctx, tx, opts)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errs.Errorf("reap agents: commit: %w", err)
	}
	return ids, nil
}

// reapAgentsTx runs one reap statement inside tx. Hold one transaction: the
// reference check and the delete see the same snapshot.
func reapAgentsTx(ctx context.Context, tx *sql.Tx, opts AgentReapOptions) ([]string, error) {
	var createdBy, before any
	if len(opts.CreatedBy) > 0 {
		// As label sets, so agents_labels_idx finds them.
		labels := make([]string, len(opts.CreatedBy))
		for i, id := range opts.CreatedBy {
			labels[i] = jsonFilter(map[string]string{"created_by": id}).(string)
		}
		createdBy = pq.Array(labels)
	}
	if !opts.Before.IsZero() {
		before = opts.Before
	}
	q := `DELETE FROM agents a WHERE ` + reapAgentsWhere + ` RETURNING a.id`
	if opts.DryRun {
		q = `SELECT a.id FROM agents a WHERE ` + reapAgentsWhere
	}
	rows, err := tx.QueryContext(ctx, q, createdBy, before)
	if err != nil {
		return nil, errs.Errorf("reap agents: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errs.Errorf("reap agents: scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, errs.Errorf("reap agents: rows: %w", err)
	}
	sort.Strings(ids)
	return ids, nil
}

// CreateSession stores a new session, returning ErrConflict on a duplicate ID.
func (p *Postgres) CreateSession(ctx context.Context, s *core.Session) error {
	if s == nil || s.ID == "" {
		return errs.Errorf("create session: missing id: %w", ErrInvalidArgument)
	}
	data, err := jsonText(s)
	if err != nil {
		return errs.Errorf("create session: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`INSERT INTO sessions (id, agent_id, machine_id, status, lease_expiry, created_at, updated_at, version, data)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
		s.ID, s.AgentID, s.MachineID, string(s.Status), nullTime(s.LeaseExpiry),
		s.CreatedAt, nullTime(s.UpdatedAt), s.Version, data)
	if err != nil {
		return errs.Errorf("create session: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "sessions", s.ID, data)) {
		return errs.Errorf("session %s already exists: %w", s.ID, ErrConflict)
	}
	return nil
}

// GetSession returns a session or ErrNotFound.
func (p *Postgres) GetSession(ctx context.Context, id string) (*core.Session, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM sessions WHERE id=$1`, []any{id}, &data)
	if err != nil {
		return nil, notFoundOr("session "+id, err)
	}
	var s core.Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, errs.Errorf("get session %s: decode: %w", id, err)
	}
	return &s, nil
}

// UpdateSession replaces a session when its stored version matches.
func (p *Postgres) UpdateSession(ctx context.Context, s *core.Session, expectedVersion int64) error {
	if s == nil {
		return errs.Errorf("update session: nil session: %w", ErrInvalidArgument)
	}
	next := cloneSession(s)
	next.Version = expectedVersion + 1
	data, err := jsonText(next)
	if err != nil {
		return errs.Errorf("update session: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`UPDATE sessions SET data=$1, agent_id=$2, machine_id=$3, status=$4,
		        lease_expiry=$5, updated_at=$6, version=$7
		 WHERE id=$8 AND version=$9`,
		data, next.AgentID, next.MachineID, string(next.Status), nullTime(next.LeaseExpiry),
		nullTime(next.UpdatedAt), next.Version, next.ID, expectedVersion)
	if err != nil {
		return errs.Errorf("update session: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "sessions", s.ID, data)) {
		return p.missingOrConflict(ctx, "sessions", s.ID)
	}
	return nil
}

// HeartbeatSession extends a session lease and records the heartbeat time.
func (p *Postgres) HeartbeatSession(ctx context.Context, id string, at time.Time, leaseTTL time.Duration) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("heartbeat session: begin: %w", err)
	}
	defer tx.Rollback()

	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM sessions WHERE id=$1 FOR UPDATE`, id).Scan(&data); err != nil {
		return notFoundOr("session "+id, err)
	}
	var s core.Session
	if err := json.Unmarshal(data, &s); err != nil {
		return errs.Errorf("heartbeat session %s: decode: %w", id, err)
	}
	s.HeartbeatAt = at
	s.LeaseExpiry = at.Add(leaseTTL)
	s.UpdatedAt = at
	s.Version++
	next, err := jsonText(&s)
	if err != nil {
		return errs.Errorf("heartbeat session: encode: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET data=$1, lease_expiry=$2, updated_at=$3, version=$4 WHERE id=$5 AND version < $4`,
		next, nullTime(s.LeaseExpiry), nullTime(s.UpdatedAt), s.Version, id); err != nil {
		return errs.Errorf("heartbeat session: update: %w", err)
	}
	return tx.Commit()
}

// DeleteSession removes a session or returns ErrNotFound.
func (p *Postgres) DeleteSession(ctx context.Context, id string) error {
	n, unsure, err := p.exec(ctx, `DELETE FROM sessions WHERE id=$1`, id)
	if err != nil {
		return errs.Errorf("delete session: %w", err)
	}
	if n == 0 && !unsure {
		return errs.Errorf("session %s: %w", id, ErrNotFound)
	}
	return nil
}

// PurgeSession implements SessionStore in one transaction.
func (p *Postgres) PurgeSession(ctx context.Context, id string) ([]string, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errs.Errorf("purge session: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	sessions := map[string]bool{id: true}
	tasks := map[string]bool{}
	// Follow the indexes from the session to its tasks, their subagents'
	// tasks and those subagents' sessions, one level a query.
	for newSessions, newTasks := []string{id}, []string{}; len(newSessions)+len(newTasks) > 0; {
		rows, err := tx.QueryContext(ctx,
			`SELECT id, session_id FROM tasks WHERE session_id = ANY($1) OR parent_task_id = ANY($2)`, newSessions, newTasks)
		if err != nil {
			return nil, errs.Errorf("purge session: tasks: %w", err)
		}
		newSessions, newTasks = []string{}, []string{}
		for rows.Next() {
			var tid, sid string
			if err := rows.Scan(&tid, &sid); err != nil {
				rows.Close()
				return nil, errs.Errorf("purge session: scan: %w", err)
			}
			if !tasks[tid] {
				tasks[tid] = true
				newTasks = append(newTasks, tid)
			}
			if sid != "" && !sessions[sid] {
				sessions[sid] = true
				newSessions = append(newSessions, sid)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, errs.Errorf("purge session: tasks: %w", err)
		}
	}
	sids, tids := keys(sessions), keys(tasks)
	tag, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ANY($1)`, sids)
	if err != nil {
		return nil, errs.Errorf("purge session: sessions: %w", err)
	}
	if rowsAffected(tag) == 0 && len(tids) == 0 {
		return nil, errs.Errorf("session %s: %w", id, ErrNotFound)
	}
	for _, q := range []string{
		`DELETE FROM events WHERE task_id = ANY($1)`,
		`DELETE FROM artifacts WHERE task_id = ANY($1)`,
		`DELETE FROM approvals WHERE task_id = ANY($1)`,
		`DELETE FROM checkpoints WHERE task_id = ANY($1)`,
		`DELETE FROM tasks WHERE id = ANY($1)`,
	} {
		if _, err := tx.ExecContext(ctx, q, tids); err != nil {
			return nil, errs.Errorf("purge session: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM workflow_runs WHERE session_id = ANY($1)`, sids); err != nil {
		return nil, errs.Errorf("purge session: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE session_id = ANY($1)`, sids); err != nil {
		return nil, errs.Errorf("purge session: checkpoints: %w", err)
	}
	// The sessions' own auto-created agents go with them, unless something
	// that remains still references them (PRD-035). Same transaction: the
	// check and the delete cannot be split by a concurrent create.
	if _, err := reapAgentsTx(ctx, tx, AgentReapOptions{CreatedBy: sids}); err != nil {
		return nil, errs.Errorf("purge session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, errs.Errorf("purge session: commit: %w", err)
	}
	return sids, nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ListSessions returns sessions matching the filter ordered by creation time.
func (p *Postgres) ListSessions(ctx context.Context, f SessionFilter) (out []*core.Session, err error) {
	err = p.patiently(ctx, func(ctx context.Context, _ bool) error {
		out, err = p.listSessionsOnce(ctx, f)
		return err
	})
	return out, err
}

func (p *Postgres) listSessionsOnce(ctx context.Context, f SessionFilter) ([]*core.Session, error) {
	order, cmp := listOrderSQL(f.Descending)
	dir, prefix := dirPrefix(f.ProjectDir)
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT data FROM sessions
		 WHERE ($1::text = '' OR agent_id = $1::text)
		   AND ($2::text = '' OR machine_id = $2::text)
		   AND ($3::text = '' OR status = $3::text)
		   AND (NOT $4::boolean OR lease_expiry IS NULL OR lease_expiry > now())
		   AND ($5::text = '' OR data->'spawned_by'->>'session_id' = $5::text)
		   AND ($6::text = '' OR workspace = $6::text OR workspace LIKE $7::text ESCAPE E'\\')
		   AND ($8::timestamptz IS NULL OR (created_at, id) `+cmp+` ($8::timestamptz, $9::text))
		   AND (NOT $11::boolean OR COALESCE(data->>'title','') <> '')
		   AND (NOT $12::boolean OR data->>'archived' = 'true')
		 ORDER BY created_at `+order+`, id `+order+`
		 LIMIT $10::bigint`,
		f.AgentID, f.MachineID, string(f.Status), f.AliveOnly, f.SpawnedBy,
		dir, likePattern(prefix), pageTime(f.Page), pageID(f.Page), limitOrAll(f.Limit), f.Named, f.Archived)
	if err != nil {
		return nil, errs.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Session, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list sessions: scan: %w", err)
		}
		var s core.Session
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, errs.Errorf("list sessions: decode: %w", err)
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// ExpireSessions marks sessions whose lease elapsed as offline and returns the
// affected IDs. It is atomic.
func (p *Postgres) ExpireSessions(ctx context.Context, now time.Time) ([]string, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errs.Errorf("expire sessions: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx,
		`SELECT id, data FROM sessions
		 WHERE lease_expiry IS NOT NULL AND lease_expiry < $1 AND status <> $2
		 FOR UPDATE`, now, string(core.SessionOffline))
	if err != nil {
		return nil, errs.Errorf("expire sessions: select: %w", err)
	}
	var expired []string
	updates := make(map[string]string)
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			rows.Close()
			return nil, errs.Errorf("expire sessions: scan: %w", err)
		}
		var s core.Session
		if err := json.Unmarshal(data, &s); err != nil {
			rows.Close()
			return nil, errs.Errorf("expire sessions: decode: %w", err)
		}
		s.Status = core.SessionOffline
		s.UpdatedAt = now
		s.Version++
		next, err := jsonText(&s)
		if err != nil {
			rows.Close()
			return nil, errs.Errorf("expire sessions: encode: %w", err)
		}
		updates[id] = next
		expired = append(expired, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, errs.Errorf("expire sessions: rows: %w", err)
	}
	for id, data := range updates {
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET data=$1, status=$2, updated_at=$3, version=(($1::jsonb)->>'version')::bigint WHERE id=$4 AND version < (($1::jsonb)->>'version')::bigint`,
			data, string(core.SessionOffline), now, id); err != nil {
			return nil, errs.Errorf("expire sessions: update %s: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errs.Errorf("expire sessions: commit: %w", err)
	}
	return expired, nil
}

// CreateTask stores a new task, returning ErrConflict on a duplicate ID.
func (p *Postgres) CreateTask(ctx context.Context, t *core.Task) error {
	if t == nil || t.ID == "" {
		return errs.Errorf("create task: missing id: %w", ErrInvalidArgument)
	}
	data, err := jsonText(t)
	if err != nil {
		return errs.Errorf("create task: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, created_at, version, data)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
		t.ID, t.AgentID, t.SessionID, t.ParentTaskID, t.IdempotencyKey, string(t.State), t.CreatedAt, t.Version, data)
	if err != nil {
		return errs.Errorf("create task: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "tasks", t.ID, data)) {
		return errs.Errorf("task %s already exists: %w", t.ID, ErrConflict)
	}
	p.tails.made(t.ID)
	return nil
}

// GetTask returns a task or ErrNotFound.
func (p *Postgres) GetTask(ctx context.Context, id string) (*core.Task, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM tasks WHERE id=$1`, []any{id}, &data)
	if err != nil {
		return nil, notFoundOr("task "+id, err)
	}
	var t core.Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, errs.Errorf("get task %s: decode: %w", id, err)
	}
	return &t, nil
}

// CompareAndSwapTask applies t only where the stored state and version match,
// bumping the version. It is a single atomic UPDATE.
func (p *Postgres) CompareAndSwapTask(ctx context.Context, t *core.Task, expectedState core.TaskState, expectedVersion int64) error {
	if t == nil {
		return errs.Errorf("compare-and-swap task: nil task: %w", ErrInvalidArgument)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	data, err := jsonText(next)
	if err != nil {
		return errs.Errorf("compare-and-swap task: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`UPDATE tasks SET data=$1, state=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5, version=$6
		 WHERE id=$7 AND state=$8 AND version=$9`,
		data, string(next.State), next.SessionID, next.ParentTaskID, next.IdempotencyKey, next.Version, next.ID, string(expectedState), expectedVersion)
	if err != nil {
		return errs.Errorf("compare-and-swap task: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "tasks", t.ID, data)) {
		return p.missingOrConflict(ctx, "tasks", t.ID)
	}
	return nil
}

// ClaimTask implements TaskLeaseStore. The lease is kept beside the record,
// outside its version, so renewing it never conflicts with a state change. The
// database's clock times it: the servers' own may differ.
func (p *Postgres) ClaimTask(ctx context.Context, id, owner string, ttl time.Duration) error {
	_, err := p.ClaimedTask(ctx, id, owner, ttl)
	return err
}

// ClaimedTask implements TaskClaimStore.
func (p *Postgres) ClaimedTask(ctx context.Context, id, owner string, ttl time.Duration) (*core.Task, error) {
	var data []byte
	err := p.patiently(ctx, func(ctx context.Context, unsure bool) error {
		return p.once(ctx, p.on(ctx), func(db statements) error {
			return db.QueryRowContext(ctx, leaseSQL+`(lease_expiry IS NULL OR lease_expiry <= now() OR $4::boolean AND lease_owner = $2) RETURNING data`,
				id, owner, ttl.Microseconds(), unsure).Scan(&data) // unsure: the earlier try may have got it
		})
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, p.missingOrConflict(ctx, "tasks", id)
	}
	if err != nil {
		return nil, errs.Errorf("lease task: %w", err)
	}
	p.recent.add(statement{q: leaseSQL + `(lease_expiry IS NULL OR lease_expiry <= now() OR lease_owner = $2)`, once: true, args: []driver.NamedValue{
		{Ordinal: 1, Value: id}, {Ordinal: 2, Value: owner}, {Ordinal: 3, Value: ttl.Microseconds()}}})
	var t core.Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, errs.Errorf("lease task %s: decode: %w", id, err)
	}
	return &t, nil
}

// RenewTask implements TaskLeaseStore. A lapsed lease nobody took is renewed.
func (p *Postgres) RenewTask(ctx context.Context, id, owner string, ttl time.Duration) error {
	n, _, err := p.exec(Urgent(ctx), leaseSQL+`lease_owner = $2`, id, owner, ttl.Microseconds())
	if err != nil {
		return errs.Errorf("lease task: %w", err)
	}
	if n == 0 {
		return p.missingOrConflict(ctx, "tasks", id)
	}
	return nil
}

// RenewTasks implements TaskClaimStore.
func (p *Postgres) RenewTasks(ctx context.Context, tasks map[string]string, ttl time.Duration) (lost []string, err error) {
	ids, owners := make([]string, 0, len(tasks)), make([]string, 0, len(tasks))
	for owner, id := range tasks {
		ids, owners = append(ids, id), append(owners, owner)
	}
	rows, err := p.on(Urgent(ctx)).QueryContext(ctx,
		`UPDATE tasks t SET lease_expiry=now() + $3::bigint * interval '1 microsecond'
		 FROM unnest($1::text[], $2::text[]) AS l(id, owner)
		 WHERE t.id = l.id AND t.lease_owner = l.owner RETURNING l.owner`,
		pq.Array(ids), pq.Array(owners), ttl.Microseconds())
	if err != nil {
		return nil, errs.Errorf("renew %d leases: %w", len(ids), err)
	}
	defer rows.Close()
	renewed := make(map[string]bool, len(ids))
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			return nil, errs.Errorf("renew leases: %w", err)
		}
		renewed[owner] = true
	}
	if err := rows.Err(); err != nil {
		return nil, errs.Errorf("renew leases: %w", err)
	}
	for _, owner := range owners {
		if !renewed[owner] {
			lost = append(lost, owner)
		}
	}
	return lost, nil
}

// ReleaseTask implements TaskLeaseStore.
func (p *Postgres) ReleaseTask(ctx context.Context, id, owner string) error {
	if _, _, err := p.exec(ctx,
		`UPDATE tasks SET lease_owner=NULL, lease_expiry=NULL WHERE id=$1 AND lease_owner=$2`, id, owner); err != nil {
		return errs.Errorf("release task: %w", err)
	}
	return nil
}

// AbandonedTasks implements AbandonedTaskStore.
func (p *Postgres) AbandonedTasks(ctx context.Context) (map[string]string, error) {
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT id, COALESCE(lease_owner, '') || ' ' || COALESCE(lease_expiry::text, '') || ' ' || version FROM tasks
		 WHERE state = ANY($1::text[]) AND (lease_expiry IS NULL OR lease_expiry <= now()) LIMIT 1000`,
		pq.Array([]string{string(core.TaskRunning), string(core.TaskRecovering), string(core.TaskWaitingApproval), string(core.TaskWaitingAgent)}))
	if err != nil {
		return nil, errs.Errorf("look for abandoned tasks: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, lease string
		if err := rows.Scan(&id, &lease); err != nil {
			return nil, errs.Errorf("look for abandoned tasks: %w", err)
		}
		out[id] = lease
	}
	return out, rows.Err()
}

const leaseSQL = `UPDATE tasks SET lease_owner=$2::text, lease_expiry=now() + $3::bigint * interval '1 microsecond' WHERE id=$1 AND `

// UpdateTask replaces a task when its stored version matches.
func (p *Postgres) UpdateTask(ctx context.Context, t *core.Task, expectedVersion int64) error {
	if t == nil {
		return errs.Errorf("update task: nil task: %w", ErrInvalidArgument)
	}
	next := cloneTask(t)
	next.Version = expectedVersion + 1
	data, err := jsonText(next)
	if err != nil {
		return errs.Errorf("update task: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`UPDATE tasks SET data=$1, agent_id=$2, session_id=$3, parent_task_id=$4, idempotency_key=$5, state=$6, version=$7
		 WHERE id=$8 AND version=$9`,
		data, next.AgentID, next.SessionID, next.ParentTaskID, next.IdempotencyKey, string(next.State), next.Version, next.ID, expectedVersion)
	if err != nil {
		return errs.Errorf("update task: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "tasks", t.ID, data)) {
		return p.missingOrConflict(ctx, "tasks", t.ID)
	}
	return nil
}

// ListTasks returns tasks matching the filter ordered by creation time.
func (p *Postgres) ListTasks(ctx context.Context, f TaskFilter) (out []*core.Task, err error) {
	err = p.patiently(ctx, func(ctx context.Context, _ bool) error {
		out, err = p.listTasksOnce(ctx, f)
		return err
	})
	return out, err
}

func (p *Postgres) listTasksOnce(ctx context.Context, f TaskFilter) ([]*core.Task, error) {
	order, cmp := listOrderSQL(f.Descending)
	dir, prefix := dirPrefix(f.ProjectDir)
	where := `($1::text = '' OR agent_id = $1::text)
		   AND ($2::text = '' OR session_id = $2::text)
		   AND ($3::text = '' OR state = $3::text)
		   AND ($4::text = '' OR parent_task_id = $4::text)
		   AND (NOT $5::boolean OR parent_task_id = '')
		   AND ($6::text = '' OR project_dir = $6::text OR (NOT $11::boolean AND project_dir LIKE $7::text ESCAPE E'\\'))
		   AND (NOT $12::boolean OR (parent_task_id = '' AND session_id <> ''
		        AND COALESCE(data->'metadata'->>'no_session_persistence','') <> 'true'))`
	page := `($8::timestamptz IS NULL OR (created_at, id) ` + cmp + ` ($8::timestamptz, $9::text))`
	sorted := ` ORDER BY created_at ` + order + `, id ` + order
	q := `SELECT data FROM tasks WHERE ` + where + ` AND ` + page + sorted + ` LIMIT $10::bigint`
	if f.LatestPerSession {
		// Choose and sort ids alone, then fetch the chosen rows: sorting
		// whole tasks spills to disk. The inner order is
		// tasks_session_latest_idx read backwards. The page applies to the
		// chosen tasks, so a session never returns with an older one.
		q = `SELECT (SELECT data FROM tasks WHERE tasks.id = latest.id) FROM (
		        SELECT id, created_at FROM (
		          SELECT DISTINCT ON (session_id) id, created_at FROM tasks
		          WHERE ` + where + `
		          ORDER BY session_id DESC, created_at DESC, id DESC
		        ) newest
		        WHERE ` + page + sorted + ` LIMIT $10::bigint
		      ) latest` + sorted
	}
	rows, err := p.on(ctx).QueryContext(ctx, q,
		f.AgentID, f.SessionID, string(f.State), f.ParentTaskID, f.Roots,
		dir, likePattern(prefix), pageTime(f.Page), pageID(f.Page), limitOrAll(f.Limit), f.ExactDir, f.Resumable)
	if err != nil {
		return nil, errs.Errorf("list tasks: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Task, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list tasks: scan: %w", err)
		}
		var t core.Task
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, errs.Errorf("list tasks: decode: %w", err)
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

// ListSubagents implements SubagentStore: child tasks of parentTaskID in
// creation order.
func (p *Postgres) ListSubagents(ctx context.Context, parentTaskID string, limit int) ([]*core.Task, error) {
	return p.ListTasks(ctx, TaskFilter{ParentTaskID: parentTaskID, Limit: limit})
}

// FindTaskByIdempotencyKey implements TaskLookupStore in O(1) via the
// idempotency_key index.
func (p *Postgres) FindTaskByIdempotencyKey(ctx context.Context, key string) (*core.Task, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM tasks WHERE idempotency_key=$1 AND idempotency_key <> '' LIMIT 1`, []any{key}, &data)
	if err != nil {
		return nil, notFoundOr("idempotent task", err)
	}
	var t core.Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, errs.Errorf("find task by idempotency key: decode: %w", err)
	}
	return &t, nil
}

// AppendEvent records an event, assigning a per-task sequence number.
func (p *Postgres) AppendEvent(ctx context.Context, e *core.Event) error {
	return p.AppendEvents(ctx, []*core.Event{e})
}

// lastSequences is the last event sequence of each task, 0 without events.
func lastSequences(ctx context.Context, tx *sql.Tx, tasks []string) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT t, COALESCE((SELECT MAX(seq) FROM events WHERE task_id=t),0) FROM unnest($1::text[]) AS t`, pq.Array(tasks))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	last := make(map[string]int64, len(tasks))
	for rows.Next() {
		var task string
		var seq int64
		if err := rows.Scan(&task, &seq); err != nil {
			return nil, err
		}
		last[task] = seq
	}
	return last, rows.Err()
}

// eventPage is how many events ListEvents reads with one query. Asked for
// every event of a long task at once, PostgreSQL sorts them on disk; a page is
// read in index order.
const eventPage = 5000

// ListEvents returns events for a task with Seq > afterSeq ordered by Seq.
func (p *Postgres) ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	out := make([]*core.Event, 0)
	for {
		n := eventPage
		if limit > 0 {
			n = min(n, limit-len(out))
		}
		page, last, err := p.listEventPage(ctx, taskID, afterSeq, n)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < n || len(out) == limit {
			return out, nil
		}
		afterSeq = last
	}
}

// listEventPage returns up to limit events after afterSeq, and the sequence of
// the last one.
func (p *Postgres) listEventPage(ctx context.Context, taskID string, afterSeq int64, limit int) (out []*core.Event, last int64, err error) {
	err = p.patiently(ctx, func(ctx context.Context, _ bool) error {
		out, last, err = p.listEventPageOnce(ctx, taskID, afterSeq, limit)
		return err
	})
	return out, last, err
}

func (p *Postgres) listEventPageOnce(ctx context.Context, taskID string, afterSeq int64, limit int) (out []*core.Event, last int64, err error) {
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT seq, data FROM events WHERE task_id=$1::text AND seq>$2 ORDER BY seq ASC LIMIT $3::bigint`,
		taskID, afterSeq, limit)
	if err != nil {
		return nil, 0, errs.Errorf("list events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&last, &data); err != nil {
			return nil, 0, errs.Errorf("list events: scan: %w", err)
		}
		var e core.Event
		if err := json.Unmarshal(data, &e); err != nil {
			return nil, 0, errs.Errorf("list events: decode: %w", err)
		}
		out = append(out, &e)
	}
	return out, last, rows.Err()
}

// PutArtifact stores or replaces an artifact reference.
func (p *Postgres) PutArtifact(ctx context.Context, a *core.Artifact) error {
	if a == nil || a.ID == "" {
		return errs.Errorf("put artifact: missing id: %w", ErrInvalidArgument)
	}
	data, err := jsonText(a)
	if err != nil {
		return errs.Errorf("put artifact: encode: %w", err)
	}
	_, _, err = p.exec(ctx,
		`INSERT INTO artifacts (id, task_id, created_at, data) VALUES ($1,$2,$3,$4)
		 ON CONFLICT (id) DO UPDATE SET task_id=EXCLUDED.task_id, created_at=EXCLUDED.created_at, data=EXCLUDED.data`,
		a.ID, a.TaskID, a.CreatedAt, data)
	if err != nil {
		return errs.Errorf("put artifact: %w", err)
	}
	return nil
}

// GetArtifact returns an artifact or ErrNotFound.
func (p *Postgres) GetArtifact(ctx context.Context, id string) (*core.Artifact, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM artifacts WHERE id=$1`, []any{id}, &data)
	if err != nil {
		return nil, notFoundOr("artifact "+id, err)
	}
	var a core.Artifact
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, errs.Errorf("get artifact %s: decode: %w", id, err)
	}
	return &a, nil
}

// ListArtifacts returns artifacts for a task (or all when taskID is empty).
func (p *Postgres) ListArtifacts(ctx context.Context, taskID string) ([]*core.Artifact, error) {
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT data FROM artifacts WHERE ($1::text = '' OR task_id = $1::text) ORDER BY created_at ASC, id ASC`,
		taskID)
	if err != nil {
		return nil, errs.Errorf("list artifacts: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Artifact, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list artifacts: scan: %w", err)
		}
		var a core.Artifact
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, errs.Errorf("list artifacts: decode: %w", err)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// PutCheckpoint stores or replaces a checkpoint.
func (p *Postgres) PutCheckpoint(ctx context.Context, c *core.Checkpoint) error {
	if c == nil {
		return errs.Errorf("put checkpoint: nil checkpoint: %w", ErrInvalidArgument)
	}
	cp := cloneCheckpoint(c)
	if cp.ID == "" {
		cp.ID = core.NewID(core.PrefixCheckpoint)
	}
	data, err := jsonText(cp)
	if err != nil {
		return errs.Errorf("put checkpoint: encode: %w", err)
	}
	_, _, err = p.exec(ctx,
		`INSERT INTO checkpoints (id, session_id, task_id, created_at, data) VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (id) DO UPDATE SET session_id=EXCLUDED.session_id, task_id=EXCLUDED.task_id,
		   created_at=EXCLUDED.created_at, data=EXCLUDED.data`,
		cp.ID, cp.SessionID, cp.TaskID, cp.CreatedAt, data)
	if err != nil {
		return errs.Errorf("put checkpoint: %w", err)
	}
	return nil
}

// LatestCheckpoint returns the most recent checkpoint for a session.
func (p *Postgres) LatestCheckpoint(ctx context.Context, sessionID string) (*core.Checkpoint, error) {
	var data []byte
	err := p.on(ctx).QueryRowContext(ctx,
		`SELECT data FROM checkpoints WHERE session_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1`,
		sessionID).Scan(&data)
	if err != nil {
		return nil, notFoundOr("checkpoint for session "+sessionID, err)
	}
	var c core.Checkpoint
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, errs.Errorf("latest checkpoint: decode: %w", err)
	}
	return &c, nil
}

// ListCheckpoints returns checkpoints for a session, newest first.
func (p *Postgres) ListCheckpoints(ctx context.Context, sessionID string, limit int) ([]*core.Checkpoint, error) {
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT data FROM checkpoints WHERE session_id=$1::text ORDER BY created_at DESC, id DESC LIMIT $2::bigint`,
		sessionID, limitOrAll(limit))
	if err != nil {
		return nil, errs.Errorf("list checkpoints: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Checkpoint, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list checkpoints: scan: %w", err)
		}
		var c core.Checkpoint
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, errs.Errorf("list checkpoints: decode: %w", err)
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}

// CreateApproval stores a new approval, returning ErrConflict on a duplicate.
func (p *Postgres) CreateApproval(ctx context.Context, a *core.Approval) error {
	if a == nil || a.ID == "" {
		return errs.Errorf("create approval: missing id: %w", ErrInvalidArgument)
	}
	data, err := jsonText(a)
	if err != nil {
		return errs.Errorf("create approval: encode: %w", err)
	}
	n, unsure, err := p.exec(ctx,
		`INSERT INTO approvals (id, task_id, state, requested_at, data) VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (id) DO NOTHING`,
		a.ID, a.TaskID, a.State, a.RequestedAt, data)
	if err != nil {
		return errs.Errorf("create approval: %w", err)
	}
	if n == 0 && !(unsure && p.has(ctx, "approvals", a.ID, data)) {
		return errs.Errorf("approval %s already exists: %w", a.ID, ErrConflict)
	}
	return nil
}

// GetApproval returns an approval or ErrNotFound.
func (p *Postgres) GetApproval(ctx context.Context, id string) (*core.Approval, error) {
	var data []byte
	err := p.row(ctx, `SELECT data FROM approvals WHERE id=$1`, []any{id}, &data)
	if err != nil {
		return nil, notFoundOr("approval "+id, err)
	}
	var a core.Approval
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, errs.Errorf("get approval %s: decode: %w", id, err)
	}
	return &a, nil
}

// DecideApproval records a decision for an approval.
func (p *Postgres) DecideApproval(ctx context.Context, id, decision, by string, at time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("decide approval: begin: %w", err)
	}
	defer tx.Rollback()

	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM approvals WHERE id=$1 FOR UPDATE`, id).Scan(&data); err != nil {
		return notFoundOr("approval "+id, err)
	}
	var a core.Approval
	if err := json.Unmarshal(data, &a); err != nil {
		return errs.Errorf("decide approval %s: decode: %w", id, err)
	}
	if a.State != core.ApprovalPending {
		return errDecided(&a)
	}
	a.State = decision
	a.DecidedBy = by
	decidedAt := at
	a.DecidedAt = &decidedAt
	next, err := jsonText(&a)
	if err != nil {
		return errs.Errorf("decide approval: encode: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE approvals SET state=$1, data=$2 WHERE id=$3 AND state='pending'`, decision, next, id); err != nil {
		return errs.Errorf("decide approval: update: %w", err)
	}
	return tx.Commit()
}

// AnswerApproval records answers to a question approval.
func (p *Postgres) AnswerApproval(ctx context.Context, id string, answers map[string]string, by string, at time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Errorf("answer approval: begin: %w", err)
	}
	defer tx.Rollback()

	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT data FROM approvals WHERE id=$1 FOR UPDATE`, id).Scan(&data); err != nil {
		return notFoundOr("approval "+id, err)
	}
	var a core.Approval
	if err := json.Unmarshal(data, &a); err != nil {
		return errs.Errorf("answer approval %s: decode: %w", id, err)
	}
	if a.State != core.ApprovalPending {
		return errDecided(&a)
	}
	a.State = core.ApprovalApproved
	a.DecidedBy = by
	decidedAt := at
	a.DecidedAt = &decidedAt
	a.Answers = answers
	next, err := jsonText(&a)
	if err != nil {
		return errs.Errorf("answer approval: encode: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE approvals SET state=$1, data=$2 WHERE id=$3 AND state='pending'`, core.ApprovalApproved, next, id); err != nil {
		return errs.Errorf("answer approval: update: %w", err)
	}
	return tx.Commit()
}

// ListApprovals returns approvals matching task and state, oldest first.
func (p *Postgres) ListApprovals(ctx context.Context, taskID, state string) ([]*core.Approval, error) {
	rows, err := p.on(ctx).QueryContext(ctx,
		`SELECT data FROM approvals
		 WHERE ($1::text = '' OR task_id = $1::text) AND ($2::text = '' OR state = $2::text)
		 ORDER BY requested_at ASC, id ASC`,
		taskID, state)
	if err != nil {
		return nil, errs.Errorf("list approvals: %w", err)
	}
	defer rows.Close()
	out := make([]*core.Approval, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, errs.Errorf("list approvals: scan: %w", err)
		}
		var a core.Approval
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, errs.Errorf("list approvals: decode: %w", err)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// ClaimIdempotency atomically claims a key for ttl using INSERT ... ON CONFLICT
// DO NOTHING. It returns true when the key was newly claimed.
func (p *Postgres) ClaimIdempotency(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	now := time.Now().UTC()
	// Purge an expired row for this key first so a lapsed claim can be retaken.
	if _, _, err := p.exec(ctx,
		`DELETE FROM idempotency WHERE key=$1 AND expires_at <= $2`, key, now); err != nil {
		return false, errs.Errorf("claim idempotency: purge: %w", err)
	}
	n, _, err := p.exec(ctx,
		`INSERT INTO idempotency (key, expires_at) VALUES ($1,$2) ON CONFLICT (key) DO NOTHING`,
		key, now.Add(ttl))
	if err != nil {
		return false, errs.Errorf("claim idempotency: %w", err)
	}
	return n == 1, nil
}

// missingOrConflict distinguishes a missing row from a version mismatch after
// an UPDATE affected no rows.
func (p *Postgres) missingOrConflict(ctx context.Context, table, id string) error {
	var exists bool
	err := p.row(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1)`, []any{id}, &exists)
	if err != nil {
		return errs.Errorf("check %s %s: %w", table, id, err)
	}
	if !exists {
		return errs.Errorf("%s %s: %w", table, id, ErrNotFound)
	}
	return errs.Errorf("%s %s: %w", table, id, ErrConflict)
}

// rowsAffected is sql.Result.RowsAffected without the error boilerplate.
//
//go:noinline
func rowsAffected(res sql.Result) int64 {
	n, err := res.RowsAffected()
	if err != nil {
		return 0
	}
	return n
}

// notFoundOr maps sql.ErrNoRows to ErrNotFound, preserving other errors.
func notFoundOr(label string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errs.Errorf("%s: %w", label, ErrNotFound)
	}
	return errs.Errorf("%s: %w", label, err)
}

// nullTime renders a zero time as SQL NULL so that empty timestamps do not
// collide with real values.
//
//go:noinline
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

// limitOrAll maps a zero limit to SQL's "no limit" (LIMIT NULL).
func limitOrAll(limit int) any {
	if limit <= 0 {
		return nil
	}
	return limit
}

// listOrderSQL returns the ORDER BY direction and the keyset comparison
// operator for a list order.
func listOrderSQL(desc bool) (order, cmp string) {
	if desc {
		return "DESC", "<"
	}
	return "ASC", ">"
}

// pageTime and pageID render a Page cursor for SQL; nil/empty means no page.
//
//go:noinline
func pageTime(p *Page) any {
	if p == nil {
		return nil
	}
	return p.AfterCreatedAt.UTC()
}

func pageID(p *Page) string {
	if p == nil {
		return ""
	}
	return p.AfterID
}

// dirPrefix splits a project directory into the exact value and the prefix
// that matches everything below it.
func dirPrefix(dir string) (exact, prefix string) {
	if dir == "" {
		return "", ""
	}
	return dir, strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator)
}

// likePattern escapes LIKE wildcards so a folder path matches literally, and
// appends the "anything below" wildcard.
func likePattern(prefix string) string {
	if prefix == "" {
		return ""
	}
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
}

// jsonFilter renders a label map as a JSON containment operand, or nil.
func jsonFilter(labels map[string]string) any {
	if len(labels) == 0 {
		return nil
	}
	text, err := jsonText(labels)
	if err != nil {
		return nil
	}
	return text
}
