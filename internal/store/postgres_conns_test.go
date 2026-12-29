package store

import "testing"

// The connections of a server are never more than set, all pools together.
func TestPoolSize(t *testing.T) {
	for v, want := range map[string]int{"": dbConnections, "3": 3, "8": 8, "0": dbConnections, "many": dbConnections} {
		t.Setenv("ONLYBASH_DB_CONNECTIONS", v)
		p, err := openPools("postgres://nobody@127.0.0.1:1/none")
		if err != nil {
			t.Fatal(err)
		}
		if got := p.PoolStats().MaxOpenConnections; got != want {
			t.Errorf("%q: %d connections, want %d", v, got, want)
		}
		_ = p.Close()
	}
}
