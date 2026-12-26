package config

import (
	"encoding/json"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

// The key of every built-in provider is one that no MCP server gets by its name.
func TestProviderKeysAreHeldBackFromMCPServers(t *testing.T) {
	var s Settings
	if err := json.Unmarshal(builtinProviders, &s); err != nil || len(s.Providers) == 0 {
		t.Fatal(err)
	}
	for name, p := range s.Providers {
		for _, v := range p.APIKeyEnv {
			if !mcp.HeldBack(v, "") {
				t.Errorf("%s: %s", name, v)
			}
		}
	}
}
