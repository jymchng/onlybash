package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
)

// A copy that takes over from the first database may lack its last seconds: tasks,
// events and answers that a server was told are stored (card #530). So each server
// remembers what it wrote in the last minute. A new connection says which database
// it leads to; when that is another one, what is missing is written again before
// anything else is asked. Every statement carries what it expects (a version, a
// number, a new id), so one that the copy has already, or that another server has
// gone past, changes nothing.
//
// Several servers do this, each by itself. A change that one of them made to what
// another had written finds nothing to change until that one has been here too: it
// is tried again for a while (late), and so is a deletion.
//
// What a server wrote that stopped as well is lost. Synchronous replication
// (docs/DEPLOYMENT.md) loses nothing.

const (
	recentFor  = time.Minute
	recentMost = 32 << 20 // bytes
	// recentPasses: two changes of one record may be remembered in the other order.
	recentPasses = 4
	// lateFor is how long after a takeover changes wait for those of other servers,
	// which may see the new database later. They try soon at first: until then an
	// older state counts.
	lateFor   = 2 * time.Minute
	lateFirst = 250 * time.Millisecond
	lateMost  = 3 * time.Second
	// clocksDiffer is how much the clocks of servers may. A takeover lasts longer.
	clocksDiffer = 3 * time.Second
	// whichDatabase is the database and its timeline, a new one for each copy that
	// took over; empty for a copy that is still one.
	whichDatabase = `SELECT CASE WHEN pg_is_in_recovery() THEN '' ELSE
		(SELECT oid::text FROM pg_database WHERE datname = current_database()) || '/' || substr(pg_walfile_name(pg_current_wal_lsn()), 1, 8) END`
)

type written struct {
	at    time.Time
	size  int
	parts []statement // of one transaction
}

type statement struct {
	q    string
	args []driver.NamedValue
	once bool // not to be tried late: it may be right again by accident
}

// recentWrites is what this process wrote last, over all its connections.
type recentWrites struct {
	turn    chan struct{} // one at a time; also while the writes are repeated: nobody else gets a connection
	known   string        // the database; "": not known
	logMu   sync.Mutex
	log     []written
	bytes   int
	dropped time.Time // the newest that had no room
	ctx     context.Context
	close   context.CancelFunc
	leaving context.Context // the server stops
	leave   context.CancelFunc
}

func newRecentWrites() *recentWrites {
	r := &recentWrites{turn: make(chan struct{}, 1)}
	r.ctx, r.close = context.WithCancel(context.Background())
	r.leaving, r.leave = context.WithCancel(context.Background())
	return r
}

// add remembers statements that were carried out.
func (r *recentWrites) add(parts ...statement) {
	if len(parts) == 0 {
		return
	}
	w := written{at: time.Now(), parts: parts}
	for _, p := range parts {
		w.size += 100 + len(p.q)
		for _, a := range p.args {
			switch v := a.Value.(type) {
			case string:
				w.size += len(v)
			case []byte:
				w.size += len(v)
			}
		}
	}
	r.logMu.Lock()
	defer r.logMu.Unlock()
	r.log = append(r.log, w)
	r.bytes += w.size
	n := 0
	for ; n < len(r.log) && (r.bytes > recentMost || w.at.Sub(r.log[n].at) > recentFor); n++ {
		if w.at.Sub(r.log[n].at) <= recentFor {
			r.dropped = r.log[n].at
		}
		r.bytes -= r.log[n].size
		r.log[n] = written{}
	}
	r.log = r.log[n:]
}

// connector opens connections that remember what was written over them.
type connector struct {
	driver.Connector
	recent *recentWrites
}

// pqConn is what a connection of lib/pq can do.
type pqConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	driver.NamedValueChecker
}

type recentConn struct {
	pqConn
	recent *recentWrites
	tx     *recentTx // the one that is open
	line   *silentLine
	stop   func() // for the call before
}

// call is for the start of each call that waits for the database.
func (c *recentConn) call(ctx context.Context) {
	if c.line == nil {
		return
	}
	if c.stop != nil {
		c.stop()
	}
	c.stop = c.line.during(ctx, c.recent.leaving)
}

func (c *recentConn) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.pqConn.Close()
}

func (c *recentConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.call(ctx)
	return c.pqConn.QueryContext(ctx, q, args)
}

func (c *recentConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	c.call(ctx)
	return c.pqConn.PrepareContext(ctx, q)
}

func (c *recentConn) Ping(ctx context.Context) error {
	c.call(ctx)
	return c.pqConn.Ping(ctx)
}

