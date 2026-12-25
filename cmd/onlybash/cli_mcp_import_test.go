package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func withInput(t *testing.T, s string) {
	t.Helper()
	old := mcpInput
	mcpInput = strings.NewReader(s)
	t.Cleanup(func() { mcpInput = old })
}

func TestMCPAddJSONFromInputAndGet(t *testing.T) {
	configHome(t)
	withInput(t, `{"type":"ws","url":"ws://127.0.0.1:1/mcp?token=k1","headers":{"Authorization":"Bearer k2"}}`)
	if code, out, errb := run("mcp", "add-json", "-s", "user", "sock", "-"); code != exitOK || !strings.Contains(out, "Added ws MCP server") {
		t.Fatalf("%d %q %q", code, out, errb)
	}
	code, out, _ := run("mcp", "get", "sock")
	if code != exitOK || strings.Contains(out, "k1") || strings.Contains(out, "k2") || !strings.Contains(out, `"Authorization": "***"`) {
		t.Fatalf("%d %s", code, out)
	}
	if code, _, errb := run("mcp", "add", "-s", "user", "tracker", "--", "no-such-program", "--token", "k3"); code != exitOK {
		t.Fatal(errb)
	}
	if _, out, _ := run("mcp", "list"); strings.Contains(out, "k1") || strings.Contains(out, "k3") || !strings.Contains(out, "no-such-program --token ***") {
		t.Fatal(out)
	}
	if code, _, errb := run("mcp", "add", "-t", "ws", "other", "wss://x"); code != exitUsage || !strings.Contains(errb, "add-json other") {
		t.Fatalf("%d %q", code, errb)
	}
}

func TestMCPImportFromClaudeDesktop(t *testing.T) {
	_, project := configHome(t)
	file := filepath.Join(t.TempDir(), desktopFile)
	if err := os.WriteFile(file, []byte(`{"globalShortcut":"","mcpServers":{
		"files":{"command":"npx","args":["-y","files-server","--token","k1"]},
		"db":{"command":"db","env":{"DB_KEY":"k2"}}, "my notes":{"command":"notes"}, "other":{"command":"other"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errb := run("mcp", "add", "db", "echo"); code != exitOK {
		t.Fatal(errb)
	}
	names := func() string {
		entries, err := config.MCPEntries(project)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.Name)
		}
		return strings.Join(out, " ")
	}
	for answer, want := range map[string]int{"": exitOK, "none\n": exitOK, "4\n": exitError, "x\n": exitError} {
		withInput(t, answer)
		if code, out, errb := run("mcp", "add-from-claude-desktop", file); code != want || names() != "db" {
			t.Errorf("%q: %d %q %q, servers %s", answer, code, out, errb, names())
		}
	}
	withInput(t, "1, 2\n")
	code, out, errb := run("mcp", "add-from-claude-desktop", file)
	if code != exitOK || names() != "db db_1 files" || strings.Contains(out+errb, "k1") || !strings.Contains(errb, `"my notes" is left out`) {
		t.Fatalf("%d %q %q, servers %s", code, out, errb, names())
	}
	entries, _ := config.MCPEntries(project)
	if entries[1].Config.Env["DB_KEY"] != "k2" || strings.Join(entries[2].Config.Args, " ") != "-y files-server --token k1" {
		t.Errorf("%+v", entries)
	}

	env := map[string]string{"APPDATA": "R"}
	get := func(k string) string { return env[k] }
	if p, err := desktopSettings("darwin", "H", get); err != nil || p != filepath.Join("H", "Library", "Application Support", "Claude", desktopFile) {
		t.Error(p, err)
	}
	if p, err := desktopSettings("windows", "H", get); err != nil || p != filepath.Join("R", "Claude", desktopFile) {
		t.Error(p, err)
	}
	if _, err := desktopSettings("linux", "H", get); err == nil || !strings.Contains(err.Error(), "name the file") {
		t.Error(err)
	}
}

func TestMCPServe(t *testing.T) {
	configHome(t)
	in, w := io.Pipe()
	old := mcpInput
	mcpInput = in
	t.Cleanup(func() { mcpInput = old })
	go func() {
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
		_ = w.Close()
	}()
	code, out, errb := run("mcp", "serve")
	if code != exitOK || strings.Count(out, "\n") != 2 || !strings.Contains(out, `"name":"bash"`) || !strings.Contains(out, `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("%d %q %q", code, out, errb)
	}
}
