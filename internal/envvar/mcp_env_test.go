package envvar

import (
	"slices"
	"testing"
)

func TestEnvironmentOfMCPServers(t *testing.T) {
	env := []string{"PATH=/bin", "Path=C:\\", "LC_ALL=C", "DEPLOY_TOKEN=x", "PATHOLOGY=x", "ONLYBASH_API_TOKEN=x", "OTEL_X=y"}
	t.Setenv(MCPAllowlistEnv, "")
	if got := ForMCP(slices.Clone(env)); !slices.Equal(got, env[:6]) {
		t.Errorf("as it is: %v", got)
	}
	t.Setenv(MCPAllowlistEnv, "1")
	if got := ForMCP(slices.Clone(env)); !slices.Equal(got, env[:3]) {
		t.Errorf("with the list: %v", got)
	}
}
