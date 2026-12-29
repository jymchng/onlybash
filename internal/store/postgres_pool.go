package store

import (
	"database/sql"
	"log/slog"
	"os"
	"strconv"
	"time"
)

// dbConnections is how many connections a server opens to PostgreSQL at most.
// The database is seldom what they wait for: a statement keeps its connection
// until the server gets the processor again, and with four of them hundreds of
// turns at once waited longer for a free one than leases and requests may take
// (card #500). PostgreSQL allows 100 in all by default, for every server.
const dbConnections = 16

func setPool(db *sql.DB) {
	n := dbConnections
	if v := os.Getenv("ONLYBASH_DB_CONNECTIONS"); v != "" {
		if set, err := strconv.Atoi(v); err == nil && set > 0 {
			n = set
		} else {
			slog.Warn("ONLYBASH_DB_CONNECTIONS is not a number above 0", "value", v, "used", n)
		}
	}
	db.SetMaxOpenConns(n)
	db.SetMaxIdleConns(n)
	db.SetConnMaxIdleTime(time.Minute) // a quiet server does not keep them
	db.SetConnMaxLifetime(30 * time.Minute)
}
