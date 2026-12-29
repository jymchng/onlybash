package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/tui"
)

// Card #506: what a program that drives OnlyBash reads and sends.

// drivenLines are the lines of out, each of which must be JSON.
func drivenLines(t *testing.T, out string) (lines []map[string]any) {
	t.Helper()
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("the last line is not whole: %.300q", out[max(0, len(out)-300):])
	}
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Errorf("%v in %.300q", err, l)
			continue
		}
		lines = append(lines, m)
	}
	return lines
}

func drivenResults(t *testing.T, out string) (results []map[string]any) {
	t.Helper()
	lines := drivenLines(t, out)
	for _, l := range lines {
		if l["type"] == "result" {
			results = append(results, l)
		}
	}
	if n := len(lines); n > 0 && lines[n-1]["type"] != "result" {
		t.Errorf("the last line is no result: %v", lines[n-1])
	}
	return results
}

func TestStreamInputBadDays(t *testing.T) {
	message := func(content string) string {
		return `{"type":"user","message":{"role":"user","content":` + content + `}}` + "\n"
	}
	for _, c := range []struct {
		name, in string
		results  []string // "" for a success, else a part of the error
		code     int
		stderr   string
	}{
		{"nothing", "", nil, 0, ""},
		{"half a line", userLine("one") + `{"type":"user","mess`, []string{"", "line 2 is not JSON"}, 1, ""},
		{"no JSON", "hello\n" + userLine("one"), []string{"line 1 is not JSON"}, 1, ""},
		{"a line without end", userLine("one") + strings.Repeat("x", 17<<20), []string{"", "line 2 is longer than 16 MB"}, 1, ""},
		{"too long for the daemon", message(`"` + strings.Repeat("x", 10<<20) + `"`), []string{"too large"}, 1, ""},
		{"empty", userLine("") + userLine("two"), []string{"has no text", ""}, 1, ""},
		{"content of no kind", message(`7`) + userLine("two"), []string{"a string or a list", ""}, 1, ""},
		{"a part of no kind", message(`[{"type":"text","text":"look"},{"type":"video"}]`) + userLine("two"), []string{`"video"`, ""}, 1, ""},
		{"a picture at an address", message(`[{"type":"image","source":{"type":"url","url":"http://127.0.0.1/x.png"}}]`), []string{"base64"}, 1, ""},
		{"from another version", `{"type":"of_tomorrow","n":1}` + "\n" + `{"type":"user","new_field":[1],"message":{"role":"user","content":"one","also":{}}}` + "\n", []string{""}, 0, `"of_tomorrow"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			step := model.FakeTurn{Text: "ok"}
			script := model.NewFake([]model.FakeTurn{step, step, step})
			_, url, sid := goalFlowServer(t, script)
			t.Chdir(t.TempDir())
			w := pipeStdin(t)
			go func() { _, _ = w.WriteString(c.in); _ = w.Close() }()
			code, out, errb := run("-p", "--server", url, "--resume", sid, "--verbose", "--input-format", "stream-json", "--output-format", "stream-json")
			if out == "" && len(c.results) == 0 {
				if code != c.code {
					t.Errorf("exit %d: %s", code, errb)
				}
				return
			}
			results := drivenResults(t, out)
			if code != c.code || len(results) != len(c.results) || !strings.Contains(errb, c.stderr) {
				t.Fatalf("exit %d, %d results:\n%.2000s\n%.2000s", code, len(results), out, errb)
			}
			for i, want := range c.results {
				said, _ := results[i]["errors"].([]any)
				switch {
				case want == "" && (results[i]["is_error"] != false || results[i]["subtype"] != "success"):
					t.Errorf("result %d: %v", i, results[i])
				case want != "" && (results[i]["is_error"] != true || len(said) != 1 || !strings.Contains(said[0].(string), want)):
					t.Errorf("result %d is not about %q: %v", i, want, results[i])
				}
				if results[i]["session_id"] != sid {
					t.Errorf("result %d of session %v", i, results[i]["session_id"])
				}
			}
		})
	}
}

// A picture in a message reaches the model.
func TestStreamInputPicture(t *testing.T) {
	const picture = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	script := model.NewFake([]model.FakeTurn{{Text: "a dot"}})
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	s, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: script, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := core.Now()
	if err := s.Store.CreateAgent(context.Background(), &core.Agent{ID: "agt_g", Name: "main", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	w := pipeStdin(t)
	_, _ = w.WriteString(`{"type":"user","message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + picture + `"}},{"type":"text","text":"look"}]}}` + "\n")
	_ = w.Close()
	var out, errb syncBuffer
	err = tui.Run(context.Background(), tui.Options{Client: client.New(hs.URL), AgentID: "agt_g", PrintResult: true, InputFormat: "stream-json", OutputFormat: "stream-json", Out: &out, Err: &errb})
	if results := drivenResults(t, out.String()); err != nil || len(results) != 1 || results[0]["result"] != "a dot" {
		t.Fatalf("%v\n%s\n%s", err, out.String(), errb.String())
	}
	last := script.Requests()[0].Messages
	if m := last[len(last)-1]; len(m.Images) != 1 || !strings.Contains(m.Content, "look") {
		t.Errorf("the model got %d pictures and %q", len(m.Images), m.Content)
	}
}

// A run that fails before its turn says so where the program reads.
func TestJSONRunThatCannotStart(t *testing.T) {
	_, url, _ := goalFlowServer(t, model.NewFake(nil))
	t.Chdir(t.TempDir())
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = null
	t.Cleanup(func() { os.Stdin = old; _ = null.Close() })
	for _, format := range []string{"json", "stream-json"} {
		for name, args := range map[string][]string{
			"no such conversation": {"--server", url, "--resume", "ses_missing", "hi"},
			"no daemon":            {"--server", "http://127.0.0.1:1", "hi"},
			"settings":             {"--server", url, "--settings", "{", "hi"},
			"no prompt":            {"--server", url},
		} {
			code, out, errb := run(append([]string{"-p", "--verbose", "--output-format", format}, args...)...)
			if results := drivenResults(t, out); code != 1 || len(results) != 1 || results[0]["is_error"] != true || len(results[0]["errors"].([]any)) != 1 {
				t.Errorf("%s, %s: exit %d\n%s\n%s", format, name, code, out, errb)
			}
		}
	}
	if code, out, _ := run("-p", "--output-format", "text", "--server", url, "--resume", "ses_missing", "hi"); code != 1 || out != "" {
		t.Errorf("text: exit %d %q", code, out)
	}
}

// stuck is an output whose reader has stopped reading.
type stuck struct{ held chan struct{} }

func (s stuck) Write([]byte) (int, error) { <-s.held; return 0, os.ErrClosed }

func TestPrintStuckReader(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	c, _, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "cd '" + dir + "'; touch began; for i in $(seq 600); do [ -e stopped ] && break; sleep 0.1; done"})}},
		model.ScriptStep{Text: "done"},
	))
	limit, stop := context.WithTimeout(context.Background(), 60*time.Second)
	defer stop()
	if err := c.SetPermissionMode(limit, sid, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	ctx, kill := context.WithCancel(limit)
	defer kill()
	go func() {
		for limit.Err() == nil {
			if _, err := os.Stat(dir + "/began"); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		kill()
	}()
	held, ended := make(chan struct{}), make(chan error, 1)
	defer close(held)
	var errb syncBuffer
	go func() {
		ended <- tui.Run(ctx, tui.Options{Client: c, AgentID: "agt_g", SessionID: sid, InitialPrompt: "go", Permission: core.PermBypass,
			PrintResult: true, OutputFormat: "stream-json", Out: stuck{held}, Err: &errb})
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("no error")
		}
	case <-time.After(40 * time.Second):
		t.Fatal("it waits for the reader for ever")
	}
	if tasks, err := c.ListTasks(limit, map[string]string{"session_id": sid}); err != nil || len(tasks) != 1 || tasks[0].State != core.TaskCancelled {
		t.Errorf("tasks %+v %v", tasks, err)
	}
	_ = os.WriteFile(dir+"/stopped", nil, 0o600)
}
