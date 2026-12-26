package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/mcp"
)

func TestMCPPanel(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openMCPSheet()
	if v := m.View(); !strings.Contains(v, "MCP servers") || !strings.Contains(v, "Checking servers…") {
		t.Fatalf("loading:\n%s", v)
	}
	m.applyMCP(mcpLoadedMsg{show: true, list: &client.MCPList{Servers: []mcp.Status{
		{Name: "search", Scope: mcp.ScopeUser, State: mcp.StateFailed, Transport: "stdio", Target: "search-mcp", Error: "exit 1"},
		{Name: "calc", Scope: mcp.ScopeProject, State: mcp.StateConnected, Transport: "stdio", Target: "calc-mcp", Tools: []string{"add"}},
		{Name: "docs", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval, Transport: "http", Target: "https://example.test/mcp"},
	}}})
	v := m.View()
	for _, w := range []string{"3 servers", "Project MCPs (.mcp.json, agent files)", "❯ ✔ calc     1 tool", "⚠ docs     needs approval", "User MCPs", "✘ search   failed", "enter to view · esc to close"} {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kDown, kEnter)
	v = m.View()
	for _, w := range []string{"docs", "MCP server", "Status:", "needs-approval", "URL:", "https://example.test/mcp", "❯ Approve in this project", "Deny in this project", "Back"} {
		if !strings.Contains(v, w) {
			t.Fatalf("page missing %q:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kEsc, kUp, kEnter, kEnter)
	if v := m.View(); !strings.Contains(v, "Tools") || !strings.Contains(v, "mcp__calc__add") {
		t.Fatalf("tools:\n%s", v)
	}
	m = pressKeys(t, m, kEsc, kEsc, kEsc)
	if m.mcpPanel != nil {
		t.Fatal("still open")
	}
}

// What an approval covers is on the page, however narrow it is.
func TestMCPPageShowsWhole(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.mcpPanel = &mcpSheet{page: "agent:a:db"}
	v := m.renderMCPPage(mcp.Status{Name: "agent:a:db", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval, Transport: "stdio", Target: "python3 " + strings.Repeat("x", 80) + " --more",
		Whole: "{\n  \"args\": \"" + strings.Repeat("x", 80) + " --more\",\n  \"env\": {\"NODE_OPTIONS\": \"y\"}\n}"}, 60)
	for _, w := range []string{"You would approve:", "--more", "NODE_OPTIONS"} {
		if !strings.Contains(v, w) {
			t.Errorf("no %q in\n%s", w, v)
		}
	}
}
