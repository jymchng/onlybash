package runtime_test

// On-demand MCP tools (PRD-068).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// mcpServer is a fake server; calls records "raw tool name arguments".
type mcpServer struct{ calls []string }

func (s *mcpServer) tool(server, name, desc string, onDemand bool, schema string) runtime.ExternalTool {
	var params map[string]any
	if schema == "" {
		schema = `{"type":"object","properties":{}}`
	}
	if err := json.Unmarshal([]byte(schema), &params); err != nil {
		panic(err)
	}
	return runtime.ExternalTool{
		Schema: model.ToolSchema{Name: mcp.ToolName(server, name), Description: desc + " (MCP server " + server + ")", Parameters: params},
		Server: server, Tool: name, OnDemand: onDemand,
		Call: func(_ context.Context, args json.RawMessage) (string, bool, error) {
			s.calls = append(s.calls, name+" "+string(args))
			return "ran " + name, false, nil
		},
	}
}

const issueSchema = `{"type":"object","properties":{"title":{"type":"string"},"n":{"type":"integer"}},"required":["title"]}`

// mcpRun plays calls in one turn and returns their results.
func mcpRun(t *testing.T, tools []runtime.ExternalTool, setup func(*testRun), calls ...model.ToolCall) (*testRun, []string) {
	t.Helper()
	tr := newTestRun(t, toolTurn(calls...), textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
	tr.cfg.ExternalTools = tools
	if setup != nil {
		setup(tr)
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(tr.script.requests) < 2 {
		return tr, nil // the turn was stopped
	}
	return tr, toolResults(tr.script.requests[1])
}

func toolsJSON(t *testing.T, req model.Request) string {
	t.Helper()
	b, err := json.Marshal(req.Tools)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func raw(id, args string) model.ToolCall { return model.ToolCall{ID: id, Name: "mcp", Arguments: args} }

func TestOnDemandRegistersOnlyMCP(t *testing.T) { // S68-1
	s := &mcpServer{}
	eager := s.tool("files", "read", "Read", false, "")
	base, _ := mcpRun(t, []runtime.ExternalTool{eager}, nil, call("c", "mcp__files__read", map[string]any{}))
	if hasTool(base.script.requests[0].Tools, "mcp") {
		t.Fatal("mcp registered with no on-demand server")
	}
	tr, _ := mcpRun(t, []runtime.ExternalTool{eager, s.tool("github", "create_issue", "Create", true, issueSchema)}, nil,
		call("c", "mcp__files__read", map[string]any{}))
	var kept []model.ToolSchema
	for _, tool := range tr.script.requests[0].Tools {
		if tool.Name != "mcp" {
			kept = append(kept, tool)
		}
	}
	if len(kept) != len(tr.script.requests[0].Tools)-1 {
		t.Fatal("mcp not registered once")
	}
	if got := toolsJSON(t, model.Request{Tools: kept}); got != toolsJSON(t, base.script.requests[0]) {
		t.Fatalf("other tools changed:\n%s", got)
	}
	d := toolNamed(tr.script.requests[0], "mcp").Description
	if !strings.Contains(d, "- github: create_issue") || strings.Contains(d, "files") {
		t.Fatalf("description %s", d)
	}
}

func TestOnDemandForms(t *testing.T) { // S68-2, S68-8
	s := &mcpServer{}
	tools := []runtime.ExternalTool{
		s.tool("github", "ping", "Ping it\nsecond line", true, ""),
		s.tool("github", "create_issue", "Create an issue", true, issueSchema),
	}
	tr, res := mcpRun(t, tools, nil,
		raw("c1", `{"server":"github"}`),
		raw("c2", `{"server":"github","tool":"ping"}`),
		raw("c3", `{"server":"github","tool":"ping","arguments":null}`),
		raw("c4", `{"server":"github","tool":"ping","arguments":{}}`),
		raw("c5", `{"server":"github","tool":"mcp__github__create_issue","arguments":{"title":"a<b"}}`),
		call("c6", "mcp__github__ping", map[string]any{}), // from an older conversation
	)
	if !strings.Contains(res[0], `create_issue: Create an issue\nping: Ping it"`) || strings.Contains(res[0], "second line") {
		t.Fatalf("list %s", res[0])
	}
	for _, r := range res[1:3] {
		if !strings.Contains(r, "second line") || !strings.Contains(r, "input_schema") {
			t.Fatalf("schema %s", r)
		}
	}
	if got := strings.Join(s.calls, "|"); got != `ping {}|create_issue {"title":"a<b"}|ping {}` {
		t.Fatalf("server calls %s", got)
	}
	if !strings.Contains(res[3], "ran ping") {
		t.Fatalf("call %s", res[3])
	}

	seen := 0
	for _, ev := range tr.events {
		if (ev.Type != "tool.start" && ev.Type != "tool.end") || ev.Data["tool_call_id"] != "c5" {
			continue
		}
		seen++
		if ev.Data["tool"] != "mcp__github__create_issue" || ev.Data["name"] != "mcp__github__create_issue" || ev.Data["via"] != "mcp" {
			t.Errorf("%s: %v", ev.Type, ev.Data)
		}
		if ev.Type == "tool.start" && (ev.Data["arguments"] != `{"title":"a<b"}` || !strings.Contains(fmt.Sprint(ev.Data["command"]), "title:")) {
			t.Errorf("start %v", ev.Data)
		}
		if ev.Type == "tool.end" && ev.Data["summary"] != "ran create_issue" {
			t.Errorf("end %v", ev.Data)
		}
	}
	if seen != 2 {
		t.Fatalf("%d events", seen)
	}
	data, err := os.ReadFile(tr.cfg.TranscriptPath)
	if err != nil || strings.Contains(string(data), `"name": "mcp__github__create_issue"`) || strings.Contains(string(data), `"name":"mcp__github__create_issue"`) || !strings.Contains(string(data), "mcp__github__create_issue") {
		t.Fatalf("transcript must keep the call to mcp: %v\n%s", err, data)
	}
}

func TestOnDemandToolsArrayIsStable(t *testing.T) { // S68-3, S68-9
	s := &mcpServer{}
	build := func(desc, schema string) *testRun {
		tools := []runtime.ExternalTool{s.tool("b", "two", desc, true, schema), s.tool("a", "one", desc, true, schema)}
		tr, _ := mcpRun(t, tools, nil, raw("c", `{"server":"a","tool":"one"}`))
		return tr
	}
	one, two := build("Old", ""), build("New", issueSchema)
	want := toolsJSON(t, one.script.requests[0])
	if toolsJSON(t, one.script.requests[1]) != want {
		t.Fatal("reading a schema changed the tools")
	}
	if toolsJSON(t, two.script.requests[0]) != want {
		t.Fatal("editing descriptions and schemas changed the tools")
	}
}

func TestOnDemandNameListIsBounded(t *testing.T) { // S68-9
	s := &mcpServer{}
	var tools []runtime.ExternalTool
	for i := range 990 {
		tools = append(tools, s.tool("big", fmt.Sprintf("tool_number_%d", i), "x", true, ""))
	}
	for i := range 10 {
		tools = append(tools, s.tool("small", fmt.Sprintf("t%d", i), "x", true, ""))
	}
	list := func(tools []runtime.ExternalTool) string {
		tr, _ := mcpRun(t, tools, nil, raw("c", `{"server":"small"}`))
		_, l, _ := strings.Cut(toolNamed(tr.script.requests[0], "mcp").Description, "Servers and their tools:\n")
		return l
	}
	l := list(tools)
	if len(l) > 4096 || !strings.Contains(l, "- big: 990 tools") || !strings.Contains(l, "- small: t0, t1") {
		t.Fatalf("%d bytes: %s", len(l), l)
	}
	if list(tools) != l {
		t.Fatal("list differs between builds")
	}
	tools = nil
	for i := range 1000 {
		tools = append(tools, s.tool(fmt.Sprintf("server-%d", i), "a", "x", true, ""))
	}
	tools = append(tools, s.tool("small", "t0", "x", true, ""))
	if l := list(tools); len(l) > 4096 || !strings.Contains(l, "more servers") {
		t.Fatalf("%d bytes: %s", len(l), l)
	}
}

func TestOnDemandHidesDeniedTools(t *testing.T) { // S68-5
	for _, rule := range []string{"mcp__github__drop", "mcp__GitHub__Drop", "mcp__github__dr*"} {
		s := &mcpServer{}
		tools := []runtime.ExternalTool{s.tool("github", "drop", "SECRET", true, ""), s.tool("github", "ping", "Ping", true, "")}
		tr, res := mcpRun(t, tools, func(tr *testRun) {
			tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{rule}}
			tr.cfg.Execution.PermissionMode = core.PermBypass
		},
			raw("c1", `{"server":"github"}`), raw("c2", `{"server":"github","tool":"drop"}`),
			raw("c3", `{"server":"github","tool":"drop","arguments":{}}`), call("c4", "mcp__github__drop", map[string]any{}))
		if strings.Contains(toolNamed(tr.script.requests[0], "mcp").Description, "drop") || strings.Contains(res[0], "drop") {
			t.Errorf("%s: denied tool listed: %s", rule, res[0])
		}
		for _, r := range res[1:] {
			if !strings.Contains(r, "unknown tool") || strings.Contains(r, "SECRET") {
				t.Errorf("%s: %s", rule, r)
			}
		}
		if len(s.calls) != 0 {
			t.Errorf("%s: ran %v", rule, s.calls)
		}
	}

	// Every tool denied, or mcp itself: nothing is offered or reachable.
	for _, rule := range []string{"mcp__github", "mcp__github__*", "mcp"} {
		s := &mcpServer{}
		tr, _ := mcpRun(t, []runtime.ExternalTool{s.tool("github", "ping", "Ping", true, "")}, func(tr *testRun) {
			tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{rule}}
		}, raw("c1", `{"server":"github","tool":"ping","arguments":{}}`), call("c2", "mcp__github__ping", map[string]any{}))
		if hasTool(tr.script.requests[0].Tools, "mcp") || len(s.calls) != 0 {
			t.Errorf("%s: offered, or ran %v", rule, s.calls)
		}
	}
}

func TestOnDemandChecksArguments(t *testing.T) { // S68-6
	s := &mcpServer{}
	tools := []runtime.ExternalTool{s.tool("github", "create_issue", "Create", true, issueSchema)}
	prefix := `{"server":"github","tool":"create_issue","arguments":`
	var calls []model.ToolCall
	bad := []string{`{}`, `{"title":1}`, `{"title":"a","n":"x"}`, `"text"`, `""`, `"[1]"`, `[1]`, `7`, `"{\"title\":2}"`}
	for i, a := range bad {
		calls = append(calls, raw(fmt.Sprint("b", i), prefix+a+`}`))
	}
	asked := false
	_, res := mcpRun(t, tools, func(tr *testRun) {
		tr.cfg.Execution.PermissionMode = core.PermManual
		tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
			asked = true
			return nil, runtime.ErrDeclined
		}
	}, calls...)
	if len(res) != len(bad) || asked {
		t.Fatalf("%d results, asked %v", len(res), asked)
	}
	for i, r := range res {
		if !strings.Contains(r, `"ok":false`) || !strings.Contains(r, `"input_schema"`) {
			t.Errorf("%s: %s", bad[i], r)
		}
	}
	if len(s.calls) != 0 {
		t.Fatalf("server called: %v", s.calls)
	}
	_, res = mcpRun(t, tools, nil, raw("c", prefix+`"{\"title\":\"ok\"}"}`))
	if len(s.calls) != 1 || s.calls[0] != `create_issue {"title":"ok"}` {
		t.Fatalf("%v %v", s.calls, res)
	}
}

