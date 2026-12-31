package main

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

// Adding a name again in the same scope changes nothing and says how to
// replace the server, and a name of several scopes is not removed by chance,
// as in Claude Code.
func TestMCPNameTwice(t *testing.T) {
	_, project := configHome(t)
	do := func(code int, words string, args ...string) {
		t.Helper()
		got, out, errOut := run(append([]string{"mcp"}, args...)...)
		if got != code || !strings.Contains(out+errOut, words) {
			t.Errorf("%v: exit %d, want %d with %q:\n%s%s", args, got, code, words, out, errOut)
		}
	}
	has := func(scope mcp.Scope, command string) {
		t.Helper()
		if c, _ := config.MCPServerIn(scope, project, "db"); c.Command != command {
			t.Errorf("%s has %q, want %q", scope, c.Command, command)
		}
	}
	for _, scope := range []mcp.Scope{mcp.ScopeLocal, mcp.ScopeUser, mcp.ScopeProject} {
		s := string(scope)
		do(exitOK, "Added", "add", "-s", s, "db", "first-"+s)
		do(exitError, "onlybash mcp remove -s "+s+" db", "add", "-s", s, "db", "second")
		do(exitError, "nothing was added", "add-json", "-s", s, "db", `{"command":"third"}`)
		has(scope, "first-"+s)
	}
	do(exitError, "-s local, -s user, -s project", "remove", "db")
	has(mcp.ScopeLocal, "first-local")
	do(exitOK, "local scope", "remove", "-s", "local", "db")
	do(exitOK, "project scope", "remove", "-s", "project", "db")
	do(exitOK, "user scope", "remove", "db") // only one is left
	do(exitError, "no server named", "remove", "db")
	do(exitError, "no server named", "remove", "-s", "user", "db")
	do(exitOK, "Added", "add", "db", "again")
}
