package envvar

import (
	"os"
	"slices"
	"testing"
)

// docs/env-vars.md is generated from the registry and Claude Code's list;
// UPDATE_DOCS=1 rewrites it.
func TestEnvDocs(t *testing.T) {
	want := Doc()
	const path = "../../docs/env-vars.md"
	if os.Getenv("UPDATE_DOCS") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("docs/env-vars.md is out of date: UPDATE_DOCS=1 go test ./internal/envvar -run TestEnvDocs")
	}
}

// Every Claude Code name the registry claims is in Claude Code's list, and
// no OnlyBash variable is listed twice.
func TestRegistry(t *testing.T) {
	cc := ClaudeCodeNames()
	if len(cc) < 300 {
		t.Fatalf("Claude Code list has %d names", len(cc))
	}
	names := map[string]bool{}
	for _, name := range cc {
		if names[name] {
			t.Errorf("%s is twice in Claude Code's list", name)
		}
		names[name] = true
	}
	seen := map[string]bool{}
	for _, v := range Vars {
		if v.ClaudeCode != "" && !slices.Contains(cc, v.ClaudeCode) {
			t.Errorf("%s: %s is not a Claude Code variable", v.Name, v.ClaudeCode)
		}
		if seen[v.Name] {
			t.Errorf("%s listed twice", v.Name)
		}
		seen[v.Name] = true
	}
}
