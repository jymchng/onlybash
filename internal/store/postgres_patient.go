package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"time"
)

// A database that is away for a moment (it starts again, another one takes
// over, the network) must not end the turns that run: what they save and read
// is tried again until it is back (card #514), however long that takes: given up,
// they stayed RUNNING for ever (card #530). A request of a client gets its error at
// once, and the client asks again.

const (
	// patientSays is how often a turn that waits for the database says so in the log.
	patientSays = 5 * time.Minute
	// patientStatement is how long for one answer: a line that is dead says nothing.
	patientStatement = 20 * time.Second
	patientFirst     = 100 * time.Millisecond
	patientMost      = 2 * time.Second
	// patientLeaving is how long a server that stops still tries.
	patientLeaving = 2 * time.Second
)

type patientKey struct{}

// StopWaiting is for a server that stops: after a moment (patientLeaving) its
// Patient calls fail like all others when the database is away. What they would have saved is lost, and another server,
// or this one started again, ends their turns.
func (p *Postgres) StopWaiting() {
	if p.recent != nil {
		time.AfterFunc(patientLeaving, p.recent.leave)
	}
}

func (p *Postgres) leaving() context.Context {
	if p.recent == nil {
		return context.Background()
	}
	return p.recent.leaving
}

// Patient marks a context whose calls wait while the database is away, until the
// context ends.
func Patient(ctx context.Context) context.Context {
	return context.WithValue(ctx, patientKey{}, true)
}

// patiently calls f, again and again while the database is away when ctx is
// Patient. unsure tells f that an earlier try may have been carried out.
func (p *Postgres) patiently(ctx context.Context, f func(ctx context.Context, unsure bool) error) error {
	if ctx.Value(patientKey{}) == nil {
		return f(ctx, false)
	}
	var said time.Time
	leaving := p.leaving()
	for wait, unsure := patientFirst, false; ; wait = min(2*wait, patientMost) {
		tctx, cancel := context.WithTimeout(ctx, patientStatement)
		stop := context.AfterFunc(leaving, cancel)
		err := f(tctx, unsure)
		stop()
		cancel()
		if err == nil || !away(err) && !errors.Is(err, context.Canceled) || ctx.Err() != nil || leaving.Err() != nil {
			return err
		}
		if time.Since(said) > patientSays {
			said = time.Now()
			slog.Warn("the database does not answer; trying again", "err", err)
		}
		unsure = true
		select {
		case <-ctx.Done():
			return err
		case <-leaving.Done():
			return err
		case <-time.After(wait):
		}
	}
}

// statements is what *sql.DB and *sql.Conn both do.
type statements interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// once has f change something. When the connection breaks, *sql.DB by itself
// sends the statement again on another one, also when the first was carried
// out, and does not say so. A Patient call has to know: it tries again itself.
func (p *Postgres) once(ctx context.Context, db *sql.DB, f func(statements) error) error {
	if ctx.Value(patientKey{}) == nil {
		return f(db)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return f(conn)
}

// away reports that the database, not the statement, is the reason for err.
func away(err error) bool {
	var network net.Error
	var coded interface{ SQLState() string }
	switch {
	case errors.As(err, &coded):
		s := coded.SQLState()
		for _, class := range []string{
			"08",    // the connection
			"53",    // out of memory, disk or connections
			"57",    // it stops or starts, or the statement took too long
			"25006", // it is read-only: a copy that is not the first yet
			"40",    // a deadlock
		} {
			if strings.HasPrefix(s, class) {
				return true
			}
		}
		return false
	case errors.Is(err, driver.ErrBadConn), errors.Is(err, sql.ErrConnDone), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, net.ErrClosed), errors.As(err, &network):
		return true
	}
	return false
}

// exec runs one statement; unsure reports that an earlier try of it may have
// been carried out, so nothing left to change is no conflict yet.
func (p *Postgres) exec(ctx context.Context, q string, args ...any) (n int64, unsure bool, err error) {
	err = p.patiently(ctx, func(ctx context.Context, again bool) error {
		unsure = again
		return p.once(ctx, p.on(ctx), func(db statements) error {
			res, err := db.ExecContext(ctx, q, args...)
			if err == nil {
				n = rowsAffected(res)
			}
			return err
		})
	})
	return n, unsure, err
}

// row reads one row.
func (p *Postgres) row(ctx context.Context, q string, args []any, to ...any) error {
	return p.patiently(ctx, func(ctx context.Context, _ bool) error {
		return p.on(ctx).QueryRowContext(ctx, q, args...).Scan(to...)
	})
}

// has reports whether the table holds data as the record id.
func (p *Postgres) has(ctx context.Context, table, id, data string) bool {
	var same bool
	return p.row(ctx, `SELECT data = $2::jsonb FROM `+table+` WHERE id=$1`, []any{id, data}, &same) == nil && same
}

// jsonText encodes a record for a jsonb column.
func jsonText(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