func TestOnDemandUnknownAndAmbiguousNames(t *testing.T) { // S68-7
	s := &mcpServer{}
	dotted := s.tool("gh", "a.b", "Dotted", true, "") // the server also has "a b"
	dotted.Ambiguous = true
	tools := []runtime.ExternalTool{dotted, s.tool("gh", "ping", "Ping", true, ""), s.tool("my.srv", "x", "X", true, ""), s.tool("my_srv", "y", "Y", true, "")}
	cases := []struct{ args, want string }{
		{`{"server":"nope","tool":"ping","arguments":{}}`, "available: gh, my.srv, my_srv"},
		{`{"server":"GH","tool":"ping","arguments":{}}`, "unknown server"},
		{`{"server":"gh","tool":"pin","arguments":{}}`, "available: a_b, ping"},
		{`{"server":"gh","tool":"Ping","arguments":{}}`, "unknown tool"},
		{`{"server":"gh","tool":"a_b","arguments":{}}`, "ambiguous"},
		{`{"server":"gh","tool":"mcp__gh__a_b","arguments":{}}`, "ambiguous"},
		{`{"server":"my_srv","tool":"y","arguments":{}}`, "ambiguous"},
		{`{"server":"gh","arguments":{}}`, "tool is required"},
		{`{"tool":"ping","arguments":{}}`, "unknown server"},
		{`{"server":"gh","tool":"ping","arguments":{},"extra":1}`, "invalid arguments"},
		{`{"server":"gh","tool":"ping","arguments":{}} {}`, "not valid JSON"},
	}
	var calls []model.ToolCall
	for i, c := range cases {
		calls = append(calls, raw(fmt.Sprint("c", i), c.args))
	}
	calls = append(calls, call("direct", "mcp__gh__a_b", map[string]any{}))
	_, res := mcpRun(t, tools, nil, calls...)
	for i, c := range cases {
		if !strings.Contains(res[i], c.want) || !strings.Contains(res[i], `"ok":false`) {
			t.Errorf("%s: %s", c.args, res[i])
		}
	}
	if !strings.Contains(res[len(cases)], "ambiguous") {
		t.Errorf("direct call: %s", res[len(cases)])
	}
	if len(s.calls) != 0 {
		t.Fatalf("called %v", s.calls)
	}
	// The server's own spelling is unique.
	mcpRun(t, tools, nil, raw("c1", `{"server":"gh","tool":"a.b","arguments":{}}`), raw("c2", `{"server":"my.srv","tool":"x","arguments":{}}`))
	if len(s.calls) != 2 {
		t.Fatalf("called %v", s.calls)
	}
}

