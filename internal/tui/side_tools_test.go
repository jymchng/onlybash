package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/test/lab"
)

// toolCaller calls the MCP tool whenever a person asks, offered or not.
type toolCaller struct{ *llm.Script }

func (c toolCaller) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	res, err := c.Script.Complete(ctx, req)
	if err == nil && req.Messages[len(req.Messages)-1].Role == llm.RoleUser {
		res = &llm.Response{Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "mcp__srv__t", Arguments: "{}"}}}}
	}
	return res, err
}

// /btw and /recap have no tools, also none of an MCP server that a rule
// allows.
func TestSideQuestionsHaveNoTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	servers, calls := lab.ToolServer(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model = "fake", "fake-1"
	script := toolCaller{llm.NewScript()}
	srv, err := server.New(context.Background(), cfg, server.Options{Version: "side-test", Provider: script, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	ts := lab.Serve(t, srv.Handler())
	t.Cleanup(func() { _ = srv.Close() })
	c := client.New(ts.URL)
	m := gateTUI(t, c, gateAgent(t, c, "main", "fake-1", "fake"), ".")
	m.opts.MCPConfig, m.opts.Permission = servers, core.PermManual
	m.opts.AllowedTools = []string{"mcp__srv__t"}
	offered := func() bool {
		reqs := script.Requests()
		return slices.ContainsFunc(reqs[len(reqs)-1].Tools, func(d llm.ToolSchema) bool { return strings.HasPrefix(d.Name, "mcp") })
	}
	m = clearTurn(t, c, m, "call it")
	if !offered() || calls.Load() != 1 {
		t.Fatalf("the turn itself: offered %v, ran %d times", offered(), calls.Load())
	}
	for name, question := range map[string]string{"/btw": "call it aside", "/recap": client.RecapPrompt} {
		_, _ = m.answerAside(t.Context(), question)()
		if offered() || calls.Load() != 1 {
			t.Errorf("%s: offered %v, ran %d times", name, offered(), calls.Load()-1)
		}
	}
}
