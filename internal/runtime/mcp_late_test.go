package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A server that was not there when the turn began comes into it (card #471).
func TestALateServerJoinsTheTurn(t *testing.T) {
	run := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "true"})), textTurn("ok", model.Usage{}))
	run.cfg.MCPServers = []runtime.MCPServer{{Name: "db", Starting: true}}
	run.cfg.MCPArrived = func() bool { return len(run.script.requests) == 1 }
	run.cfg.MCPAgain = func(context.Context) runtime.MCPNow {
		return runtime.MCPNow{Servers: []runtime.MCPServer{{Name: "db"}}, Tools: []runtime.ExternalTool{{
			Schema: model.ToolSchema{Name: "mcp__db__query", Parameters: map[string]any{"type": "object"}}, Server: "db",
			Call: func(context.Context, json.RawMessage) (string, bool, error) { return "", false, nil }}}}
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"MCP server db is still starting", "MCP server db is connected."} {
		req := run.script.requests[i]
		if last := req.Messages[len(req.Messages)-1].Reminder; !strings.Contains(last, want) {
			t.Errorf("request %d does not say %q: %q", i, want, last)
		}
		has := false
		for _, s := range req.Tools {
			has = has || s.Name == "mcp__db__query"
		}
		if has != (i == 1) {
			t.Errorf("request %d has the tool: %v", i, has)
		}
	}
}
