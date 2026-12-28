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

// slowServer answers once open is closed.
func slowServer(t *testing.T, open <-chan struct{}) string {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		select {
		case <-open:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"one"}]}}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...))
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// A server that does not answer holds up the first prompt for a while and the
// next ones not at all; when it is there its tools are (card #471).
func TestSoonDoesNotWaitForALateServer(t *testing.T) {
	t.Parallel()
	at, open := make(chan struct{}), make(chan struct{})
	close(at)
	entries := []Entry{
		{Name: "quick", Config: ServerConfig{URL: slowServer(t, at)}},
		{Name: "late", Config: ServerConfig{URL: slowServer(t, open)}},
	}
	m := &Manager{Timeout: time.Hour}
	defer m.Close()
	if _, st := m.Tools(t.Context(), entries[:1], ""); st[0].State != StateConnected {
		t.Fatal(st[0].Error)
	}
	// The second time with all the patience in the world: it is not asked for.
	var arrived func() bool
	for i, wait := range []time.Duration{time.Millisecond, time.Hour} {
		var tools []BoundTool
		var st []Status
		tools, st, arrived = m.Soon(t.Context(), entries, "", wait)
		if len(tools) != 1 || st[0].State != StateConnected || st[1].State != StateStarting || arrived == nil || arrived() {
			t.Fatalf("call %d: %d tools, %s and %s", i, len(tools), st[0].State, st[1].State)
		}
	}
	close(open)
	for deadline := time.Now().Add(time.Minute); !arrived(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it never arrives")
		}
	}
	tools, st, arrived := m.Soon(t.Context(), entries, "", time.Hour)
	if len(tools) != 2 || st[1].State != StateConnected || arrived != nil {
		t.Errorf("then: %d tools, %s", len(tools), st[1].State)
	}
}

// The time it took before the prompt counts: whoever types for a minute does
// not wait then.
func TestSoonCountsFromTheStart(t *testing.T) {
	t.Parallel()
	entries := []Entry{{Name: "late", Config: ServerConfig{URL: slowServer(t, nil)}}}
	m := &Manager{Timeout: time.Hour}
	defer m.Close()
	go m.Tools(t.Context(), entries, "") // /mcp at the start of the terminal
	cfg, _ := entries[0].Config.Expanded(m.lookup)
	key := entries[0].key(cfg, "")
	c := func() *conn {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.conns[key]
	}
	for c() == nil || c().began.Load() == nil {
		time.Sleep(time.Millisecond)
	}
	then := time.Now().Add(-time.Hour)
	c().began.Store(&then)
	if _, st, _ := m.Soon(t.Context(), entries, "", time.Hour); st[0].State != StateStarting {
		t.Error(st[0].State)
	}
}

// Nothing waits for a server that is still starting: not the end of the
// program, not that of the agent it was for, not /mcp's Reconnect.
func TestAServerThatIsStartingCanBeLeft(t *testing.T) {
	t.Parallel()
	e := []Entry{{Name: "late", Holder: "a", Config: ServerConfig{URL: slowServer(t, nil)}}}
	mine := []Entry{{Name: "late", Config: e[0].Config}}
	m := &Manager{Timeout: time.Hour}
	for _, entries := range [][]Entry{e, mine} {
		if _, st, _ := m.Soon(t.Context(), entries, "", 0); st[0].State != StateStarting {
			t.Fatal(st[0].State)
		}
	}
	m.Leave("a")
	m.Reconnect(mine, "late", "")
	if _, st, _ := m.Soon(t.Context(), mine, "", 0); st[0].State != StateStarting {
		t.Fatal(st[0].State)
	}
	_ = m.Close()
	if _, st := m.Tools(t.Context(), mine, ""); st[0].State != StateFailed {
		t.Errorf("after the end: %s", st[0].State)
	}
}

// connOf is the entry's connection once somebody has asked for it.
func connOf(m *Manager, e *Entry) *conn {
	cfg, _ := e.Config.Expanded(m.lookup)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conns[e.key(cfg, "")]
}

// A server that is there and hangs when its changed list is read again holds
// up no prompt either, nor the end of the program.
func TestSoonDoesNotWaitForAListReadAgain(t *testing.T) {
	t.Parallel()
	at := make(chan struct{})
	var hangs atomic.Pointer[chan struct{}]
	hangs.Store(&at)
	close(at)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ ID json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		select {
		case <-*hangs.Load():
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"one"}]}}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...))
	}))
	t.Cleanup(ts.Close)
	entries := []Entry{{Name: "there", Config: ServerConfig{URL: ts.URL}}}
	m := &Manager{Timeout: time.Hour}
	if _, st := m.Tools(t.Context(), entries, ""); st[0].State != StateConnected {
		t.Fatal(st[0].Error)
	}
	open := make(chan struct{})
	hangs.Store(&open)
	connOf(m, &entries[0]).client.changed.Store(true)
	start := time.Now()
	_, st, arrived := m.Soon(t.Context(), entries, "", 50*time.Millisecond)
	if took := time.Since(start); st[0].State != StateStarting || arrived == nil || took > 20*time.Second {
		t.Fatalf("%s after %v", st[0].State, took)
	}
	start = time.Now()
	_ = m.Close()
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the end took %v", took)
	}
}

// A call that needs the connection while the server is starting ends with its
// turn, and one that is interrupted while it connects does not make the server
// a failed one.
func TestACallThatWaitsForTheServerCanBeStopped(t *testing.T) {
	t.Parallel()
	open := make(chan struct{})
	entries := []Entry{{Name: "late", Config: ServerConfig{URL: slowServer(t, open)}}}
	m := &Manager{Timeout: time.Hour}
	defer m.Close()
	stopped := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := m.callNew(ctx, &entries[0], "", "one", nil); done <- err }()
		select {
		case err := <-done:
			return err
		case <-time.After(20 * time.Second):
			t.Fatal("it cannot be stopped")
			return nil
		}
	}
	if stopped() == nil { // it connects itself
		t.Fatal("no error")
	}
	if c := connOf(m, &entries[0]); c == nil || c.err != nil {
		t.Errorf("the interruption counts as a failure: %v", c)
	}
	if _, st, _ := m.Soon(t.Context(), entries, "", 0); st[0].State != StateStarting {
		t.Fatal(st[0].State)
	}
	if stopped() == nil { // another connects
		t.Fatal("no error")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := m.again(ctx, &entries[0], "", &Tool{Name: "one"}, nil, nil, unsentError{errOver}); err == nil || time.Since(start) > 20*time.Second {
		t.Errorf("a call that is sent again: %v after %v", err, time.Since(start))
	}
	close(open)
	if _, err := m.callNew(t.Context(), &entries[0], "", "one", nil); err != nil {
		t.Errorf("once it is there: %v", err)
	}
}

func TestPatience(t *testing.T) {
	m := &Manager{}
	if d := m.Patience(true); d != 5*time.Second {
		t.Error(d)
	}
	if d := m.Patience(false); d <= 30*time.Second {
		t.Error(d)
	}
	for _, v := range []string{"7000", "7_000", "7e3"} { // read as the other times are
		t.Setenv("MCP_CONNECT_TIMEOUT_MS", v)
		if d := m.Patience(true); d != 7*time.Second {
			t.Error(v, d)
		}
	}
}
