package store

// What was spent (PRD-078), kept apart from tasks: a deleted conversation has
// still been paid for. Rows are sums per day, project, model and provider, so reading
// them does not depend on how many tasks there are.

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// SpendingStore adds up what model replies cost.
type SpendingStore interface {
	// AddSpending adds one reply to the sums of its day, project, model and
	// provider.
	AddSpending(ctx context.Context, s core.Spending) error
	// ListSpending returns the sums from day since on ("" = all), ordered by
	// day, project, model and provider.
	ListSpending(ctx context.Context, since string) ([]core.Spending, error)
	// ListConversationSpending returns what the most expensive conversations
	// cost from day since on, in all or in one project, at most limit of them.
	// Those with the same cost are ordered by their tokens.
	ListConversationSpending(ctx context.Context, since, project string, limit int) ([]core.Spending, error)
	// ConversationSpending is all that one conversation cost.
	ConversationSpending(ctx context.Context, session string) (core.Spending, error)
}

// SpendingFile is beside the file store's state file. One JSON object a line,
// each added to the sums. Deleting it, with the daemon stopped, starts again
// from the conversations that are still stored.
const SpendingFile = "spending.jsonl"

type spendingKey struct{ day, project, model, provider, session string }

// spendingBook is the file store's sums, and its file unless path is "".
type spendingBook struct {
	mu   sync.Mutex
	path string
	rows spendingRows // what the file holds
	sums spendingRows // over all conversations
	err  error        // why the file could not be read
	// lines are in the file; it is written anew when most of them say no more
	// than their sum.
	lines int
}

func (b *spendingBook) tooLong() bool { return b.lines > 1000+2*len(b.rows.list) }

// spendingRows adds up by key. The list is what a report goes through: with
// 100,000 rows that is several times as fast as going through a map of them.
type spendingRows struct {
	at   map[spendingKey]*core.Spending
	list []*core.Spending
}

func (r *spendingRows) add(s core.Spending) {
	k := spendingKey{s.Day, s.Project, s.Model, s.Provider, s.Session}
	sum := r.at[k]
	if sum == nil {
		if r.at == nil {
			r.at = map[spendingKey]*core.Spending{}
		}
		sum = &core.Spending{Day: s.Day, Project: s.Project, Model: s.Model, Provider: s.Provider, Session: s.Session}
		r.at[k], r.list = sum, append(r.list, sum)
	}
	sum.Add(s)
}

// since returns copies of the rows from a day on, in order.
func (r *spendingRows) since(day string) []core.Spending {
	some := make([]*core.Spending, 0, len(r.list))
	for _, s := range r.list {
		if s.Day >= day {
			some = append(some, s)
		}
	}
	sort.Slice(some, func(i, j int) bool {
		a, b := some[i], some[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Session < b.Session
	})
	out := make([]core.Spending, len(some))
	for i, s := range some {
		out[i] = *s
	}
	return out
}

func (b *spendingBook) addLocked(s core.Spending) {
	b.rows.add(s)
	s.Session = ""
	b.sums.add(s)
}

// open reads the file. Without one it starts with earlier, what the stored
// conversations say was spent.
func (b *spendingBook) open(path string, earlier func() []core.Spending) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.path = path
	data, err := disk.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		for _, s := range earlier() {
			b.addLocked(s)
		}
		return b.rewriteLocked()
	}
	if err != nil {
		b.err = errs.Errorf("spending: %w", err)
		return b.err
	}
	lines := 0
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		lines++
		var s core.Spending
		if json.Unmarshal(sc.Bytes(), &s) == nil && s.Day != "" { // a crash can cut a line short
			b.addLocked(s)
		}
	}
	if sc.Err() != nil {
		b.err = errs.Errorf("spending: %s: %w", path, sc.Err())
		return b.err
	}
	if b.lines = lines; b.tooLong() || len(data) > 0 && data[len(data)-1] != '\n' {
		return b.rewriteLocked()
	}
	return nil
}

