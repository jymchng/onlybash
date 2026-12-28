package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestNeedsPerson(t *testing.T) {
	for meta, want := range map[string]bool{
		"": false, `{}`: false, `{"anthropic/requiresUserInteraction":true}`: true,
		`{"anthropic/requiresUserInteraction":false}`: false, `{"anthropic/requiresUserInteraction":"yes"}`: false,
	} {
		if got := (&Tool{Meta: json.RawMessage(meta)}).NeedsPerson(); got != want {
			t.Errorf("%s: %v", meta, got)
		}
	}
}

// One server with Claude Code's "scopes" must not cost a project the others.
func TestScopesAsText(t *testing.T) {
	dir := t.TempDir()
	const file = `{"mcpServers":{"other":{"command":"x"},
		"text":{"type":"http","url":"https://a.example","oauth":{"clientId":"c","scopes":"read  write"}},
		"list":{"type":"http","url":"https://b.example","oauth":{"scopes":["read","write"]}}}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	servers, err := ReadProjectFile(dir)
	if err != nil || len(servers) != 3 {
		t.Fatalf("%d servers, %v", len(servers), err)
	}
	for _, name := range []string{"text", "list"} {
		if o := servers[name].OAuth; o == nil || !slices.Equal(o.Scopes, []string{"read", "write"}) {
			t.Errorf("%s: %+v", name, o)
		}
	}
}

// A server knows the project's folder, also one that starts in another.
func TestServerKnowsTheProject(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	e := stdioEntry(t)
	e.Config.Cwd, e.Config.Env = t.TempDir(), map[string]string{"ONLYBASH_FAKE_MCP": "env"}
	m := &Manager{Timeout: 10 * time.Second}
	defer m.Close()
	tools, st := m.Tools(context.Background(), []Entry{e}, project)
	if len(tools) == 0 {
		t.Fatalf("%+v", st)
	}
	if got := tools[0].Tool.Description; got != project+"|"+project {
		t.Errorf("the server was told %q, not %q", got, project)
	}
}
