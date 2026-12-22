package runtime_test

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// An agent file's tools (PRD-066) bind on-demand MCP tools (PRD-068) by
// their real name: one it leaves out is neither named nor callable.
func TestAgentToolsBindOnDemandMCP(t *testing.T) {
	t.Parallel()
	srv := &mcpServer{}
	tools := []runtime.ExternalTool{srv.tool("gh", "list", "List", true, ""), srv.tool("gh", "remove", "Remove", true, "")}
	tr, got := mcpRun(t, tools, func(tr *testRun) {
		tr.cfg.Task.Metadata = map[string]string{runtime.AgentToolsKey: "mcp__gh__list"}
		tr.cfg.Execution.PermissionMode = core.PermBypass
	}, raw("c1", `{"server":"gh","tool":"remove","arguments":{}}`), call("c2", "mcp__gh__remove", map[string]any{}), raw("c3", `{"server":"gh","tool":"list","arguments":{}}`))
	if len(srv.calls) != 1 || srv.calls[0] != "list {}" {
		t.Fatalf("ran %v, results %v", srv.calls, got)
	}
	if strings.Contains(toolsJSON(t, tr.script.requests[0]), "remove") {
		t.Fatal("the model is told about a tool the agent may not use")
	}
}
