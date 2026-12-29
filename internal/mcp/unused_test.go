package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A connection that ends while nobody uses it is made again at once, not with
// the next prompt.
func TestLostServerIsNoticedUnused(t *testing.T) {
	was := returnWait
	returnWait = 10 * time.Millisecond
	t.Cleanup(func() { returnWait = was })
	var streams atomic.Int32
	var mu sync.Mutex
	end := make(chan struct{}) // ends the streams that are open
	replies := make(chan string, 8)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusAccepted)
			if len(req.ID) > 0 {
				res, rerr := handle(req.Method, req.Params)
				b, _ := json.Marshal(message{JSONRPC: "2.0", ID: req.ID, Result: mustJSON(res), Error: rerr})
				replies <- string(b)
			}
			return
		}
		mu.Lock()
		over := end
		mu.Unlock()
		streams.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: endpoint\ndata: /messages\n\n")
		w.(http.Flusher).Flush()
		for {
			select {
			case b := <-replies:
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
				w.(http.Flusher).Flush()
			case <-over:
				return
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(ts.Close)
	m := &Manager{}
	t.Cleanup(func() { _ = m.Close() })
	entries := []Entry{{Name: "a", Config: ServerConfig{Type: "sse", URL: ts.URL}}}
	if _, st := m.Tools(t.Context(), entries, ""); st[0].State != StateConnected {
		t.Fatal(st[0].Error)
	}
	mu.Lock()
	close(end)
	end = make(chan struct{})
	mu.Unlock()
	eventually(t, "another stream", func() bool { return streams.Load() == 2 })
	eventually(t, "the tries end", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.back) == 0
	})
	// One that is closed here is not lost.
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := streams.Load(); n != 2 {
		t.Errorf("%d streams", n)
	}
}
