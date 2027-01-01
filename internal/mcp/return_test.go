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

// A lost connection to a remote server is made again in the background. For
// the first five tries the server is starting, then it is failed and still
// tried, unless the failure is not one that passes.
func TestLostServerComesBack(t *testing.T) {
	quickWaits(t)
	was, most := returnWait, maxReturnWait
	t.Cleanup(func() { returnWait, maxReturnWait = was, most })
	var up atomic.Bool
	var status atomic.Int32
	status.Store(http.StatusBadGateway)
	var asked atomic.Int32 // while it was down
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !up.Load() {
			if r.Method == http.MethodPost { // a GET is the stream of the lost connection, which it had just begun to open
				asked.Add(1)
			}
			http.Error(w, "down", int(status.Load()))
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
	t.Run("back after five tries", func(t *testing.T) {
		maxReturnWait = 200 * time.Millisecond
		m := lose(t, time.Millisecond)
		var st []Status
		eventually(t, "it counts as failed", func() bool {
			var arrived func() bool
			_, st, arrived = m.Soon(t.Context(), entries, "", time.Hour)
			return st[0].State == StateFailed && arrived == nil
		})
		if !st[0].Retrying {
			t.Error("nothing says that it is tried again")
		}
		up.Store(true)
		eventually(t, "it comes back without any use", func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.back) == 0
		})
		if _, st := m.Tools(t.Context(), entries, ""); st[0].State != StateConnected || st[0].Retrying {
			t.Errorf("%+v", st[0])
		}
	})
	t.Run("turned off after five tries", func(t *testing.T) {
		maxReturnWait = 20 * time.Millisecond
		m := lose(t, time.Millisecond)
		eventually(t, "it is retried", func() bool {
			_, st := m.Tools(t.Context(), entries, "")
			return st[0].Retrying
		})
		off := []Entry{entries[0]}
		off[0].Config.Disabled = true
		m.Tools(t.Context(), off, "")
		eventually(t, "it is asked no more", func() bool { // a try may have been under way
			before := asked.Load()
			time.Sleep(200 * time.Millisecond) // ten tries
			return asked.Load() == before
		})
	})
	t.Run("not back", func(t *testing.T) {
		status.Store(http.StatusNotFound) // no failure that passes
		defer status.Store(http.StatusBadGateway)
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
		m := lose(t, time.Hour) // so no try is under way
		m.mu.Lock()
		var b *comeback
		for _, b = range m.back {
		}
		m.mu.Unlock()
		before := asked.Load()
		off := []Entry{entries[0]}
		off[0].Config.Disabled = true
		m.Tools(t.Context(), off, "")
		eventually(t, "the tries end", func() bool {
			select {
			case <-b.done:
				return true
			default:
				return false
			}
		})
		if n := asked.Load() - before; n != 0 {
			t.Errorf("asked %d times", n)
		}
	})
}
