package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A call whose credentials are refused does not end the others that are under
// way over the same connection.
func TestRefusedCallLeavesTheOthers(t *testing.T) {
	ended, begun, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			once.Do(func() { close(ended) })
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "no stream", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"tools":[{"name":"slow"},{"name":"refused"}]}`
		switch {
		case req.Method == "tools/call" && strings.Contains(string(req.Params), `"refused"`):
			http.Error(w, "no", http.StatusUnauthorized)
			return
		case req.Method == "tools/call":
			close(begun)
			select {
			case <-ended:
				http.Error(w, "the session is over", http.StatusNotFound)
				return
			case <-finish:
			}
			result = `{"content":[{"type":"text","text":"done"}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "s1")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	t.Cleanup(ts.Close)
	m := &Manager{}
	t.Cleanup(func() { _ = m.Close() })
	tools, st := m.Tools(t.Context(), []Entry{{Name: "a", Config: ServerConfig{URL: ts.URL}}}, "")
	if len(tools) != 2 {
		t.Fatal(st[0].Error)
	}
	byName := map[string]BoundTool{}
	for _, b := range tools {
		byName[b.Tool.Name] = b
	}
	slow, refused := byName["slow"], byName["refused"]
	answer := make(chan error, 1)
	go func() {
		_, err := slow.Call(t.Context(), json.RawMessage(`{}`))
		answer <- err
	}()
	<-begun
	if _, err := refused.Call(t.Context(), json.RawMessage(`{}`)); err == nil {
		t.Error("the other call worked")
	}
	select {
	case <-ended:
		t.Error("the session was ended with a call under way")
	case <-time.After(200 * time.Millisecond):
	}
	close(finish)
	if err := <-answer; err != nil {
		t.Errorf("the slow call: %v", err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the old session was never ended")
	}
}