// rewriteLocked replaces the file by one line per row.
func (b *spendingBook) rewriteLocked() error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, s := range b.rows.since("") {
		if err := enc.Encode(s); err != nil {
			return errs.Errorf("spending: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return errs.Errorf("spending: %w", err)
	}
	// On disk before the rename: a power cut must not leave an empty file,
	// which open would read as "nothing was spent".
	tmp := b.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		_, err = f.Write(buf.Bytes())
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err == nil {
		err = disk.Rename(tmp, b.path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return errs.Errorf("spending: %w", err)
	}
	b.lines = len(b.rows.list)
	return nil
}

// appendLine adds a line to a file, or leaves the file as it was. A line that
// a crash cut short is ended first, so that it does not spoil this one.
func appendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	size := fi.Size()
	data := append(line, '\n')
	if last := []byte{'\n'}; size > 0 {
		if _, err := f.ReadAt(last, size-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	if _, err := f.Write(data); err != nil {
		return errors.Join(err, os.Truncate(path, size))
	}
	return nil
}

// AddSpending implements SpendingStore.
func (m *Memory) AddSpending(ctx context.Context, s core.Spending) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Day == "" {
		return errs.Errorf("spending: day is required: %w", ErrInvalidArgument)
	}
	b := &m.spending
	b.mu.Lock()
	defer b.mu.Unlock()
	b.addLocked(s)
	if b.path == "" {
		return nil
	}
	line, err := json.Marshal(s)
	if err == nil {
		err = appendLine(b.path, line)
	}
	if err != nil {
		return errs.Errorf("spending: %w", err)
	}
	if b.lines++; b.err == nil && b.tooLong() {
		_ = b.rewriteLocked() // the reply is counted; the next one tries again
	}
	return nil
}

// ListSpending implements SpendingStore.
func (m *Memory) ListSpending(ctx context.Context, since string) ([]core.Spending, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := &m.spending
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return nil, b.err
	}
	return b.sums.since(since), nil
}

// ListConversationSpending implements SpendingStore.
func (m *Memory) ListConversationSpending(ctx context.Context, since, project string, limit int) ([]core.Spending, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := &m.spending
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return nil, b.err
	}
	sums := map[string]*core.Spending{}
	for _, s := range b.rows.list {
		if s.Session == "" || s.Day < since || project != "" && s.Project != project {
			continue
		}
		sum := sums[s.Session]
		if sum == nil {
			sum = &core.Spending{Session: s.Session}
			sums[s.Session] = sum
		}
		sum.Project = max(sum.Project, s.Project)
		sum.Add(*s)
	}
	all := make([]*core.Spending, 0, len(sums))
	for _, s := range sums {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		if x, y := a.Tokens(), b.Tokens(); x != y {
			return x > y
		}
		return a.Session < b.Session
	})
	out := make([]core.Spending, 0, limit)
	for _, s := range all[:min(limit, len(all))] {
		out = append(out, *s)
	}
	return out, nil
}

// openSpending reads the sums beside the state file.
func (m *Memory) openSpending() error {
	return m.spending.open(filepath.Join(filepath.Dir(m.path), SpendingFile), m.earlierSpending)
}

