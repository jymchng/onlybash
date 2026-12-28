package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimitsOfACall(t *testing.T) {
	for _, c := range []struct {
		name         string
		config       string
		tool, quiet  string // the variables
		whole, still time.Duration
		note         bool
	}{
		{name: "local", config: `{"command":"x"}`, still: 30 * time.Minute},
		{name: "remote", config: `{"url":"https://x"}`, still: 5 * time.Minute},
		{name: "ws", config: `{"type":"ws","url":"wss://x"}`, still: 5 * time.Minute},
		{name: "for all servers", config: `{"command":"x"}`, tool: "2000", whole: 2 * time.Second},
		{name: "the entry first", config: `{"command":"x","timeout":3000}`, tool: "2000", whole: 3 * time.Second},
		{name: "a long one keeps quiet as long", config: `{"url":"https://x","timeout":1200000}`, whole: 20 * time.Minute},
		{name: "a long one for all does not", config: `{"url":"https://x"}`, tool: "1200000", whole: 20 * time.Minute, still: 5 * time.Minute},
		{name: "too short", config: `{"command":"x","timeout":999}`, tool: "2000", whole: 2 * time.Second, note: true},
		{name: "a text", config: `{"command":"x","timeout":"60000"}`, still: 30 * time.Minute, note: true},
		{name: "none for quiet", config: `{"url":"https://x"}`, quiet: "0"},
		{name: "quiet of its own", config: `{"url":"https://x"}`, quiet: "7000", still: 7 * time.Second},
		{name: "quiet at least a second", config: `{"url":"https://x"}`, quiet: "5", still: time.Second},
		{name: "huge", config: `{"url":"https://x","timeout":1e300}`, whole: longest},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("MCP_TOOL_TIMEOUT", c.tool)
			t.Setenv(quietKey, c.quiet)
			var config ServerConfig
			if err := json.Unmarshal([]byte(c.config), &config); err != nil {
				t.Fatal(err)
			}
			if l := (&BoundTool{config: &config}).limits(); l.whole != c.whole || l.quiet != c.still {
				t.Errorf("whole %s, quiet %s", l.whole, l.quiet)
			}
			if note := config.TimeoutNote(); (note != "") != c.note {
				t.Errorf("note %q", note)
			}
		})
	}
}

// slowHTTP is a server whose tool "work" sends steps progress messages, gap
// apart, and then answers if it has an answer. Its list hangs while late is set.
func slowHTTP(t *testing.T, steps int, gap time.Duration, answers bool, late *atomic.Bool) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Meta struct {
					ProgressToken json.RawMessage `json:"progressToken"`
				} `json:"_meta"`
			} `json:"params"`
		}
		if r.Method != http.MethodPost {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"protocolVersion":"2025-11-25","capabilities":{"tools":{"listChanged":true}}}`
		switch req.Method {
		case "server/discover":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"no"}}`, req.ID)
			return
		case "tools/list":
			if late.Load() {
				<-r.Context().Done()
				return
			}
			result = `{"tools":[{"name":"work"}]}`
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			for range steps {
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":%s,\"progress\":1}}\n\n", req.Params.Meta.ProgressToken)
				_ = http.NewResponseController(w).Flush()
				select {
				case <-time.After(gap):
				case <-r.Context().Done():
					return
				}
			}
			if !answers {
				_ = http.NewResponseController(w).Flush()
				<-r.Context().Done()
				return
			}
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}\n\n", req.ID)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// Progress starts the time again; silence after it ends the call.
func TestSilentServerIsGivenUp(t *testing.T) {
	t.Setenv(quietKey, "1000")
	for _, answers := range []bool{true, false} {
		m := &Manager{}
		defer m.Close()
		tools, st := m.Tools(t.Context(), []Entry{{Name: "slow", Config: ServerConfig{URL: slowHTTP(t, 5, 400*time.Millisecond, answers, new(atomic.Bool))}}}, "")
		if len(tools) != 1 {
			t.Fatalf("%+v", st)
		}
		begun := time.Now()
		res, err := tools[0].Call(t.Context(), nil)
		took := time.Since(begun)
		if answers && (err != nil || res.Text() != "done" || took < 1500*time.Millisecond) {
			t.Errorf("with progress: %v after %s", err, took)
		}
		if !answers && (!errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "deadline") || !strings.Contains(err.Error(), `the MCP server "slow" sent nothing for 1s`) || !strings.Contains(err.Error(), quietKey) || took < 2*time.Second) {
			t.Errorf("silent: %v after %s", err, took)
		}
	}
}

// "timeout" of the entry ends a call that reports progress all the time.
func TestTimeoutOfTheEntry(t *testing.T) {
	t.Setenv("MCP_TOOL_TIMEOUT", "60000")
	m := &Manager{}
	defer m.Close()
	tools, st := m.Tools(t.Context(), []Entry{{Name: "slow", Config: ServerConfig{Timeout: 1000.0, URL: slowHTTP(t, 100, 100*time.Millisecond, true, new(atomic.Bool))}}}, "")
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	if _, err := tools[0].Call(t.Context(), nil); err == nil || !strings.Contains(err.Error(), `the MCP server "slow" did not finish within 1s (the "timeout" of its entry)`) {
		t.Errorf("%v", err)
	}
}

// A server that takes the handshake and then hangs is failed, with the reason.
func TestHangingListFailsTheServer(t *testing.T) {
	old := requestLimit
	requestLimit = 300 * time.Millisecond
	defer func() { requestLimit = old }()
	t.Setenv("MCP_TIMEOUT", "300")
	late := new(atomic.Bool)
	late.Store(true)
	m := &Manager{}
	defer m.Close()
	list := []Entry{{Name: "slow", Config: ServerConfig{URL: slowHTTP(t, 0, 0, true, late)}}}
	check := func(when string) {
		t.Helper()
		_, st := m.Tools(t.Context(), list, "")
		if st[0].State != StateFailed || !strings.Contains(st[0].Error, "did not answer tools/list within 300ms") || st[0].Why != "it did not answer in time" {
			t.Errorf("%s: %+v", when, st[0])
		}
	}
	check("at the start")
	late.Store(false)
	m.Reconnect(list, "slow", "")
	tools, st := m.Tools(t.Context(), list, "")
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	late.Store(true)
	for _, c := range m.conns {
		c.client.changed.Store(true)
	}
	check("when it read the list again")
	check("and the next time, at once")
}

// A server without the handshake gets the token beside what each request has.
func TestMetaOfACallIsKept(t *testing.T) {
	c := &Client{version: "1"}
	params := map[string]any{"name": "x"}
	defer c.follow(context.WithValue(t.Context(), aliveKey{}, func() {}), params)()
	got := c.withMeta(params)
	meta, _ := got["_meta"].(map[string]any)
	if got["name"] != "x" || meta["progressToken"] != "call-1" || meta[metaPrefix+"protocolVersion"] != modernVersion {
		t.Errorf("%v", got)
	}
}
