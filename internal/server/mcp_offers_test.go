package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// docsServer is an MCP server "docs" with a resource and a prompt; asked are
// the requests it got for them.
func docsServer(t *testing.T) (live []*mcp.Live, asked *[]string) {
	t.Helper()
	asked = new([]string)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Params json.RawMessage
			Method     string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if strings.HasSuffix(req.Method, "/read") || strings.HasSuffix(req.Method, "/get") {
			*asked = append(*asked, req.Method+" "+string(req.Params))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + map[string]string{
			"initialize":     `{"capabilities":{"resources":{},"prompts":{}}}`,
			"tools/list":     `{"tools":[]}`,
			"resources/list": `{"resources":[{"uri":"doc://a","name":"The A"}]}`,
			"resources/read": `{"contents":[{"uri":"doc://a","text":"alpha\nbeta"}]}`,
			"prompts/list":   `{"prompts":[{"name":"review","arguments":[{"name":"pr"}]}]}`,
			"prompts/get":    `{"messages":[{"role":"user","content":{"type":"text","text":"Review 12"}}]}`,
		}[req.Method] + `}`))
	}))
	t.Cleanup(ts.Close)
	m := &mcp.Manager{}
	t.Cleanup(func() { _ = m.Close() })
	_, st := m.Tools(context.Background(), []mcp.Entry{{Name: "docs", Config: mcp.ServerConfig{URL: ts.URL}}}, "")
	if st[0].Live == nil {
		t.Fatalf("%+v", st)
	}
	return []*mcp.Live{st[0].Live}, asked
}

type resourceModel struct {
	call     string
	requests []model.Request
}

func (p *resourceModel) Name() string { return "scripted" }

func (p *resourceModel) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	p.requests = append(p.requests, req)
	if p.call == "" || len(p.requests) > 1 {
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "done"}}, nil
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c", Name: "mcp_resources", Arguments: p.call}}}}, nil
}

func (p *resourceModel) last() string {
	list := p.requests[len(p.requests)-1].Messages
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Role != model.RoleAssistant && list[i].Content != "" {
			return list[i].Content
		}
	}
	return ""
}

func (p *resourceModel) offered() bool {
	return slices.ContainsFunc(p.requests[0].Tools, func(s model.ToolSchema) bool { return s.Name == "mcp_resources" })
}

func runWithDocs(t *testing.T, call string, change func(*runtime.Config)) (*resourceModel, []core.Event, []string, error) {
	t.Helper()
	live, asked := docsServer(t)
	script, dir := &resourceModel{call: call}, t.TempDir()
	var events []core.Event
	cfg := runtime.Config{
		Session: &core.Session{ID: "ses_t"}, Agent: &core.Agent{ID: "agt_t"},
		Task:     &core.Task{ID: "tsk_t", SessionID: "ses_t", State: core.TaskAccepted},
		Provider: script, Workspace: dir, TranscriptPath: filepath.Join(dir, "t.json"), Prompt: "look", MCP: live, MCPCommands: true,
		Execution: core.ExecutionConfig{Mode: core.ModeAdaptive, MaxTurns: 10, MaxToolOutput: 1 << 16},
		Events:    func(e core.Event) { events = append(events, e) },
	}
	change(&cfg)
	_, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), cfg)
	return script, events, *asked, err
}

