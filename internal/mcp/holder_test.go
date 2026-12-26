package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A connection with holders ends with the last of them, and no entry without
// one shares it.
func TestLeave(t *testing.T) {
	var connects atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "server/discover" {
			connects.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...))
	}))
	defer ts.Close()
	m := &Manager{}
	defer m.Close()
	for i, step := range []struct {
		holder, leave string
		connects      int32
	}{
		{"a", "", 1}, {"b", "", 1}, {"", "", 2}, {"b", "a", 2}, {"b", "a", 2}, {"c", "b", 3}, {"", "c", 3},
	} {
		if step.leave != "" {
			m.Leave(step.leave)
		}
		if _, st := m.Tools(t.Context(), []Entry{{Name: "s", Holder: step.holder, Config: ServerConfig{URL: ts.URL}}}, ""); st[0].State != StateConnected || connects.Load() != step.connects {
			t.Errorf("step %d: %s after %d connections", i, st[0].State, connects.Load())
		}
	}
	if _, st := m.Tools(t.Context(), []Entry{{Name: "agent:a:s", Agent: "a", Config: ServerConfig{URL: ts.URL}}}, ""); st[0].State != StateIdle || connects.Load() != 3 {
		t.Errorf("%+v", st)
	}
}
