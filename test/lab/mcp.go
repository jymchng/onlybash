package lab

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// ToolServer is an MCP server with one tool, t. servers is it as "srv" for
// --mcp-config; calls counts how often the tool ran.
func ToolServer(t testing.TB) (servers string, calls *atomic.Int32) {
	t.Helper()
	calls = &atomic.Int32{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if req.Method == "tools/call" {
			calls.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t","inputSchema":{"type":"object"}}],"content":[]}}`, req.ID)
	}))
	t.Cleanup(ts.Close)
	return `{"srv":{"type":"http","url":"` + ts.URL + `","alwaysLoad":true}}`, calls
}
