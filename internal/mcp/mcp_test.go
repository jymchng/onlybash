package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/steadytest"
)

// TestMain doubles as a fake stdio MCP server when re-executed with
// ONLYBASH_FAKE_MCP=1, so the stdio tests need no external program.
func TestMain(m *testing.M) {
	switch how := os.Getenv("ONLYBASH_FAKE_MCP"); how {
	case "":
	case "1", "env":
		fakeStdioServer(os.Stdin, os.Stdout)
		os.Exit(0)
	default:
		serveStdio(how, os.Stdin, os.Stdout)
		os.Exit(0)
	}
	steadytest.SeparateConnections()
	os.Exit(m.Run())
}

// echoText describes the tool echo: with ONLYBASH_FAKE_MCP=env by what the
// server knows of the project.
func echoText() string {
	if os.Getenv("ONLYBASH_FAKE_MCP") == "env" {
		return os.Getenv("CLAUDE_PROJECT_DIR") + "|" + os.Getenv("ONLYBASH_PROJECT_DIR")
	}
	return "Echo text"
}

// handle answers one request the way a small server would.
func handle(method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "fake", "version": "1.0"}}, nil
	case "tools/list":
		var p struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Cursor == "" {
			return map[string]any{"tools": []any{map[string]any{"name": "echo", "description": echoText(),
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}}},
				"nextCursor": "p2"}, nil
		}
		return map[string]any{"tools": []any{map[string]any{"name": "fail", "inputSchema": map[string]any{"type": "object"}}}}, nil
	case "tools/call":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Name == "fail" {
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": "it broke"}}, "isError": true}, nil
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "echo: " + p.Arguments["text"]}}}, nil
	}
	return nil, &rpcError{Code: -32601, Message: "no " + method}
}

func fakeStdioServer(in io.Reader, out io.Writer) {
	sc := bufio.NewScanner(in)
	fmt.Fprintln(out, "a log line that is not JSON")
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.ID) == 0 {
			continue
		}
		res, rerr := handle(req.Method, req.Params)
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res, "error": rerr})
		if rerr == nil {
			b, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
		}
		fmt.Fprintln(out, string(b))
	}
}

func stdioEntry(t *testing.T) Entry {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Entry{Name: "fake", Scope: ScopeUser, Config: ServerConfig{Command: exe, Env: map[string]string{"ONLYBASH_FAKE_MCP": "${FAKE:-1}"}}}
}

func TestStdioServerToolsAndCalls(t *testing.T) {
	t.Parallel()
	m := &Manager{ClientVersion: "test", Timeout: 10 * time.Second, Lookup: func(string) (string, bool) { return "", false }}
	defer m.Close()
	tools, st := m.Tools(context.Background(), []Entry{stdioEntry(t)}, t.TempDir())
	if len(st) != 1 || st[0].State != StateConnected || st[0].Server != "fake 1.0" {
		t.Fatalf("status %+v", st)
	}
	if len(tools) != 2 || tools[0].Name != "mcp__fake__echo" || tools[1].Name != "mcp__fake__fail" {
		t.Fatalf("tools %+v", tools)
	}
	res, err := tools[0].Call(context.Background(), json.RawMessage(`{"text":"hi"}`))
	if err != nil || res.Text() != "echo: hi" || res.IsError {
		t.Fatalf("call %+v %v", res, err)
	}
	res, err = tools[1].Call(context.Background(), nil)
	if err != nil || !res.IsError || res.Text() != "it broke" {
		t.Fatalf("fail call %+v %v", res, err)
	}
	// A second run reuses the connection.
	again, _ := m.Tools(context.Background(), []Entry{stdioEntry(t)}, "")
	if len(again) != 2 {
		t.Fatalf("again %d", len(again))
	}
}

