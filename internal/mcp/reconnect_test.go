package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestReconnect(t *testing.T) {
	var up atomic.Bool
	quickWaits(t)
	var connects atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "server/discover" { // asked first of all
			connects.Add(1)
		}
		if !up.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...))
	}))
	defer ts.Close()
	m := &Manager{}
	defer m.Close()
	list := []Entry{{Name: "a", Config: ServerConfig{URL: ts.URL}}}
	for i, step := range []struct {
		do       string
		up       bool
		connects int32
		state    string
	}{
		{"", false, 4, StateFailed}, // three more tries
		{"", true, 4, StateFailed},  // left alone for a while
		{"b", true, 4, StateFailed},
		{"all", true, 5, StateConnected},
		{"all", true, 5, StateConnected}, // it works: not touched
		{"a", true, 6, StateConnected},
		{"off", true, 6, StateDisabled},
		{"", true, 7, StateConnected}, // off had closed it
	} {
		up.Store(step.up)
		list[0].Config.Disabled = step.do == "off"
		if step.do != "" && step.do != "off" {
			m.Reconnect(list, step.do, "")
		}
		if _, st := m.Tools(context.Background(), list, ""); st[0].State != step.state || connects.Load() != step.connects {
			t.Errorf("step %d: %s after %d connections (%s)", i, st[0].State, connects.Load(), st[0].Error)
		}
	}
}
