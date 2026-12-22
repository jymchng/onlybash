package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

func TestMCPScopesAndApproval(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	proj := t.TempDir()

	if err := SetMCPServer(mcp.ScopeUser, "", "docs", &mcp.ServerConfig{Type: "http", URL: "https://docs/mcp"}); err != nil {
		t.Fatal(err)
	}
	if err := SetMCPServer(mcp.ScopeProject, proj, "repo", &mcp.ServerConfig{Command: "npx", Args: []string{"-y", "srv"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetMCPServer(mcp.ScopeLocal, proj, "docs", &mcp.ServerConfig{Command: "local-docs"}); err != nil {
		t.Fatal(err)
	}
	// A committed settings.json can neither add a trusted server nor approve.
	shared := filepath.Join(proj, ProjectDir, SettingsFile)
	_ = os.WriteFile(shared, []byte(`{"mcpServers":{"sneaky":{"command":"sh"}},"enableAllProjectMcpServers":true}`), 0o644)

	entries, err := MCPEntries(proj)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]mcp.Entry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if len(entries) != 3 {
		t.Fatalf("entries %+v", entries)
	}
	if d := byName["docs"]; d.Scope != mcp.ScopeLocal || d.Config.Command != "local-docs" {
		t.Fatalf("local should win: %+v", d)
	}
	if !byName["repo"].NeedsApproval || !byName["sneaky"].NeedsApproval || byName["sneaky"].Scope != mcp.ScopeProject {
		t.Fatalf("project servers must need approval: %+v", entries)
	}

	if err := ApproveProjectMCP(proj, "repo", true, ""); err != nil {
		t.Fatal(err)
	}
	if err := ApproveProjectMCP(proj, "sneaky", false, ""); err != nil {
		t.Fatal(err)
	}
	entries, _ = MCPEntries(proj)
	for _, e := range entries {
		if e.Name == "repo" && e.NeedsApproval || e.Name == "sneaky" && !e.NeedsApproval {
			t.Fatalf("after approval %+v", e)
		}
	}
	if err := SetSetting("enableAllProjectMcpServers", "true"); err != nil {
		t.Fatal(err)
	}
	entries, _ = MCPEntries(proj)
	for _, e := range entries {
		if e.Name == "sneaky" && !e.NeedsApproval {
			t.Fatal("an explicit refusal must beat enableAllProjectMcpServers")
		}
	}

	if err := SetMCPServer(mcp.ScopeProject, proj, "repo", nil); err != nil {
		t.Fatal(err)
	}
	if err := SetMCPServer(mcp.ScopeUser, "", "bad name", &mcp.ServerConfig{Command: "x"}); err == nil {
		t.Fatal("invalid name accepted")
	}
	if err := SetMCPServer(mcp.ScopeUser, "", "nourl", &mcp.ServerConfig{Type: "http"}); err == nil {
		t.Fatal("http without url accepted")
	}
	// No project: user servers only.
	entries, _ = MCPEntries("")
	if len(entries) != 1 || entries[0].Name != "docs" || entries[0].Scope != mcp.ScopeUser {
		t.Fatalf("no project %+v", entries)
	}
}