func TestHTTPServerWithSSEResponses(t *testing.T) {
	t.Parallel()
	var sessions atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "initialize" {
			sessions.Add(1)
			w.Header().Set("Mcp-Session-Id", "s1")
		} else if r.Header.Get("Mcp-Session-Id") != "s1" || r.Header.Get("MCP-Protocol-Version") != ProtocolVersion {
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		res, _ := handle(req.Method, req.Params)
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\ndata: %s\n\n", b)
	}))
	defer srv.Close()
	m := &Manager{ClientVersion: "test", Lookup: func(k string) (string, bool) { return map[string]string{"TOK": "tok"}[k], k == "TOK" }}
	defer m.Close()
	e := Entry{Name: "web", Config: ServerConfig{Type: "http", URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer ${TOK}"}}}
	tools, st := m.Tools(context.Background(), []Entry{e}, "")
	if st[0].State != StateConnected || len(tools) != 2 {
		t.Fatalf("status %+v tools %d", st, len(tools))
	}
	res, err := tools[0].Call(context.Background(), json.RawMessage(`{"text":"yo"}`))
	if err != nil || res.Text() != "echo: yo" {
		t.Fatalf("call %+v %v", res, err)
	}
	// Wrong token: reported as a failed server, never fatal.
	bad := Entry{Name: "web2", Config: ServerConfig{URL: srv.URL}}
	_, st = m.Tools(context.Background(), []Entry{bad}, "")
	if st[0].State != StateFailed || !strings.Contains(st[0].Error, "401") {
		t.Fatalf("bad status %+v", st)
	}
}

func TestStatesAndFailures(t *testing.T) {
	t.Parallel()
	m := &Manager{Timeout: 5 * time.Second}
	defer m.Close()
	entries := []Entry{
		{Name: "off", Config: ServerConfig{Command: "x", Disabled: true}},
		{Name: "repo", Scope: ScopeProject, Config: ServerConfig{Command: "x"}, NeedsApproval: true},
		{Name: "missing", Config: ServerConfig{Command: "/definitely/not/here"}},
		{Name: "unset", Config: ServerConfig{Command: "/definitely/not/${ONLYBASH_TEST_UNSET_VAR}"}},
	}
	tools, st := m.Tools(context.Background(), entries, "")
	if len(tools) != 0 {
		t.Fatalf("tools %+v", tools)
	}
	want := []string{StateDisabled, StateNeedsApproval, StateFailed, StateFailed}
	for i, w := range want {
		if st[i].State != w {
			t.Fatalf("%s: state %q want %q (%s)", st[i].Name, st[i].State, w, st[i].Error)
		}
	}
	if !strings.Contains(st[3].Error, "${ONLYBASH_TEST_UNSET_VAR}") || len(st[3].Unset) != 1 {
		t.Fatalf("it was not started as written: %+v", st[3])
	}
}

func TestConfigHelpers(t *testing.T) {
	t.Parallel()
	if ToolName("git hub", "create.issue") != "mcp__git_hub__create_issue" {
		t.Fatal(ToolName("git hub", "create.issue"))
	}
	if n := ToolName(strings.Repeat("s", 40), strings.Repeat("t", 40)); len(n) != 64 {
		t.Fatalf("long name %d", len(n))
	}
	if (ServerConfig{URL: "u"}).Transport() != TypeHTTP || (ServerConfig{Command: "c"}).Transport() != TypeStdio {
		t.Fatal("transport inference")
	}
	a := Approval{Enabled: []string{"a"}, Disabled: []string{"b"}}
	if !a.Approved("a") || a.Approved("b") || a.Approved("c") || !(Approval{EnableAll: true}).Approved("c") || (Approval{EnableAll: true, Disabled: []string{"c"}}).Approved("c") {
		t.Fatal("approval")
	}
	got := Merge(map[string]ServerConfig{"x": {Command: "local"}}, map[string]ServerConfig{"x": {Command: "proj"}, "p": {Command: "p"}},
		map[string]ServerConfig{"u": {URL: "u"}}, Approval{}, "/r/.mcp.json")
	if len(got) != 3 || got[2].Config.Command != "local" || !got[0].NeedsApproval || got[1].Scope != ScopeUser {
		t.Fatalf("merge %+v", got)
	}

	dir := t.TempDir()
	if err := WriteProjectFile(dir, "a", &ServerConfig{Command: "npx", Args: []string{"-y", "pkg"}}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProjectFile(dir, "b", &ServerConfig{Type: "http", URL: "https://b"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteProjectFile(dir, "a", nil); err != nil {
		t.Fatal(err)
	}
	servers, err := ReadProjectFile(dir)
	if err != nil || len(servers) != 1 || servers["b"].URL != "https://b" {
		t.Fatalf("project file %+v %v", servers, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ProjectFile)); err != nil {
		t.Fatal(err)
	}
}

func TestParseConfigArg(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.json"), []byte(`{"mcpServers":{"a":{"command":"x"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := ParseConfigArg("m.json", dir); err != nil || s["a"].Command != "x" {
		t.Fatalf("file: %v %v", s, err)
	}
	if s, err := ParseConfigArg(`{"mcpServers":{"b":{"type":"http","url":"http://h"}}}`, dir); err != nil || s["b"].URL != "http://h" {
		t.Fatalf("json: %v %v", s, err)
	}
	none := filepath.Join(dir, "none.json")
	if _, err := ParseConfigArg(none, dir); err == nil || !strings.Contains(err.Error(), "MCP config file not found: "+none) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := ParseConfigArg(`{"bad":1}`, dir); err == nil || !strings.Contains(err.Error(), "mcpServers") {
		t.Fatalf("bad: %v", err)
	}
}

// TestLegacySSEServer: the 2024-11-05 HTTP+SSE transport — a GET event
// stream advertising an "endpoint", then POSTs whose responses return on the
// stream.
func TestLegacySSEServer(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	subs := map[chan message]bool{}
	send := func(m message) {
		mu.Lock()
		defer mu.Unlock()
		for ch := range subs {
			select {
			case ch <- m:
			default:
			}
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sse":
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			fl, _ := w.(http.Flusher)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			ch := make(chan message, 8)
			mu.Lock()
			subs[ch] = true
			mu.Unlock()
			defer func() { mu.Lock(); delete(subs, ch); mu.Unlock() }()
			fmt.Fprintf(w, "event: endpoint\ndata: /messages\n\n")
			fl.Flush()
			for {
				select {
				case m := <-ch:
					b, _ := json.Marshal(m)
					fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
					fl.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case r.Method == http.MethodPost && r.URL.Path == "/messages":
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if len(req.ID) == 0 {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			res, rerr := handle(req.Method, req.Params)
			m := message{JSONRPC: "2.0", ID: req.ID}
			if rerr != nil {
				m.Error = rerr
			} else {
				b, _ := json.Marshal(res)
				m.Result = b
			}
			w.WriteHeader(http.StatusAccepted)
			go send(m) // delivered on the event stream
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := &Manager{ClientVersion: "test", Timeout: 5 * time.Second, Lookup: func(k string) (string, bool) { return map[string]string{"TOK": "tok"}[k], k == "TOK" }}
	defer m.Close()
	e := Entry{Name: "legacy", Config: ServerConfig{Type: "sse", URL: srv.URL + "/sse", Headers: map[string]string{"Authorization": "Bearer ${TOK}"}}}
	tools, st := m.Tools(context.Background(), []Entry{e}, "")
	if st[0].State != StateConnected || len(tools) != 2 {
		t.Fatalf("status %+v tools %d", st, len(tools))
	}
	res, err := tools[0].Call(context.Background(), json.RawMessage(`{"text":"legacy"}`))
	if err != nil || res.Text() != "echo: legacy" {
		t.Fatalf("call %+v %v", res, err)
	}
}

// S68-10: the toolLoading setting, and names that become equal once safe.
func TestToolLoading(t *testing.T) {
	t.Parallel()
	for v, ok := range map[string]bool{"": true, "eager": true, "on-demand": true, "lazy": false, "On-Demand": false} {
		if err := (ServerConfig{Command: "x", ToolLoading: v}).Validate(); (err == nil) != ok {
			t.Errorf("%q: %v", v, err)
		}
	}
	got, err := ParseConfigArg(`{"mcpServers":{"a":{"command":"x","toolLoading":"on-demand"}}}`, "")
	if err != nil || !got["a"].OnDemand() {
		t.Fatalf("%+v %v", got, err)
	}
	if b, _ := json.Marshal(ServerConfig{Command: "x"}); strings.Contains(string(b), "toolLoading") {
		t.Fatalf("an unmarked server changed: %s", b)
	}

	m := &Manager{Timeout: 10 * time.Second}
	defer m.Close()
	entry := stdioEntry(t)
	entry.Config.ToolLoading = LoadOnDemand
	clash := stdioEntry(t)
	clash.Name = "my.srv"
	other := stdioEntry(t)
	other.Name = "my_srv"
	bad := stdioEntry(t)
	bad.Name, bad.Config.ToolLoading = "bad", "lazy"
	tools, st := m.Tools(context.Background(), []Entry{entry, clash, other, bad}, "")
	if len(tools) != 4 || st[0].ToolLoading != LoadOnDemand || st[1].ToolLoading != "" {
		t.Fatalf("%+v %+v", tools, st)
	}
	if st[3].State != StateFailed || !strings.Contains(st[3].Error, "toolLoading") {
		t.Fatalf("invalid value: %+v", st[3])
	}
	for _, b := range tools {
		if fake := b.Server == "fake"; (b.Loading == LoadOnDemand) != fake || b.Ambiguous == fake {
			t.Errorf("%s: loading %q, ambiguous %v", b.Name, b.Loading, b.Ambiguous)
		}
	}
}