// earlierSpending is what the finished runs in the store cost, from the time
// before spending was kept. Their events do not name the model, so it is the
// one their conversation uses now, and a cost of 0 meant that no price was
// known. Runs with --no-session-persistence and their subagents are left out.
func (m *Memory) earlierSpending() []core.Spending {
	m.mu.RLock()
	defer m.mu.RUnlock()
	unsaved := func(t *core.Task) bool {
		for depth := 0; t != nil && depth < 100; depth++ {
			if t.Metadata["no_session_persistence"] == "true" {
				return true
			}
			t = m.tasks[t.ParentTaskID]
		}
		return false
	}
	var out []core.Spending
	for _, e := range m.events {
		t := m.tasks[e.TaskID]
		if e.Type != "task.completed" || t == nil || unsaved(t) {
			continue
		}
		num := func(k string) float64 { v, _ := e.Data[k].(float64); return v }
		s := core.Spending{
			Day: e.At.Local().Format(time.DateOnly), Project: t.Metadata["settings_dir"], Session: m.conversationLocked(t),
			InputTokens: int64(num("input_tokens")), OutputTokens: int64(num("output_tokens")), CostUSD: num("cost_usd"),
		}
		if s.Project == "" {
			s.Project = t.Metadata["project_dir"]
		}
		if ses := m.sessions[t.SessionID]; ses != nil {
			s.Model, s.Provider = ses.Model, ses.Provider
		}
		if a := m.agents[t.AgentID]; a != nil && s.Model == "" {
			s.Model, s.Provider = a.Model, a.Provider
		}
		if s.CostUSD == 0 {
			s.UnpricedTokens = s.Tokens()
		}
		if s.Tokens() > 0 {
			out = append(out, s)
		}
	}
	return out
}

// conversationLocked is the session in which t's work was asked for: a
// subagent's is its parent's.
func (m *Memory) conversationLocked(t *core.Task) string {
	for depth := 0; t.ParentTaskID != "" && depth < 100; depth++ {
		up := m.tasks[t.ParentTaskID]
		if up == nil {
			break
		}
		t = up
	}
	return t.SessionID
}

const spendingSchema = `CREATE TABLE spending (
	day         text NOT NULL,
	project     text NOT NULL,
	model       text NOT NULL,
	input       bigint NOT NULL,
	output      bigint NOT NULL,
	cache_read  bigint NOT NULL,
	cache_write bigint NOT NULL,
	usd         double precision NOT NULL,
	unpriced    bigint NOT NULL,
	PRIMARY KEY (day, project, model)
)`

// spendingSessionsSchema has the same sums for each conversation. It is a
// table of its own, so that an older server on the same database still adds to
// the first one.
const spendingSessionsSchema = `CREATE TABLE spending_sessions (
	day         text NOT NULL,
	project     text NOT NULL,
	model       text NOT NULL,
	session     text NOT NULL,
	input       bigint NOT NULL,
	output      bigint NOT NULL,
	cache_read  bigint NOT NULL,
	cache_write bigint NOT NULL,
	usd         double precision NOT NULL,
	unpriced    bigint NOT NULL,
	PRIMARY KEY (day, project, model, session)
)`

// spendingProvidersSchema has the sums for each provider, for the same reason in
// a table of its own. What the first table has more is of no known provider.
const spendingProvidersSchema = `CREATE TABLE spending_providers (
	day         text NOT NULL,
	project     text NOT NULL,
	model       text NOT NULL,
	provider    text NOT NULL,
	input       bigint NOT NULL,
	output      bigint NOT NULL,
	cache_read  bigint NOT NULL,
	cache_write bigint NOT NULL,
	usd         double precision NOT NULL,
	unpriced    bigint NOT NULL,
	PRIMARY KEY (day, project, model, provider)
)`

// earlierSpendingSQL is earlierSpending in SQL; $1 is the server's offset
// from UTC in seconds.
const earlierSpendingSQL = `INSERT INTO spending
WITH RECURSIVE unsaved AS (
	SELECT id FROM tasks WHERE data->'metadata'->>'no_session_persistence' = 'true'
	UNION SELECT t.id FROM tasks t JOIN unsaved u ON t.parent_task_id = u.id)
SELECT day, project, model, sum(input), sum(output), 0, 0, sum(usd), COALESCE(sum(input + output) FILTER (WHERE usd = 0), 0)
FROM (SELECT
	to_char((e.at AT TIME ZONE 'UTC') + $1 * interval '1 second', 'YYYY-MM-DD') AS day,
	COALESCE(NULLIF(t.data->'metadata'->>'settings_dir', ''), t.data->'metadata'->>'project_dir', '') AS project,
	COALESCE(NULLIF(s.data->>'model', ''), a.data->>'model', '') AS model,
	COALESCE((e.data->'data'->>'input_tokens')::numeric::bigint, 0) AS input,
	COALESCE((e.data->'data'->>'output_tokens')::numeric::bigint, 0) AS output,
	COALESCE((e.data->'data'->>'cost_usd')::double precision, 0) AS usd
	FROM events e JOIN tasks t ON t.id = e.task_id
	LEFT JOIN sessions s ON s.id = t.session_id
	LEFT JOIN agents a ON a.id = t.agent_id
	WHERE e.data->>'type' = 'task.completed' AND t.id NOT IN (SELECT id FROM unsaved)) runs
WHERE input + output > 0
GROUP BY day, project, model`

