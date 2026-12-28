package main

import (
	"os"
	"strings"
	"testing"
)

// --help after a subcommand explains it and does nothing: `config providers
// --help` listed the providers, `config unset --help` removed a key of that
// name, `mcp approve --help` looked for a server of that name (card #478).
func TestSubcommandHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, line := range []string{
		"config providers", "config init", "config env", "config set", "config unset", "config get", "config check", "config path", "config add-provider",
		"mcp list", "mcp get", "mcp add", "mcp add-json", "mcp add-from-claude-desktop", "mcp serve", "mcp remove", "mcp approve", "mcp deny", "mcp login", "mcp logout",
		"auth status", "auth login", "auth logout", "skills list", "skills path", "completion", "version", "changelog", "update",
	} {
		for _, flag := range []string{"--help", "-h"} {
			code, out, errb := run(append(strings.Fields(line), flag)...)
			said := out + errb
			if code != exitOK || !strings.Contains(strings.ToLower(said), "usage") || !strings.Contains(said, "onlybash "+strings.Fields(line)[0]) {
				t.Errorf("%s %s: exit %d\n%.300s", line, flag, code, said)
			}
		}
	}
	if files, _ := os.ReadDir(home); len(files) > 0 {
		t.Errorf("asking for help wrote %v", files)
	}
	// Behind a name it belongs to the server's command.
	if h := sharedHelp("mcp", []string{"add", "files", "npx", "--help"}); h != "" {
		t.Errorf("mcp add NAME COMMAND --help was answered: %.60s", h)
	}
}
