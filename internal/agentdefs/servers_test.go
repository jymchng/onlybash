package agentdefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #433: servers written out in mcpServers, beside names.
func TestServersWrittenOut(t *testing.T) {
	t.Parallel()
	for front, want := range map[string]string{
		"mcpServers:\n  - gh:\n      type: stdio\n      command: npx\n      args: [\"-y\", \"x@1\"]\n  - slack\n": "slack|npx -y x@1",
		"mcpServers:\n  gh:\n    command: x\n":  "|x",
		"mcpServers:\n  - {gh: {command: x}}\n": "|x",
	} {
		d, err := Parse(file("x", front))
		if got := strings.Join(d.MCPServers, ",") + "|" + strings.Join(append([]string{d.Servers["gh"].Command}, d.Servers["gh"].Args...), " "); err != nil || got != want || len(d.Warnings) > 0 {
			t.Errorf("%q: %q %q %v", front, got, d.Warnings, err)
		}
	}
	// What cannot be read starts nothing, and the others stay.
	d, err := Parse(file("x", "mcpServers:\n  - bad name: {command: x}\n  - empty: {}\n  - far: {url: \"https://x\", auth: oauth}\n  - ok: {command: x}\n"))
	if err != nil || len(d.Servers) != 1 || len(d.Warnings) != 3 {
		t.Errorf("%+v %v", d, err)
	}
	if d, err := Parse(file("x", "mcpServers:\n  - gh: &a\n      command: x\n")); err != nil || len(d.Servers) > 0 || len(d.Warnings) != 1 {
		t.Errorf("%+v %v", d, err)
	}
	set := ParseJSON(`{"x":{"description":"d","background":true,"mcpServers":["s",{"gh":{"command":"x"}}]},"y":{"description":"d","mcpServers":{"gh":{"command":"y"}}}}`)
	if len(set.Definitions) != 2 || set.Definitions[0].Servers["gh"].Command != "x" || set.Definitions[0].MCPServers[0] != "s" || set.Definitions[1].Servers["gh"].Command != "y" || len(set.Definitions[0].Warnings) > 0 {
		t.Errorf("%+v", set)
	}
}

// A plugin's agent brings no server.
func TestPluginAgentHasNoServers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.md"), []byte(file("x", "mcpServers:\n  - gh: {command: x}\n  - slack\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	set := Discover([]Root{{Dir: dir, Scope: ScopePlugin, Prefix: "p:", Files: []string{"x.md"}}})
	if d := set.Definitions[0]; len(d.Servers) > 0 || len(d.MCPServers) != 1 || len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], "plugin") {
		t.Errorf("%+v", d)
	}
}