// migrateSpending creates the tables once, the first with what the stored runs
// cost. The lock serialises servers that open the same database.
func (p *Postgres) migrateSpending(ctx context.Context) error {
	exists := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) (first, second, third bool, err error) {
		err = q.QueryRowContext(ctx, `SELECT to_regclass('spending') IS NOT NULL, to_regclass('spending_sessions') IS NOT NULL,
			to_regclass('spending_providers') IS NOT NULL`).Scan(&first, &second, &third)
		return first, second, third, err
	}
	if first, second, third, err := exists(p.db); err != nil || first && second && third {
		return err
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE events IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	first, second, third, err := exists(tx)
	if err != nil {
		return err
	}
	if !first {
		if _, err := tx.ExecContext(ctx, spendingSchema); err != nil {
			return err
		}
		_, offset := time.Now().Zone()
		if _, err := tx.ExecContext(ctx, earlierSpendingSQL, offset); err != nil {
			return err
		}
	}
	if !second {
		if _, err := tx.ExecContext(ctx, spendingSessionsSchema); err != nil {
			return err
		}
	}
	if !third {
		if _, err := tx.ExecContext(ctx, spendingProvidersSchema); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AddSpending implements SpendingStore.
func (p *Postgres) AddSpending(ctx context.Context, s core.Spending) error {
	return p.AddSpendingOnce(ctx, core.NewID("spend_"), s)
}

// SpendingOnceStore is a SpendingStore that can be told the same thing again
// when nobody knows whether it was stored.
type SpendingOnceStore interface {
	SpendingStore
	// AddSpendingOnce is AddSpending unless it was called with id, within the
	// last hour, and that was stored.
	AddSpendingOnce(ctx context.Context, id string, s core.Spending) error
}

// AddSpendingOnce implements SpendingOnceStore.
func (p *Postgres) AddSpendingOnce(ctx context.Context, id string, s core.Spending) error {
	if s.Day == "" {
		return errs.Errorf("spending: day is required: %w", ErrInvalidArgument)
	}
	const more = ` DO UPDATE SET input = o.input + EXCLUDED.input, output = o.output + EXCLUDED.output,
		cache_read = o.cache_read + EXCLUDED.cache_read, cache_write = o.cache_write + EXCLUDED.cache_write,
		usd = o.usd + EXCLUDED.usd, unpriced = o.unpriced + EXCLUDED.unpriced`
	// One statement: all tables get the reply, or none does.
	_, err := p.db.ExecContext(ctx, `WITH once AS (INSERT INTO idempotency (key, expires_at) VALUES ($12, now() + interval '1 hour')
		ON CONFLICT DO NOTHING RETURNING key),
		old AS (DELETE FROM idempotency WHERE key IN (SELECT key FROM idempotency WHERE expires_at < now() - interval '1 hour' LIMIT 10 FOR UPDATE SKIP LOCKED)),
		per_session AS (INSERT INTO spending_sessions AS o
		SELECT $1::text,$2::text,$3::text,$4::text,$5::bigint,$6::bigint,$7::bigint,$8::bigint,$9::double precision,$10::bigint FROM once WHERE $4::text <> ''
		ON CONFLICT (day, project, model, session)`+more+`),
		per_provider AS (INSERT INTO spending_providers AS o
		SELECT $1::text,$2::text,$3::text,$11::text,$5::bigint,$6::bigint,$7::bigint,$8::bigint,$9::double precision,$10::bigint FROM once WHERE $11::text <> ''
		ON CONFLICT (day, project, model, provider)`+more+`)
		INSERT INTO spending AS o SELECT $1::text,$2::text,$3::text,$5::bigint,$6::bigint,$7::bigint,$8::bigint,$9::double precision,$10::bigint FROM once ON CONFLICT (day, project, model)`+more,
		s.Day, s.Project, s.Model, s.Session, s.InputTokens, s.OutputTokens, s.CacheReadTokens, s.CacheWriteTokens, s.CostUSD, s.UnpricedTokens, s.Provider, "spending:"+id)
	if err != nil {
		return errs.Errorf("spending: %w", err)
	}
	return nil
}

// ListSpending implements SpendingStore.
func (p *Postgres) ListSpending(ctx context.Context, since string) ([]core.Spending, error) {
	rows, err := p.db.QueryContext(ctx, `WITH known AS (SELECT * FROM spending_providers WHERE day >= $1),
		sums AS (SELECT day, project, model, sum(input)::bigint AS input, sum(output)::bigint AS output, sum(cache_read)::bigint AS cache_read,
			sum(cache_write)::bigint AS cache_write, sum(usd) AS usd, sum(unpriced)::bigint AS unpriced FROM known GROUP BY day, project, model),
		rest AS (SELECT s.day, s.project, s.model, '' AS provider, s.input - COALESCE(k.input, 0) AS input, s.output - COALESCE(k.output, 0) AS output,
			s.cache_read - COALESCE(k.cache_read, 0) AS cache_read, s.cache_write - COALESCE(k.cache_write, 0) AS cache_write,
			s.usd - COALESCE(k.usd, 0) AS usd, s.unpriced - COALESCE(k.unpriced, 0) AS unpriced
			FROM spending s LEFT JOIN sums k USING (day, project, model) WHERE s.day >= $1)
		SELECT day, project, model, provider, input, output, cache_read, cache_write, usd, unpriced FROM (
			SELECT * FROM known UNION ALL SELECT * FROM rest WHERE input + output + cache_read + cache_write > 0 OR usd > 1e-9) r
		ORDER BY day COLLATE "C", project COLLATE "C", model COLLATE "C", provider COLLATE "C"`, since)
	if err != nil {
		return nil, errs.Errorf("spending: %w", err)
	}
	defer rows.Close()
	out := []core.Spending{}
	for rows.Next() {
		var s core.Spending
		if err := rows.Scan(&s.Day, &s.Project, &s.Model, &s.Provider, &s.InputTokens, &s.OutputTokens, &s.CacheReadTokens, &s.CacheWriteTokens, &s.CostUSD, &s.UnpricedTokens); err != nil {
			return nil, errs.Errorf("spending: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListConversationSpending implements SpendingStore.
func (p *Postgres) ListConversationSpending(ctx context.Context, since, project string, limit int) ([]core.Spending, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT session, max(project), sum(input)::bigint, sum(output)::bigint, sum(cache_read)::bigint,
			sum(cache_write)::bigint, sum(usd), sum(unpriced)::bigint
		FROM spending_sessions WHERE day >= $1 AND ($2::text = '' OR project = $2) GROUP BY session
		ORDER BY sum(usd) DESC, sum(input + output + cache_read + cache_write) DESC, session COLLATE "C" LIMIT $3`, since, project, limit)
	if err != nil {
		return nil, errs.Errorf("spending: %w", err)
	}
	defer rows.Close()
	out := []core.Spending{}
	for rows.Next() {
		var s core.Spending
		if err := rows.Scan(&s.Session, &s.Project, &s.InputTokens, &s.OutputTokens, &s.CacheReadTokens, &s.CacheWriteTokens, &s.CostUSD, &s.UnpricedTokens); err != nil {
			return nil, errs.Errorf("spending: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
