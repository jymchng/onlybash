package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const fakeEnv = "ONLYBASH_TEST_LSP"

// TestMain is a language server when a test starts this program as one.
func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) != "" {
		serve(os.Stdin, os.Stdout)
		return
	}
	firstWait = 300 * time.Millisecond
	os.Exit(m.Run())
}

// serve answers from the text it was sent, so a test sees what it knows.
func serve(in io.Reader, out io.Writer) {
	r := bufio.NewReader(in)
	var mu sync.Mutex
	send := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		data, _ := json.Marshal(m)
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(data), data)
	}
	var read atomic.Bool
	docs, setting, events, busy := map[string]string{}, "none", 0, 1
	for {
		size := 0
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line = strings.TrimSpace(line); line == "" {
				break
			}
			_, _ = fmt.Sscanf(line, "Content-Length: %d", &size)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return
		}
		var m struct {
			ID     any             `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Params struct {
				TextDocument struct{ URI, Text string } `json:"textDocument"`
				Position     position                   `json:"position"`
				Changes      []any                      `json:"changes"`
				Content      []struct{ Text string }    `json:"contentChanges"`
				Query        string                     `json:"query"`
				Item         symbol                     `json:"item"`
			} `json:"params"`
		}
		_ = json.Unmarshal(data, &m)
		uri := m.Params.TextDocument.URI
		reply := func(v any) { send(map[string]any{"id": m.ID, "result": v}) }
		at := func(line int) map[string]any {
			return map[string]any{"start": map[string]any{"line": line, "character": 0}}
		}
		switch m.Method {
		case "":
			setting = string(m.Result)
		case "initialize":
			if os.Getenv(fakeEnv) == "slow" {
				time.Sleep(time.Hour)
			}
			reply(map[string]any{"capabilities": map[string]any{}})
		case "initialized":
			send(map[string]any{"id": "c1", "method": "workspace/configuration", "params": map[string]any{"items": []any{map[string]any{"section": "a.b"}}}})
		case "textDocument/didOpen":
			docs[uri] = m.Params.TextDocument.Text
			if events == 0 { // it reads the project for a moment
				at := func(kind string) {
					send(map[string]any{"method": "$/progress", "params": map[string]any{"token": 1, "value": map[string]any{"kind": kind}}})
				}
				at("begin")
				go func() {
					time.Sleep(time.Second / 2)
					read.Store(true)
					at("end")
				}()
			}
		case "textDocument/didChange":
			docs[uri] = m.Params.Content[0].Text
		case "workspace/didChangeWatchedFiles":
			events += len(m.Params.Changes)
		case "textDocument/hover":
			if strings.Contains(docs[uri], "crash") {
				fmt.Fprintln(os.Stderr, "it hurts")
				os.Exit(3)
			}
			reply(map[string]any{"contents": map[string]any{"kind": "plaintext", "value": fmt.Sprintf("%q at %d, setting %s, %d changed", docs[uri], m.Params.Position.Character, setting, events)}})
		case "textDocument/definition": // busy once, and then one link
			if busy > 0 {
				busy--
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32801, "message": "content modified"}})
				continue
			}
			reply([]any{map[string]any{"targetUri": uri, "targetSelectionRange": at(1)}})
		case "textDocument/references":
			if !read.Load() {
				reply([]any{})
				continue
			}
			other := strings.Replace(uri, "a.x", "secret.x", 1)
			reply([]any{map[string]any{"uri": uri, "range": at(0)}, map[string]any{"uri": other, "range": at(0)}})
		case "textDocument/implementation":
			reply(nil)
		case "textDocument/documentSymbol":
			reply([]any{map[string]any{"name": "T", "kind": 23, "selectionRange": at(0), "children": []any{map[string]any{"name": "F", "kind": 6, "selectionRange": at(1)}}}})
		case "workspace/symbol":
			reply([]any{map[string]any{"name": m.Params.Query, "kind": 12, "containerName": "p", "location": map[string]any{"uri": uri2(docs), "range": at(1)}}})
		case "textDocument/prepareCallHierarchy":
			reply([]any{map[string]any{"name": "F", "uri": uri, "selectionRange": at(1)}})
		case "callHierarchy/incomingCalls":
			reply([]any{map[string]any{"from": map[string]any{"name": "caller of " + m.Params.Item.Name, "kind": 12, "uri": m.Params.Item.URI, "selectionRange": at(0)}}})
		case "shutdown":
			reply(nil)
		case "exit":
			return
		}
	}
}

func uri2(docs map[string]string) string {
	for uri := range docs {
		return uri
	}
	return ""
}

func server(t *testing.T, extra string) *Server {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command, _ := json.Marshal(exe)
	s, err := Parse("fake", json.RawMessage(`{"command":"x","extensionToLanguage":{".x":"ex"},"settings":{"a":{"b":5}},"env":{"`+fakeEnv+`":"1"}`+extra+`}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(command, &s.Command)
	return s
}

