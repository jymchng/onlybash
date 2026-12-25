package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// undecided are tools of a server that says nothing about loading, of about
// bytes bytes, and one that is always sent.
func undecided(s *mcpServer, bytes int) []runtime.ExternalTool {
	small := s.tool("github", "create_issue", strings.Repeat("d", bytes), false, issueSchema)
	small.MayDefer = true
	return []runtime.ExternalTool{small, s.tool("core", "always", "Always", false, "")}
}

func TestToolSearchDecidesByShare(t *testing.T) {
	for _, c := range []struct {
		value         string
		bytes, window int
		deny          string
		named         bool
	}{
		{"", 10, 1_000_000, "", true},
		{"auto", 81_000, 200_000, "", true},
		{"auto", 81_000, 1_000_000, "", false},
		{"auto", 81_000, 0, "", true}, // window unknown: 200,000
		{"auto", 78_000, 200_000, "", false},
		{"auto:5", 41_000, 200_000, "", true},
		{"auto:0", 10, 200_000, "", true},
		{"auto:x", 10, 200_000, "", true}, // not readable: as unset
		{"true", 10, 200_000, "", true},
		{"FALSE", 81_000, 200_000, "", false},
		{"true", 10, 200_000, "ToolSearch", false},
		{"true", 10, 200_000, "mcp", false},
		{"true", 10, 200_000, "mcp__github__create_issue", false},
	} {
		t.Setenv("ENABLE_TOOL_SEARCH", c.value)
		tr, _ := mcpRun(t, undecided(&mcpServer{}, c.bytes), func(tr *testRun) {
			tr.cfg.ContextWindow = c.window
			if c.deny != "" {
				tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{c.deny}}
			}
		})
		tools := tr.script.requests[0].Tools
		if hasTool(tools, "mcp") != c.named || hasTool(tools, "mcp__github__create_issue") == (c.named || strings.HasPrefix(c.deny, "mcp__")) || !hasTool(tools, "mcp__core__always") {
			t.Errorf("%+v: %s", c, toolsJSON(t, tr.script.requests[0]))
		}
	}
}

func TestToolSearchStaysForAConversation(t *testing.T) {
	t.Setenv("ENABLE_TOOL_SEARCH", "auto")
	s := &mcpServer{}
	tr, _ := mcpRun(t, undecided(s, 81_000), nil, raw("c", `{"server":"github","tool":"create_issue","arguments":{"title":"x"}}`))
	if len(s.calls) != 1 || !hasTool(tr.script.requests[0].Tools, "mcp") {
		t.Fatalf("called %v", s.calls)
	}
	// The server has less to offer now, or the model a larger window.
	next := newTestRun(t, textTurn("done", model.Usage{InputTokens: 1}))
	path := next.cfg.TranscriptPath
	next.cfg = tr.cfg
	next.cfg.Provider, next.cfg.ExternalTools = next.script, undecided(s, 100)
	if _, err := next.engine.Run(context.Background(), next.cfg); err != nil {
		t.Fatal(err)
	}
	if !hasTool(next.script.requests[0].Tools, "mcp") {
		t.Fatal("the tools changed within a conversation")
	}
	// A copy of it starts with the same tools.
	from, to := filepath.Dir(filepath.Dir(tr.cfg.TranscriptPath)), filepath.Dir(filepath.Dir(path))
	if err := runtime.ForkTranscript(nil, from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, "memory", "mcp-on-demand")); err != nil {
		t.Fatal(err)
	}
}

func TestModelHearsOfAMissingServerOnce(t *testing.T) {
	gone := []runtime.MCPServer{{Name: "files"}, {Name: "github", Missing: "it did not start in time"}}
	line := "MCP server github is not connected: it did not start in time."
	run := newTestRun(t,
		toolTurn(call("a", "bash", map[string]any{"command": "ls"})),
		textTurn("one", model.Usage{InputTokens: 1}), textTurn("two", model.Usage{InputTokens: 1}),
		textTurn("three", model.Usage{InputTokens: 1}))
	turn := func(list []runtime.MCPServer) string {
		run.cfg.MCPServers = list
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		var all strings.Builder
		for _, m := range run.script.requests[len(run.script.requests)-1].Messages {
			all.WriteString(m.Reminder)
		}
		return all.String()
	}
	for i, list := range [][]runtime.MCPServer{gone, gone, {{Name: "files"}, {Name: "github"}}} {
		got := turn(list)
		if strings.Count(got, line) != 1 || strings.Contains(got, "server files") || strings.Contains(got, "github is connected again") != (i == 2) {
			t.Fatalf("turn %d: %s", i, got)
		}
	}
	// With --system-prompt the line is all that comes.
	own := newTestRun(t, textTurn("one", model.Usage{InputTokens: 1}))
	own.cfg.MCPServers, own.cfg.Task.Metadata = gone, map[string]string{"system_prompt": "You are a pirate."}
	if _, err := own.engine.Run(context.Background(), own.cfg); err != nil {
		t.Fatal(err)
	}
	if got := own.script.requests[0].Messages[0].Reminder; !strings.Contains(got, line) || strings.Contains(got, "Budget") {
		t.Fatalf("with --system-prompt: %q", got)
	}
	// A call to it through mcp says why too.
	s := &mcpServer{}
	_, res := mcpRun(t, []runtime.ExternalTool{s.tool("docs", "a", "A", true, "")}, func(tr *testRun) { tr.cfg.MCPServers = gone }, raw("c", `{"server":"github"}`))
	if !strings.Contains(res[0], "not connected: github, it did not start in time") {
		t.Fatal(res)
	}
}

// Deny and ask rules hold for a tool that is loaded when needed as for the
// others: for the tool, its server and one parameter, in every mode.
func TestRulesHoldForToolsLoadedWhenNeeded(t *testing.T) {
	for _, rule := range []string{"mcp__github__create_issue(title:Acme*)", "mcp__github__create_issue", "mcp__github__*", "mcp__github"} {
		for _, mode := range []core.PermissionMode{core.PermManual, core.PermBypass} {
			for _, deny := range []bool{true, false} {
				var got [2][2]int // tools whole and by name: calls that ran, questions
				for i, search := range []string{"false", "true"} {
					t.Setenv("ENABLE_TOOL_SEARCH", search)
					s, a := &mcpServer{}, &asker{replies: []string{"No", "No"}}
					calls := []model.ToolCall{call("a", "mcp__github__create_issue", map[string]any{"title": "acme one"}), call("b", "mcp__github__create_issue", map[string]any{"title": "mine"})}
					if i == 1 {
						calls = []model.ToolCall{raw("a", `{"server":"github","tool":"create_issue","arguments":{"title":"acme one"}}`), raw("b", `{"server":"github","tool":"create_issue","arguments":{"title":"mine"}}`)}
					}
					mcpRun(t, undecided(s, 10), func(tr *testRun) {
						tr.cfg.Execution.PermissionMode, tr.cfg.Modes = mode, runtime.NewModes()
						tr.cfg.Rules = &runtime.PermissionRules{Ask: []string{rule}}
						if deny {
							tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{rule}}
						}
						a.set(&tr.cfg)
					}, calls...)
					got[i] = [2]int{len(s.calls), len(a.asked)}
				}
				if got[0] != got[1] || got[1][0] == 2 {
					t.Errorf("%s, deny %v, %s: whole %v, by name %v", rule, deny, mode, got[0], got[1])
				}
			}
		}
	}
}
