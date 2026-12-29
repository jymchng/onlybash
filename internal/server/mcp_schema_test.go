package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// Card 465: tools with odd schemas on a live MCP server, whole and on demand,
// and a model behind the Anthropic API.
func TestOddToolsDoNotStopTheRequests(t *testing.T) {
	const plain = `{"properties":{"a":{"minimum":1,"type":"integer"},"z":{"type":"string"}},"required":["z"],"type":"object"}`
	const either = `{"type":"object","anyOf":[{"properties":{"id":{"type":"integer"}},"required":["id"]},{"properties":{"title":{"type":"string"}},"required":["title"]}]}`
	tools := `{"tools":[
		{"name":"plain","description":"Plain","inputSchema":` + plain + `},
		{"name":"either","description":"Either","inputSchema":` + either + `},
		{"name":"filter","description":"Filter","inputSchema":{"type":"object","properties":{"$filter":{"type":"string"}}}},
		{"name":"text","description":"Text","inputSchema":"none"},
		{"description":"Nameless","inputSchema":{"type":"object"}}]}`
	for _, loading := range []string{mcp.LoadEager, mcp.LoadOnDemand} {
		t.Run(loading, func(t *testing.T) {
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
				w.Header().Set("Content-Type", "application/json")
				result := `{"protocolVersion":"` + mcp.ProtocolVersion + `","capabilities":{"tools":{}},"serverInfo":{"name":"t","version":"1"}}`
				switch req.Method {
				case "tools/list":
					result = tools
				case "tools/call":
					called = append(called, string(req.Params))
					result = `{"isError":true,"content":[{"type":"text","text":"id and title do not go together"}]}`
				}
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, strings.ReplaceAll(result, "\n", ""))
			}))
			defer ts.Close()

			var requests []string
			call := `{"type":"tool_use","id":"c1","name":"mcp__odd__either","input":{"id":1,"title":"x"}}`
			if loading == mcp.LoadOnDemand {
				call = `{"type":"tool_use","id":"c1","name":"mcp","input":{"server":"odd","tool":"either","arguments":{"id":1,"title":"x"}}}`
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				requests = append(requests, string(b))
				w.Header().Set("Content-Type", "application/json")
				if len(requests) == 1 {
					fmt.Fprintf(w, `{"content":[%s],"stop_reason":"tool_use"}`, call)
					return
				}
				fmt.Fprint(w, `{"content":[{"type":"text","text":"done"}],"stop_reason":"end_turn"}`)
			}))
			defer api.Close()

			x := newExtensions("test", true)
			defer x.close()
			servers, _ := json.Marshal(map[string]mcp.ServerConfig{"odd": {URL: ts.URL, ToolLoading: loading}})
			_, bound, status, _ := x.forRun(context.Background(), "", map[string]string{"mcp_config": string(servers), "strict_mcp_config": "true"})
			provider, err := model.NewAnthropic(model.ProviderConfig{BaseURL: api.URL, Model: "claude-test", APIKey: "k"})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if _, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), runtime.Config{
				Session: &core.Session{ID: "ses_t"}, Agent: &core.Agent{ID: "agt_t"},
				Task:     &core.Task{ID: "tsk_t", SessionID: "ses_t", State: core.TaskAccepted},
				Provider: provider, Workspace: dir, TranscriptPath: filepath.Join(dir, "t.json"), Prompt: "go", ExternalTools: bound, MCPServers: connections(status),
				Execution: core.ExecutionConfig{Mode: core.ModeAdaptive, MaxTurns: 10, MaxToolOutput: 1 << 16},
			}); err != nil {
				t.Fatal(err)
			}
			if len(called) != 1 || !strings.Contains(called[0], `"id":1`) || !strings.Contains(called[0], `"title":"x"`) {
				t.Errorf("the server got %v", called)
			}
			if len(requests) != 2 || !strings.Contains(requests[1], "id and title do not go together") {
				t.Errorf("%d requests: %s", len(requests), requests[len(requests)-1])
			}
			out := "your API does not accept: filter, text. If"
			if loading == mcp.LoadOnDemand { // a schema that is not sent bothers nobody
				out = "your API does not accept: text. If"
			}
			if strings.Count(requests[0], out) != 1 || strings.Count(requests[1], out) != 1 {
				t.Errorf("the model does not read once that %q: %s", out, requests[1])
			}
			var sent struct {
				Tools []struct {
					Name        string          `json:"name"`
					Description string          `json:"description"`
					Schema      json.RawMessage `json:"input_schema"`
				} `json:"tools"`
			}
			_ = json.Unmarshal([]byte(requests[0]), &sent)
			got := map[string]string{}
			for _, tool := range sent.Tools {
				got[tool.Name] = tool.Description + "\n" + string(tool.Schema)
			}
			problems := strings.Join(status[0].ToolProblems, "\n")
			for _, want := range []string{"a tool without a name", "text: its input schema is not an object"} {
				if !strings.Contains(problems, want) {
					t.Errorf("problems without %q: %s", want, problems)
				}
			}
			if status[0].State != mcp.StateConnected {
				t.Errorf("status %+v", status[0])
			}
			if loading == mcp.LoadOnDemand {
				if !strings.Contains(got["mcp"], "filter") || strings.Contains(problems, "filter") {
					t.Errorf("on demand: %s\n%s", got["mcp"], problems)
				}
				return
			}
			if got["mcp__odd__plain"] != "Plain (MCP server odd)\n"+plain {
				t.Errorf("plain %s", got["mcp__odd__plain"])
			}
			if want := `The arguments must fit at least one of these groups: (1) "id"; (2) "title". Either (MCP server odd)` + "\n" +
				`{"properties":{"id":{"type":"integer"},"title":{"type":"string"}},"type":"object"}`; got["mcp__odd__either"] != want {
				t.Errorf("either %s", got["mcp__odd__either"])
			}
			if _, ok := got["mcp__odd__filter"]; ok || !strings.Contains(problems, `filter: not offered to models of the Anthropic API: the property name "$filter"`) {
				t.Errorf("filter is offered, or not named: %s", problems)
			}
		})
	}
}
