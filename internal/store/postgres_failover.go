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
// What a server wrote that stopped as well is lost, and a record that another
// server deleted in that minute may come back. Synchronous replication
// (docs/DEPLOYMENT.md) loses nothing.

const (
	recentFor  = time.Minute
	recentMost = 32 << 20 // bytes
	// recentPasses: two changes of one record may be remembered in the other order.
	recentPasses = 4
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
}

// recentWrites is what this process wrote last, over all its connections.
type recentWrites struct {
	turn    chan struct{} // one at a time; also while the writes are repeated: nobody else gets a connection
	known   string        // the database; "": not known
	logMu   sync.Mutex
	log     []written
	bytes   int
	dropped time.Time // the newest that had no room
}

func newRecentWrites() *recentWrites {
	return &recentWrites{turn: make(chan struct{}, 1)}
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
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	pc, ok := conn.(pqConn)
	if !ok {
		return conn, nil
	}
	if err := c.recent.meet(ctx, pc); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &recentConn{pqConn: pc, recent: c.recent}, nil
}

// meet asks a new connection which database it leads to.
func (r *recentWrites) meet(ctx context.Context, c pqConn) error {
	id, err := oneText(ctx, c, whichDatabase)
	if err != nil {
		if away(err) || ctx.Err() != nil {
			return err
		}
		slog.Debug("the database does not say which one it is", "err", err)
		return nil // not PostgreSQL itself: as before
	}
	if id == "" {
		return &pq.Error{Severity: "ERROR", Code: "25006", Message: "this database is a copy that has not taken over yet"}
	}
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if r.known != "" && r.known != id {
		// Not cut off by a caller that waits for less: the next would begin again.
		rctx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		err := r.repeat(rctx, c)
		done()
		if err != nil {
			return err
		}
	}
	r.known = id
	return nil
}

func oneText(ctx context.Context, c pqConn, q string) (string, error) {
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

// repeat writes what the database lacks. Hold turn.
func (r *recentWrites) repeat(ctx context.Context, c pqConn) error {
	r.logMu.Lock()
	log, dropped := append([]written(nil), r.log...), r.dropped
	r.logMu.Unlock()
	missing := 0
	for pass := range recentPasses {
		changed := 0
		for _, w := range log {
			did, err := w.again(ctx, c)
			if err != nil {
				return err
			}
			if did {
				changed++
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
	return nil
}

// again reports whether the database lacked any of it.
func (w written) again(ctx context.Context, c pqConn) (did bool, err error) {
	var tx driver.Tx
	if len(w.parts) > 1 {
		if tx, err = c.BeginTx(ctx, driver.TxOptions{}); err != nil {
			return false, err
		}
	}
	for _, p := range w.parts {
		res, err := c.ExecContext(ctx, p.q, p.args)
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
	res, err := c.pqConn.ExecContext(ctx, q, args)
	if err != nil || !changes(q) {
		return res, err
	}
	if n, nerr := res.RowsAffected(); nerr == nil && n > 0 {
		s := statement{q, append([]driver.NamedValue(nil), args...)}
		if c.tx != nil {
			c.tx.parts = append(c.tx.parts, s)
		} else {
			c.recent.add(s)
		}
	}
	return res, nil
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
	parts []statement
}

func (c *recentConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.pqConn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	c.tx = &recentTx{Tx: tx, conn: c}
	return c.tx, nil
}

func (t *recentTx) Commit() error {
	t.conn.tx = nil
	err := t.Tx.Commit()
	if err == nil {
		t.conn.recent.add(t.parts...)
	}
	return err
}

func (t *recentTx) Rollback() error {
	t.conn.tx = nil
	return t.Tx.Rollback()
}
