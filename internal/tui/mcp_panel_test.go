package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/mcp"
)

// A server that is slow does not hold up the panel, which asks again until it
// is there or has failed (card #471).
func TestMCPPanelFollowsASlowServer(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openMCPSheet()
	list := func(state string) mcpLoadedMsg {
		return mcpLoadedMsg{startup: true, list: &client.MCPList{Servers: []mcp.Status{{Name: "slow", Scope: mcp.ScopeUser, State: state, Transport: "stdio", Target: "slow-mcp", Error: "exit 1"}}}}
	}
	msg := list(mcp.StateStarting)
	msg.show, msg.startup = true, false
	next, again := m.Update(msg)
	m = next.(model)
	if v := m.View(); !strings.Contains(v, "◌ slow") || !strings.Contains(v, "starting…") || again == nil {
		t.Fatalf("asks again: %v\n%s", again != nil, v)
	}
	before := len(m.history)
	next, again = m.Update(list(mcp.StateStarting))
	m = next.(model)
	if again == nil || len(m.history) != before {
		t.Errorf("asks again: %v; said %q", again != nil, m.history[before:])
	}
	next, again = m.Update(list(mcp.StateFailed))
	m = next.(model)
	if v := m.View(); again != nil || !strings.Contains(v, "✘ slow") || len(m.history) != before+1 {
		t.Errorf("asks again: %v; said %q\n%s", again != nil, m.history[before:], v)
	}
}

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

func TestMCPNamesUnsetVariables(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 60, 40
	m.openMCPSheet()
	list := &client.MCPList{Servers: []mcp.Status{{Name: "docs", Scope: mcp.ScopeUser, State: mcp.StateConnected, Transport: "stdio", Target: "docs-mcp", Unset: []string{"DOCS_DIR"}, HeldBack: []string{"NPM_TOKEN"}}}}
	m.applyMCP(mcpLoadedMsg{show: true, list: list})
	if v := m.View(); !strings.Contains(v, "0 tools · not set: DOCS_DIR") {
		t.Errorf("list:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	if v := m.View(); !strings.Contains(v, "Warning: not set: DOCS_DIR.") || !strings.Contains(v, "Warning: held back: NPM_TOKEN.") || !strings.Contains(v, ":-value}") {
		t.Errorf("page:\n%s", v)
	}
	if v := renderMCPList(m.styles, list, 60); !strings.Contains(v, "not set: DOCS_DIR") || !strings.Contains(v, "held back: NPM_TOKEN") {
		t.Errorf("reply:\n%s", v)
	}
}
