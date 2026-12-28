package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/mcp"
)

func TestMCPNamesToolProblems(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 60, 60
	m.openMCPSheet()
	problems := []string{"one: its input schema is not an object", "2: x", "3: x", "4: x", "5: x", "6: x", "7: x"}
	list := &client.MCPList{Servers: []mcp.Status{{Name: "odd", Scope: mcp.ScopeUser, State: mcp.StateConnected, Transport: "stdio", Target: "odd-mcp", Tools: []string{"good"}, ToolProblems: problems}}}
	m.applyMCP(mcpLoadedMsg{show: true, list: list})
	if v := m.View(); !strings.Contains(v, "1 tool · 7 tool problems") {
		t.Errorf("list:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	if v := m.View(); !strings.Contains(v, "Tool one: its input schema is not an object") || !strings.Contains(v, "and 2 more: onlybash mcp get odd") || strings.Contains(v, "6: x") {
		t.Errorf("page:\n%s", v)
	}
	if v := renderMCPList(m.styles, list, 60); !strings.Contains(v, "7 tool problems") {
		t.Errorf("reply:\n%s", v)
	}
}
