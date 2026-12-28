package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

type scriptedModel struct {
	calls    []string
	requests []model.Request
}

func (p *scriptedModel) Name() string { return "scripted" }

func (p *scriptedModel) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	if req.Judge {
		return model.JudgeAllows()
	}
	p.requests = append(p.requests, req)
	if len(p.requests) > len(p.calls) {
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "done"}}, nil
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{
		{ID: "c", Name: "mcp", Arguments: p.calls[len(p.requests)-1]}}}}, nil
}

// PRD-068, end to end: a run lists an on-demand server's tools, reads a
// schema and calls the tool, on a live MCP server.
func TestOnDemandServerRun(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	var called []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcp.ProtocolVersion, "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "t", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "greet", "description": "Greet someone",
				"inputSchema": map[string]any{"type": "object", "required": []string{"who"}, "properties": map[string]any{"who": map[string]any{"type": "string"}}}}}}
		case "tools/call":
			called = append(called, string(req.Params))
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "hello Ada"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer ts.Close()

	x := newExtensions("test", true)
	defer x.close()
	servers, _ := json.Marshal(map[string]mcp.ServerConfig{"hi": {URL: ts.URL, ToolLoading: mcp.LoadOnDemand}})
	_, tools, _, _ := x.forRun(context.Background(), "", map[string]string{"mcp_config": string(servers), "strict_mcp_config": "true"})
	if len(tools) != 1 || !tools[0].OnDemand || tools[0].Tool != "greet" {
		t.Fatalf("tools %+v", tools)
	}

	script := &scriptedModel{calls: []string{`{"server":"hi"}`, `{"server":"hi","tool":"greet"}`, `{"server":"hi","tool":"greet","arguments":{"who":"Ada"}}`}}
	dir := t.TempDir()
	var started []any
	_, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), runtime.Config{
		Session: &core.Session{ID: "ses_t"}, Agent: &core.Agent{ID: "agt_t"},
		Task:     &core.Task{ID: "tsk_t", SessionID: "ses_t", State: core.TaskAccepted},
		Provider: script, Workspace: dir, TranscriptPath: filepath.Join(dir, "t.json"), Prompt: "greet Ada", ExternalTools: tools,
		Execution: core.ExecutionConfig{Mode: core.ModeAdaptive, MaxTurns: 10, MaxToolOutput: 1 << 16},
		Events: func(e core.Event) {
			if e.Type == "tool.start" {
				started = append(started, e.Data["tool"])
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(called) != 1 || !strings.Contains(called[0], `"greet"`) || !strings.Contains(called[0], `"Ada"`) {
		t.Fatalf("server calls %v", called)
	}
	if len(started) != 3 || started[0] != "mcp" || started[1] != "mcp" || started[2] != "mcp__hi__greet" {
		t.Fatalf("events %v", started)
	}
	last := script.requests[len(script.requests)-1].Messages
	if got := last[len(last)-1].Content; !strings.Contains(got, "hello Ada") {
		t.Fatalf("result %s", got)
	}
}