// open is a new connection. The line is given up when ctx ends before it is there.
func (c connector) open(ctx context.Context) (driver.Conn, *lineOf, error) {
	ctx, done := context.WithTimeout(ctx, silentConnect)
	defer done()
	defer context.AfterFunc(c.recent.leaving, func() { time.AfterFunc(silentLeaving, done) })()
	o := &lineOf{}
	defer context.AfterFunc(ctx, o.giveUp)()
	conn, err := c.Connector.Connect(context.WithValue(ctx, lineOfKey{}, o))
	return conn, o, err
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, o, err := c.open(ctx)
	if err != nil {
		return nil, err
	}
	pc, ok := conn.(pqConn)
	if !ok {
		return conn, nil
	}
	rc := &recentConn{pqConn: pc, recent: c.recent, line: o.line}
	late, err := c.recent.meet(ctx, rc)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if len(late) > 0 {
		go c.tryLate(late)
	}
	return rc, nil
}

// meet asks a new connection which database it leads to. late is what to try again
// when that is a new one.
func (r *recentWrites) meet(ctx context.Context, c *recentConn) (late []written, err error) {
	qctx, done := context.WithTimeout(ctx, silentConnect)
	id, err := oneText(qctx, c, whichDatabase)
	done()
	if err != nil {
		if away(err) || ctx.Err() != nil {
			return nil, err
		}
		slog.Debug("the database does not say which one it is", "err", err)
		return nil, nil // not PostgreSQL itself: as before
	}
	if id == "" {
		return nil, &pq.Error{Severity: "ERROR", Code: "25006", Message: "this database is a copy that has not taken over yet"}
	}
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if r.known != "" && r.known != id {
		// Not cut off by a caller that waits for less: the next would begin again.
		rctx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		late, err = r.repeat(rctx, c)
		done()
		if err != nil {
			return nil, err
		}
	}
	r.known = id
	return late, nil
}

func oneText(ctx context.Context, c *recentConn, q string) (string, error) {
	rows, err := c.QueryContext(ctx, q, nil)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	row := make([]driver.Value, 1)
	if err := rows.Next(row); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return "", err
	}
	switch v := row[0].(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	}
	return "", errors.New("no text")
}

// repeat writes what the database lacks. late are the changes that found nothing to
// change. Hold turn.
func (r *recentWrites) repeat(ctx context.Context, c *recentConn) (late []written, err error) {
	r.logMu.Lock()
	log, dropped := append([]written(nil), r.log...), r.dropped
	r.logMu.Unlock()
	missing, done := 0, make([]bool, len(log))
	for pass := range recentPasses {
		changed := 0
		for i, w := range log {
			did, err := w.again(ctx, c)
			if err != nil {
				return nil, err
			}
			if did {
				changed++
				done[i] = true
			}
		}
		if pass == 0 {
			missing = changed
		}
		if changed == 0 {
			break
		}
	}
	slog.Warn("another database has taken over; what it lacked of the last writes of this server was written again", "written", missing, "looked at", len(log))
	if len(log) > 0 && dropped.After(log[len(log)-1].at.Add(-recentFor)) {
		slog.Error("there was more in the last minute than is remembered: some of it may be lost", "up to", dropped)
	}
	for i, w := range log {
		if !done[i] && w.late() {
			late = append(late, w)
		}
	}
	return late, nil
}

// late reports whether w can only be right after what another server has yet to
// write again: it changes or deletes one version of a record.
func (w written) late() bool {
	for _, p := range w.parts {
		if p.once || strings.Contains(p.q, "lease_owner=NULL") || strings.HasPrefix(p.q, "INSERT ") || strings.HasPrefix(p.q, "WITH ") {
			return false
		}
	}
	return true
}

// tryLate tries changes again until they found what they change, or it is too late.
// Each is carried out once at most.
func (c connector) tryLate(late []written) {
	ctx, stop := context.WithTimeout(c.recent.ctx, lateFor)
	defer stop()
	written := 0
	for wait := lateFirst; len(late) > 0; wait = min(wait*2, lateMost) {
		select {
		case <-ctx.Done():
			late = nil
			continue
		case <-time.After(wait):
		}
		left, err := c.oneLateRound(ctx, late)
		written += len(late) - len(left)
		late = left
		if err != nil {
			slog.Debug("writes that wait for those of other servers", "left", len(late), "err", err)
		}
	}
	if written > 0 {
		slog.Warn("changes to what other servers wrote were written again after theirs", "written", written)
	}
}

