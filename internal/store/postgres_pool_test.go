package store

import (
	"database/sql"
	"testing"
)

func TestPoolSize(t *testing.T) {
	for v, want := range map[string]int{"": dbConnections, "3": 3, "0": dbConnections, "many": dbConnections} {
		t.Setenv("ONLYBASH_DB_CONNECTIONS", v)
		db, err := sql.Open("postgres", "postgres://nobody@127.0.0.1:1/none")
		if err != nil {
			t.Fatal(err)
		}
		setPool(db)
		if got := db.Stats().MaxOpenConnections; got != want {
			t.Errorf("%q: %d connections, want %d", v, got, want)
		}
		_ = db.Close()
	}
}