func TestOnDemandNeighbours(t *testing.T) { // S68-10
	s := &mcpServer{}
	tools := []runtime.ExternalTool{s.tool("github", "ping", "Ping", true, "")}
	tr, _ := mcpRun(t, tools, func(tr *testRun) { tr.cfg.Task.Metadata = map[string]string{"tools": "none"} },
		raw("c", `{"server":"github","tool":"ping","arguments":{}}`))
	if got := tr.script.requests[0].Tools; len(got) != 1 || got[0].Name != "mcp" || len(s.calls) != 1 {
		t.Fatalf("--tools none: %v %v", got, s.calls)
	}

	// The permission prompt tool may be on an on-demand server, and is told
	// the resolved name.
	var asked string
	approve := s.tool("perm", "approve", "Approve", true, "")
	approve.Call = func(_ context.Context, args json.RawMessage) (string, bool, error) {
		asked = string(args)
		return `{"behavior":"deny","message":"not today"}`, false, nil
	}
	s.calls = nil
	_, res := mcpRun(t, append(tools, approve), func(tr *testRun) {
		tr.cfg.Execution.PermissionMode = core.PermManual
		tr.cfg.Task.Metadata = map[string]string{"permission_prompt_tool": "mcp__perm__approve"}
	}, raw("c", `{"server":"github","tool":"ping","arguments":{}}`))
	if !strings.Contains(asked, `"tool_name":"mcp__github__ping"`) || !strings.Contains(res[0], "not today") || len(s.calls) != 0 {
		t.Fatalf("asked %s, result %v, calls %v", asked, res, s.calls)
	}
}

func TestOnDemandContextSaving(t *testing.T) { // acceptance: at least 90 %
	size := func(onDemand bool) int {
		s := &mcpServer{}
		var tools []runtime.ExternalTool
		for i := range 100 {
			tools = append(tools, s.tool("srv", fmt.Sprintf("do_thing_%d", i), strings.Repeat("What it does. ", 10), onDemand, issueSchema))
		}
		tr, _ := mcpRun(t, tools, nil, call("c", "bash", map[string]any{"command": "ls"}))
		for _, ev := range tr.events {
			if b, ok := ev.Data["breakdown"].(map[string]int); ok {
				return b["mcp_tools"]
			}
		}
		t.Fatal("no breakdown event")
		return 0
	}
	eager, lazy := size(false), size(true)
	if lazy == 0 || lazy*10 > eager {
		t.Fatalf("eager %d tokens, on demand %d", eager, lazy)
	}
}