func (c connector) oneLateRound(ctx context.Context, late []written) (left []written, err error) {
	conn, o, err := c.open(ctx)
	if err != nil {
		return late, err
	}
	pc, ok := conn.(pqConn)
	if !ok {
		return nil, conn.Close()
	}
	rc := &recentConn{pqConn: pc, recent: c.recent, line: o.line}
	defer rc.Close()
	for i := 0; i < len(late); i++ {
		did, err := late[i].again(ctx, rc)
		if err != nil {
			return append(left, late[i:]...), err
		}
		if !did {
			left = append(left, late[i])
		}
	}
	return left, nil
}

// notNewer has a repeated change leave alone what was changed after it. The version
// does not tell: when the server that wrote version 2 is gone, somebody makes
// another version 2 of the record that the copy has.
func (w written) notNewer(q string) string {
	for table, when := range map[string]string{
		"UPDATE sessions ":      "updated_at",
		"UPDATE tasks ":         "(data->>'finished_at')::timestamptz",
		"UPDATE workflow_runs ": "(data->>'updated_at')::timestamptz",
	} {
		if strings.HasPrefix(q, table) {
			return q + " AND COALESCE(" + when + ", '-infinity') <= '" + w.at.Add(clocksDiffer).UTC().Format(time.RFC3339Nano) + "'::timestamptz"
		}
	}
	return q
}

// again reports whether the database lacked any of it.
func (w written) again(ctx context.Context, c *recentConn) (did bool, err error) {
	c.call(ctx)
	var tx driver.Tx
	if len(w.parts) > 1 {
		if tx, err = c.pqConn.BeginTx(ctx, driver.TxOptions{}); err != nil {
			return false, err
		}
	}
	for _, p := range w.parts {
		res, err := c.pqConn.ExecContext(ctx, w.notNewer(p.q), p.args)
		if err != nil {
			if tx != nil {
				_ = tx.Rollback()
			}
			if away(err) || ctx.Err() != nil {
				return false, err
			}
			return false, nil // it is there, or another server's is
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			did = true
		}
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			if away(err) || ctx.Err() != nil {
				return false, err
			}
			return false, nil
		}
	}
	return did, nil
}

func (c *recentConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.call(ctx)
	res, err := c.pqConn.ExecContext(ctx, q, args)
	if err != nil || !changes(q) || strings.Contains(q, eventInsert) { // AppendEvents remembers them
		return res, err
	}
	if n, nerr := res.RowsAffected(); nerr == nil && n > 0 {
		s := statement{q: q, args: append([]driver.NamedValue(nil), args...)}
		if c.tx != nil {
			c.tx.parts = append(c.tx.parts, s)
		} else {
			c.recent.add(s)
		}
	}
	return res, nil
}

// eventInsert begins what stores events. With other events there meanwhile it would
// find its guess of their last number wrong, so it is remembered in another
// form.
const eventInsert = "INSERT INTO events ("

func (r *recentWrites) events(b *eventBatch) {
	if r == nil {
		return
	}
	values, args := b.values, b.args
	if args == nil {
		var err error
		if values, args, err = b.rowsAsStored(); err != nil {
			return
		}
	}
	s := statement{q: eventInsert + "id, task_id, seq, at, data) VALUES " + values + " ON CONFLICT DO NOTHING"}
	for i, a := range args {
		s.args = append(s.args, driver.NamedValue{Ordinal: i + 1, Value: a})
	}
	r.add(s)
}

func changes(q string) bool {
	q = strings.TrimSpace(q)
	for _, verb := range []string{"INSERT ", "UPDATE ", "DELETE ", "WITH "} {
		if strings.HasPrefix(q, verb) {
			return true
		}
	}
	return false
}

// recentTx remembers what was written once it is committed.
type recentTx struct {
	driver.Tx
	conn  *recentConn
	ctx   context.Context
	parts []statement
}

func (c *recentConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.call(ctx)
	tx, err := c.pqConn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	c.tx = &recentTx{Tx: tx, conn: c, ctx: ctx}
	return c.tx, nil
}

func (t *recentTx) Commit() error {
	t.conn.tx = nil
	t.conn.call(t.ctx)
	err := t.Tx.Commit()
	if err == nil {
		t.conn.recent.add(t.parts...)
	}
	return err
}

func (t *recentTx) Rollback() error {
	t.conn.tx = nil
	t.conn.call(t.ctx)
	return t.Tx.Rollback()
}
