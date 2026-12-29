package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A lost connection to a remote server is made again in the background, five
// times at most; until then the server is starting, not failed.
func TestLostServerComesBack(t *testing.T) {
	quickWaits(t)
	was := returnWait
	t.Cleanup(func() { returnWait = was })
	var up atomic.Bool
	var asked atomic.Int32 // while it was down
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !up.Load() {
			asked.Add(1)
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"one"}]}}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...))
	}))
	t.Cleanup(ts.Close)
	entries := []Entry{{Name: "a", Config: ServerConfig{URL: ts.URL}}}
	lose := func(t *testing.T, wait time.Duration) *Manager {
		up.Store(true)
		returnWait = wait
		m := &Manager{}
		t.Cleanup(func() { _ = m.Close() })
		tools, st := m.Tools(t.Context(), entries, "")
		if len(tools) != 1 {
			t.Fatal(st[0].Error)
		}
		up.Store(false)
		ctx, end := context.WithCancel(t.Context())
		if _, err := tools[0].Call(ctx, json.RawMessage(`{}`)); err == nil {
			t.Fatal("the call worked")
		}
		end() // the turn is over
		return m
	}
	state := func(m *Manager) (string, func() bool) {
		_, st, arrived := m.Soon(t.Context(), entries, "", time.Hour)
		return st[0].State, arrived
	}
	t.Run("back", func(t *testing.T) {
		m := lose(t, 300*time.Millisecond)
		s, arrived := state(m)
		if s != StateStarting || arrived == nil {
			t.Fatalf("while it is tried: %s", s)
		}
		up.Store(true)
		eventually(t, "it comes back", arrived)
		if s, _ := state(m); s != StateConnected {
			t.Error(s)
		}
	})
	t.Run("not back", func(t *testing.T) {
		m := lose(t, time.Millisecond)
		eventually(t, "the tries end", func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.back) == 0
		})
		if s, _ := state(m); s != StateFailed {
			t.Error(s)
		}
	})
	t.Run("turned off", func(t *testing.T) {
		m := lose(t, 50*time.Millisecond)
		off := []Entry{entries[0]}
		off[0].Config.Disabled = true
		m.Tools(t.Context(), off, "")
		before := asked.Load()
		time.Sleep(200 * time.Millisecond)
		if n := asked.Load() - before; n != 0 {
			t.Errorf("asked %d times", n)
		}
	})
}
