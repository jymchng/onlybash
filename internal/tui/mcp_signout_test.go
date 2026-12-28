package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

// Signing out says that a client secret went with the token.
func TestMCPSignOutDeletesTheClientSecret(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	entry := mcp.ServerConfig{URL: "https://mcp.example.com/mcp", OAuth: &mcp.OAuthConfig{ClientID: "me"}}
	if err := config.SetMCPServer(mcp.ScopeUser, "", "own", &entry); err != nil {
		t.Fatal(err)
	}
	if err := mcp.StoreClientSecret(config.Home(), "own", &entry, "s3cret"); err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openMCPSheet()
	msg := m.mcpSignOut(mcp.Status{Name: "own"})()
	mm, _ := m.Update(msg)
	said := strings.Join(mm.(model).history, "")
	if mcp.HasClientSecret(config.Home(), "own", &entry) || !strings.Contains(said, "Its client secret is deleted too") || strings.Contains(said, "s3cret") {
		t.Errorf("%+v: %s", msg, said)
	}
}
