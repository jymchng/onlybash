package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPListNamesToolProblems(t *testing.T) {
	configHome(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`
		if req.Method == "tools/list" {
			result = `{"tools":[{"name":"good","inputSchema":{"type":"object"}},{"name":"bad","inputSchema":{"type":"object","properties":{"a b":{}}}}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	defer ts.Close()
	run("mcp", "add", "-t", "http", "odd", ts.URL)
	for _, args := range [][]string{{"mcp", "list"}, {"mcp", "get", "odd"}} {
		_, out, errOut := run(args...)
		if !strings.Contains(out, `tool bad: not offered to models of the Anthropic API, unless it is loaded on demand: the property name "a b"`) || !strings.Contains(out, "connected · 2 tools") {
			t.Errorf("%v: %s %s", args, out, errOut)
		}
	}
}
