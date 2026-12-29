package store

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/lib/pq"
)

// dbConnections is how many connections a server opens to PostgreSQL at most.
// The database is seldom what they wait for: a statement keeps its connection
// for the way there and back, and until the server gets the processor again
// (card #500). PostgreSQL allows 100 in all by default, for every server.
const dbConnections = 16

// Some of them do one thing only, so that no number of turns, and of clients
// that look on, keeps it waiting (card #514): database/sql gives a free
// connection to any of those that wait, not to the first.
const (
	urgentConnections = 2 // renewing leases, and what Urgent marks: stops
	eventConnections  = 2 // storing events, which every turn waits for
	// shareBelow is from how many on they are kept apart.
	shareBelow = 8
)

type urgentKey struct{}

// Urgent marks a context whose calls do not wait behind the turns' own. It is
// for the few that must not: what every turn does would only wait there.
func Urgent(ctx context.Context) context.Context {
	return context.WithValue(ctx, urgentKey{}, true)
}

// openPools connects to dsn. Every statement goes to the database together
// with its arguments: prepared first, it goes there and back twice.
func openPools(dsn string) (*Postgres, error) {
	cfg, err := pq.NewConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.BinaryParameters = true // a []byte would be sent as binary: see jsonText
	n, recent := connectionLimit(), newRecentWrites()
	pool := func(n int) (*sql.DB, error) {
		c, err := pq.NewConnectorConfig(cfg)
		if err != nil {
			return nil, err
		}
		c.Dialer(silentDialer{})
		db := sql.OpenDB(connector{c, recent})
		db.SetMaxOpenConns(n)
		db.SetMaxIdleConns(n)
		db.SetConnMaxIdleTime(time.Minute) // a quiet server does not keep them
		db.SetConnMaxLifetime(30 * time.Minute)
		return db, nil
	}
	p := &Postgres{recent: recent}
	if n < shareBelow {
		p.db, err = pool(n)
		return p, err
	}
	if p.db, err = pool(n - urgentConnections - eventConnections); err != nil {
		return nil, err
	}
	if p.urgent, err = pool(urgentConnections); err != nil {
		return nil, err
	}
	p.appends, err = pool(eventConnections)
	return p, err
}

func connectionLimit() int {
	v := os.Getenv("ONLYBASH_DB_CONNECTIONS")
	if v == "" {
		return dbConnections
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		slog.Warn("ONLYBASH_DB_CONNECTIONS is not a number above 0", "value", v, "used", dbConnections)
		return dbConnections
	}
	return n
}

// on is where a call's statement goes.
func (p *Postgres) on(ctx context.Context) *sql.DB {
	if p.urgent != nil && ctx.Value(urgentKey{}) != nil {
		return p.urgent
	}
	return p.db
}

func (p *Postgres) appendsOn() *sql.DB {
	if p.appends != nil {
		return p.appends
	}
	return p.db
}

func (p *Postgres) pools() []*sql.DB {
	all := []*sql.DB{p.db}
	for _, db := range []*sql.DB{p.urgent, p.appends} {
		if db != nil {
			all = append(all, db)
		}
	}
	return all
}

// PoolStats says how the connections are used, all together.
func (p *Postgres) PoolStats() (all sql.DBStats) {
	for _, db := range p.pools() {
		s := db.Stats()
		all.MaxOpenConnections += s.MaxOpenConnections
		all.OpenConnections += s.OpenConnections
		all.InUse += s.InUse
		all.Idle += s.Idle
		all.WaitCount += s.WaitCount
		all.WaitDuration += s.WaitDuration
	}
	return all
}
