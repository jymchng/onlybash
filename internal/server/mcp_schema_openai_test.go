package server

import (
	"context"
	"encoding/json"
	"fmt"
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

// openAIRefuses is what the OpenAI API answers to a function's schema, by the
// errors that people have made public; "" if it takes it.
func openAIRefuses(s map[string]any, at string) string {
	if at == "" {
		if _, ok := s["properties"].(map[string]any); !ok && s["type"] == "object" {
			return "In context=(), object schema missing properties."
		}
		for _, k := range []string{"oneOf", "anyOf", "allOf", "enum", "not"} {
			if s[k] != nil || s["type"] != "object" {
				return "schema must have type 'object' and not have 'oneOf'/'anyOf'/'allOf'/'enum'/'not' at the top level."
			}
		}
	}
	if s["type"] == "array" {
		if items, ok := s["items"].(map[string]any); !ok {
			return "In context=" + at + ", array schema missing items."
		} else if why := openAIRefuses(items, at+".items"); why != "" {
			return why
		}
	}
	props, _ := s["properties"].(map[string]any)
	for name, p := range props {
		if p, ok := p.(map[string]any); ok {
			if why := openAIRefuses(p, at+"."+name); why != "" {
				return why
			}
		}
	}
	return ""
}

// Card #483: tools with odd schemas, and a model behind the OpenAI API.
func TestOddToolsDoNotStopOpenAIRequests(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	const tools = `{"tools":[{"name":"none","inputSchema":{"type":"object"}},` +
		`{"name":"either","description":"Either","inputSchema":{"type":"object","anyOf":[{"properties":{"id":{"type":"integer"}},"required":["id"]},{"properties":{"title":{"type":"string"}},"required":["title"]}]}},` +
		`{"name":"list","inputSchema":{"type":"object","properties":{"$ids":{"type":"array"}}}}]}`
	var called []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		result := `{"protocolVersion":"` + mcp.ProtocolVersion + `","capabilities":{"tools":{}},"serverInfo":{"name":"t","version":"1"}}`
		switch req.Method {
		case "tools/list":
			result = tools
		case "tools/call":
			called = append(called, string(req.Params))
			result = `{"content":[{"type":"text","text":"found"}]}`
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	defer server.Close()
	sent := map[string]string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []struct {
				Function struct {
					Name, Description string
					Parameters        map[string]any
				}
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		for _, tool := range req.Tools {
			f := tool.Function
			b, _ := json.Marshal(f.Parameters)
			sent[f.Name] = f.Description + "\n" + string(b)
			if why := openAIRefuses(f.Parameters, ""); why != "" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprintf(w, `{"error":{"message":"Invalid schema for function '%s': %s","type":"invalid_request_error","code":"invalid_function_parameters"}}`, f.Name, why)
				return
			}
		}
		if len(called) == 0 {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"mcp__odd__either","arguments":"{\"id\":1}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
	}))
	defer api.Close()

	x := newExtensions("test", true)
	defer x.close()
	servers, _ := json.Marshal(map[string]mcp.ServerConfig{"odd": {URL: server.URL, ToolLoading: mcp.LoadEager}})
	_, bound, _, _ := x.forRun(context.Background(), "", map[string]string{"mcp_config": string(servers), "strict_mcp_config": "true"})
	provider, err := model.NewOpenAI(model.ProviderConfig{BaseURL: api.URL, Model: "gpt-test", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), runtime.Config{
		Session: &core.Session{ID: "ses_t"}, Agent: &core.Agent{ID: "agt_t"},
		Task:     &core.Task{ID: "tsk_t", SessionID: "ses_t", State: core.TaskAccepted},
		Provider: provider, Workspace: dir, TranscriptPath: filepath.Join(dir, "t.json"), Prompt: "go", ExternalTools: bound,
		Execution: core.ExecutionConfig{Mode: core.ModeAdaptive, MaxTurns: 10, MaxToolOutput: 1 << 16},
	}); err != nil {
		t.Fatal(err)
	}
	if len(called) != 1 || !strings.Contains(called[0], `"id":1`) {
		t.Errorf("the server got %v", called)
	}
	if want := `The arguments must fit at least one of these groups: (1) "id"; (2) "title". Either (MCP server odd)`; !strings.HasPrefix(sent["mcp__odd__either"], want) {
		t.Error(sent["mcp__odd__either"])
	}
	if !strings.Contains(sent["mcp__odd__list"], `"$ids":{"items":{},"type":"array"}`) {
		t.Error(sent["mcp__odd__list"])
	}
}