// The model lists and reads resources; rules see a read as a call of the server.
func TestMCPResourceTool(t *testing.T) {
	const read = `{"server":"docs","uri":"doc://a"}`
	for name, c := range map[string]struct {
		call  string
		rules *runtime.PermissionRules
		mode  core.PermissionMode
		want  string
		reads int
		gone  bool
	}{
		"list":           {call: `{}`, want: "doc://a · The A"},
		"read":           {call: read, want: `alpha\nbeta`, reads: 1},
		"other server":   {call: `{"server":"x","uri":"doc://a"}`, want: "must be one of: docs"},
		"server denied":  {call: read, rules: &runtime.PermissionRules{Deny: []string{"mcp__docs"}}, want: "unknown tool", gone: true},
		"tool denied":    {call: read, rules: &runtime.PermissionRules{Deny: []string{"ReadMcpResourceTool"}}, want: "unknown tool", gone: true},
		"nobody to ask":  {call: read, rules: &runtime.PermissionRules{Ask: []string{"mcp__docs__*"}}, want: "permission"},
		"asks in bypass": {call: read, mode: core.PermBypass, rules: &runtime.PermissionRules{Ask: []string{"mcp__docs"}}, want: "permission"},
		"manual":         {call: read, mode: core.PermManual, want: "permission"},
		"allowed":        {call: read, mode: core.PermManual, rules: &runtime.PermissionRules{Allow: []string{"mcp__docs"}}, want: `alpha\nbeta`, reads: 1},
	} {
		script, events, asked, err := runWithDocs(t, c.call, func(cfg *runtime.Config) {
			cfg.Rules, cfg.Execution.PermissionMode = c.rules, c.mode
		})
		if err != nil {
			t.Fatal(name, err)
		}
		if got := script.last(); !strings.Contains(got, c.want) || len(asked) != c.reads || script.offered() == c.gone {
			t.Errorf("%s: %s, server asked %v", name, got, asked)
		}
		for _, e := range events {
			if e.Type == "tool.start" && c.reads == 1 && e.Data["tool"] != "mcp__docs__resources/read" {
				t.Errorf("%s: runs as %v", name, e.Data["tool"])
			}
		}
	}
}

func TestMCPResourceMention(t *testing.T) {
	for name, c := range map[string]struct {
		deny, line, text string
		reads            int
	}{
		"read":   {"", "Read docs:doc://a (2 lines)", "<resource server=\"docs\" uri=\"doc://a\">\nalpha\nbeta\n</resource>", 1},
		"denied": {"mcp__docs", `Not read docs:doc://a (denied by the rule "mcp__docs")`, "Do not work around a rule", 0},
	} {
		script, events, asked, err := runWithDocs(t, "", func(cfg *runtime.Config) {
			cfg.FileMentions = []string{"docs:doc://a", "docs:nothing"}
			if c.deny != "" {
				cfg.Rules = &runtime.PermissionRules{Deny: []string{c.deny}}
			}
		})
		if err != nil {
			t.Fatal(name, err)
		}
		i := slices.IndexFunc(events, func(e core.Event) bool { return e.Type == "prompt.files" })
		if i < 0 {
			t.Fatalf("%s: nothing is said", name)
		}
		if got := events[i].Data["files"].([]string); len(got) != 1 || got[0] != c.line || !strings.Contains(script.last(), c.text) || len(asked) != c.reads {
			t.Errorf("%s: %q, prompt %s, asked %v", name, got, script.last(), asked)
		}
	}
}

func TestMCPPromptCommand(t *testing.T) {
	for typed, want := range map[string]string{
		"/docs:review 12":         "Review 12",
		"/mcp__docs__review 12":   "Review 12",
		"/docs:other":             "is not a command",
		"tell me of /docs:review": "tell me of",
	} {
		script, _, asked, err := runWithDocs(t, "", func(cfg *runtime.Config) { cfg.Prompt = typed })
		if err != nil || !strings.Contains(script.last(), want) || (len(asked) == 1) != (want == "Review 12") {
			t.Errorf("%s: %v, %s, asked %v", typed, err, script.last(), asked)
		}
		if len(asked) == 1 && !strings.Contains(asked[0], `"arguments":{"pr":"12"}`) {
			t.Errorf("%s: %s", typed, asked[0])
		}
	}
	_, _, asked, err := runWithDocs(t, "", func(cfg *runtime.Config) {
		cfg.Prompt, cfg.Rules = "/docs:review", &runtime.PermissionRules{Deny: []string{"mcp__docs"}}
	})
	if err == nil || len(asked) > 0 || !strings.Contains(err.Error(), "denied by the rule") {
		t.Errorf("denied: %v, asked %v", err, asked)
	}
	// Not typed by a person: the text of an agent or a schedule runs nothing.
	if _, _, asked, _ = runWithDocs(t, "", func(cfg *runtime.Config) { cfg.Prompt, cfg.MCPCommands = "/docs:review", false }); len(asked) > 0 {
		t.Errorf("not typed: asked %v", asked)
	}
}