func TestAsk(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.x")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.x", "type T\n\tü F()\n")
	write("secret.x", "hush\n")
	m := &Manager{Env: os.Environ}
	defer m.Close()
	srv := server(t, "")
	ask := func(q Query) string {
		t.Helper()
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		q.Root, q.Path, q.Text = root, path, string(text)
		q.Hidden = func(p string) bool { return filepath.Base(p) == "secret.x" }
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		got, err := m.Ask(ctx, srv, q)
		if err != nil {
			return "error: " + err.Error()
		}
		return got
	}
	for _, c := range []struct {
		q    Query
		want string
	}{
		{Query{Operation: References, Line: 2, Symbol: "F"}, "a.x:1: type T\n1 in files that a permission rule keeps from you"},
		{Query{Operation: Definition, Line: 2, Symbol: "F"}, "a.x:2: ü F()"},
		{Query{Operation: Implementations, Line: 2, Symbol: "F"}, "Nothing found."},
		{Query{Operation: Symbols}, "1: struct T\n2:   method F"},
		{Query{Operation: WorkspaceSymbols, Symbol: "Q"}, "a.x:2: function Q in p"},
		{Query{Operation: Callers, Line: 2, Symbol: "F"}, "a.x:1: function caller of F"},
		{Query{Operation: Hover, Line: 2, Symbol: "F"}, `"type T\n\tü F()\n" at 3, setting [5], 0 changed`},
		{Query{Operation: Hover, Line: 2, Symbol: "G"}, `error: line 2 does not have "G": ü F()`},
		{Query{Operation: Hover, Line: 9, Symbol: "G"}, "error: line 9: the file has 3 lines"},
	} {
		if got := ask(c.q); got != c.want {
			t.Errorf("%s: %q, want %q", c.q.Operation, got, c.want)
		}
	}

	// bash changed the open file, and made another one.
	write("a.x", "F\n")
	write("b.x", "")
	if got := ask(Query{Operation: Hover, Line: 1, Symbol: "F"}); got != `"F\n" at 0, setting [5], 2 changed` {
		t.Errorf("after a change: %q", got)
	}

	// A server that crashes starts again, three times.
	write("a.x", "crash\n")
	for try := range 6 {
		got := ask(Query{Operation: Hover, Line: 1, Symbol: "crash"})
		if !strings.Contains(got, "it hurts") || strings.Contains(got, "not started again") != (try > 3) {
			t.Errorf("crash %d: %q", try+1, got)
		}
	}
}

func TestServersThatDoNotStart(t *testing.T) {
	m := &Manager{Env: os.Environ}
	defer m.Close()
	root := t.TempDir()
	try := func(srv *Server) string {
		_, err := m.Ask(context.Background(), srv, Query{Operation: Symbols, Root: root, Path: filepath.Join(root, "a.x")})
		return fmt.Sprint(err)
	}
	missing := server(t, "")
	missing.Command = "no-such-language-server"
	if got := try(missing); !strings.Contains(got, "Executable not found in $PATH") {
		t.Error(got)
	}
	missing.Command = "./server"
	if got := try(missing); !strings.Contains(got, "not a full one") {
		t.Error(got)
	}
	slow := server(t, `,"startupTimeout":200`)
	slow.Env[fakeEnv] = "slow"
	if got := try(slow); !strings.Contains(got, "did not answer in time") {
		t.Error(got)
	}
	slow = server(t, `,"requestTimeout":200`)
	slow.Env[fakeEnv] = "slow"
	if got := try(slow); !strings.Contains(got, "still starting") {
		t.Error(got)
	}
}

func TestParse(t *testing.T) {
	for raw, want := range map[string]string{
		`{"command":"gopls","args":["serve"],"extensionToLanguage":{".go":"go"},"diagnostics":false}`: "",
		`{"extensionToLanguage":{".go":"go"}}`:                                                        "command is missing",
		`{"command":"gopls serve","extensionToLanguage":{".go":"go"}}`:                                "has a space",
		`{"command":"gopls"}`: "extensionToLanguage is missing",
		`{"command":"gopls","extensionToLanguage":{"go":"go"}}`:          "does not start with a dot",
		`{"command":"gopls","extensionToLanguage":{".go":"go"},"cwd":1}`: "unknown field",
	} {
		_, err := Parse("s", json.RawMessage(raw))
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestURI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b#ü.go")
	if got := fromURI(toURI(path)); got != path {
		t.Errorf("%q, want %q (%s)", got, path, toURI(path))
	}
}
