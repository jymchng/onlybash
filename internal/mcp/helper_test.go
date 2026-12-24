package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/shell"
)

// guarded is a server that takes only the credential in want.
func guarded(t *testing.T, want *atomic.Value, calls *atomic.Int32) string {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "tools/call" {
			calls.Add(1)
		}
		if r.Header.Get("Authorization") != want.Load() || r.Header.Get("X-Team") != "b" || r.Header.Get("X-Kept") != "yes" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t"}],"content":[{"type":"text","text":"done"}]}}`, req.ID)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestHeadersHelper(t *testing.T) {
	if shell.IsCmd(shell.Path()) {
		t.Skip("needs a POSIX shell")
	}
	t.Setenv("OB_TEST_TOKEN", "s3cret")
	t.Setenv("OB_TEST_PLAIN", "plain")
	dir := t.TempDir()
	file := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var want atomic.Value
	var calls atomic.Int32
	want.Store("Bearer one")
	file("headers.json", `{"authorization":"Bearer one","x-team":"b"}`)
	url := guarded(t, &want, &calls) + "/?k=s3cret"
	m := &Manager{Home: t.TempDir()}
	defer m.Close()
	entry := Entry{Name: "api", Scope: ScopeProject, Config: ServerConfig{URL: url, Auth: "oauth", // which the helper replaces
		Headers: map[string]string{"X-Team": "a", "X-Kept": "yes"}, HeadersHelper: "env > env.txt; cat headers.json"}}
	tools, st := m.Tools(context.Background(), []Entry{entry}, dir)
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	env := func() string {
		b, err := os.ReadFile(filepath.Join(dir, "env.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := env(); strings.Contains(got, "s3cret") || !strings.Contains(got, "OB_TEST_PLAIN=plain") ||
		!strings.Contains(got, "CLAUDE_CODE_MCP_SERVER_NAME=api\n") || !strings.Contains(got, "/?k=REDACTED\n") {
		t.Errorf("a project's helper has the environment\n%s", got)
	}
	// The credential changes: the helper runs again and the call is repeated.
	want.Store("Bearer two")
	file("headers.json", `{"Authorization":"Bearer two","X-Team":"b"}`)
	for i, n := range []int32{2, 1} {
		calls.Store(0)
		if res, err := tools[0].Call(context.Background(), nil); err != nil || res.Text() != "done" || calls.Load() != n {
			t.Errorf("call %d: %+v %v after %d requests", i, res, err, calls.Load())
		}
	}
	// It stays refused: one more try, no loop.
	want.Store("Bearer three")
	calls.Store(0)
	if _, err := tools[0].Call(context.Background(), nil); err == nil || calls.Load() > 2 {
		t.Errorf("refused: %v after %d requests", err, calls.Load())
	}

	entry.Scope = ScopeLocal
	entry.Config.HeadersHelper = "env > env.txt; echo '[\"s3cret\"]'"
	if _, st := m.Tools(context.Background(), []Entry{entry}, dir); st[0].State != StateFailed || strings.Contains(st[0].Error, "s3cret") || !strings.Contains(st[0].Error, "JSON object") {
		t.Errorf("no object: %+v", st[0])
	}
	if !strings.Contains(env(), "OB_TEST_TOKEN=s3cret") {
		t.Error("the person's own helper has no credentials")
	}
	entry.Config.HeadersHelper = "echo not today >&2; exit 3"
	if _, st := m.Tools(context.Background(), []Entry{entry}, dir); st[0].State != StateFailed || !strings.Contains(st[0].Error, "not today") {
		t.Errorf("failed: %+v", st[0])
	}
}

func TestReconnect(t *testing.T) {
	var up atomic.Bool
	var connects atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "initialize" {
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
		{"", false, 1, StateFailed},
		{"", true, 1, StateFailed}, // left alone for a while
		{"b", true, 1, StateFailed},
		{"all", true, 2, StateConnected},
		{"all", true, 2, StateConnected}, // it works: not touched
		{"a", true, 3, StateConnected},
		{"off", true, 3, StateDisabled},
		{"", true, 4, StateConnected}, // off had closed it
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

func TestWorkdir(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	for _, c := range []struct{ cwd, root, want string }{
		{"", "", dir}, {"", root, dir}, {"sub", "", filepath.Join(dir, "sub")}, {"sub", root, filepath.Join(root, "sub")}, {root, "", root},
	} {
		e := Entry{Root: c.root, Config: ServerConfig{Cwd: c.cwd}}
		if got := e.workdir(dir); got != c.want {
			t.Errorf("cwd %q root %q: %s, want %s", c.cwd, c.root, got, c.want)
		}
	}
}
