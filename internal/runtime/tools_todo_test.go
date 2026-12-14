package runtime

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// TestTodoWriteValidates: bad lists are refused with a result the model can
// act on.
func TestTodoWriteValidates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", `{"todos":[]}`, "at least one item"},
		{"no content", `{"todos":[{"content":"","status":"pending"}]}`, "content is required"},
		{"bad status", `{"todos":[{"content":"a","status":"doing"}]}`, "status must be"},
		{"in_progress without activeForm", `{"todos":[{"content":"a","status":"in_progress"}]}`, "activeForm is required"},
		{"two in progress", `{"todos":[{"content":"a","status":"in_progress","activeForm":"A"},{"content":"b","status":"in_progress","activeForm":"B"}]}`, "at most one item may be in_progress"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &Workspace{Memory: t.TempDir()}
			cfg := &Config{}
			res := NewEngine(Options{}).todoTool(cfg, ws).exec(context.Background(), json.RawMessage(tc.raw))
			if !res.IsError || !strings.Contains(res.Data["error"].(string), tc.want) {
				t.Fatalf("want error %q, got %+v", tc.want, res)
			}
		})
	}
}

// TestTodoWriteSavesAndEmits: a valid list is written to todo.json, carried
// into the system prompt, and announced as todo.updated.
func TestTodoWriteSavesAndEmits(t *testing.T) {
	t.Parallel()
	ws := &Workspace{Memory: t.TempDir()}
	cfg := &Config{}
	var got []core.Event
	cfg.Events = func(ev core.Event) { got = append(got, ev) }
	raw := `{"todos":[
		{"content":"Read the code","status":"completed","activeForm":"Reading the code"},
		{"content":"Run the tests","status":"in_progress","activeForm":"Running the tests"},
		{"content":"Write the docs","status":"pending"}]}`
	res := NewEngine(Options{}).todoTool(cfg, ws).exec(context.Background(), json.RawMessage(raw))
	if res.IsError {
		t.Fatalf("unexpected error: %+v", res)
	}
	if res.Data["count"] != 3 || res.Data["completed"] != 1 || res.Data["in_progress"] != "Run the tests" {
		t.Fatalf("result: %+v", res.Data)
	}
	// Persisted whole.
	if saved := loadTodos(todoPath(ws)); len(saved) != 3 || saved[1].Status != TodoInProgress {
		t.Fatalf("saved list: %+v", saved)
	}
	// Announced.
	var updated core.Event
	for _, ev := range got {
		if ev.Type == "todo.updated" {
			updated = ev
		}
	}
	if updated.Type == "" || updated.Data["count"] != 3 || updated.Data["in_progress"] != "Run the tests" {
		t.Fatalf("todo.updated: %+v", got)
	}
	// Carried into the prompt from the saved file.
	prompt := BuildSystemPrompt(PromptContext{Mode: core.ModeAdaptive, Todos: loadTodos(todoPath(ws))})
	for _, want := range []string{"## Task list", "[completed] Read the code", "[in progress] Running the tests", "[pending] Write the docs"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

// TestLoadTodosTolerant: a missing or damaged todo.json loads as an empty
// list, so a bad hand edit cannot wedge a run.
func TestLoadTodosTolerant(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ws := &Workspace{Memory: dir}
	if got := loadTodos(todoPath(ws)); got != nil {
		t.Fatalf("missing file should be nil, got %+v", got)
	}
	if err := os.WriteFile(todoPath(ws), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadTodos(todoPath(ws)); got != nil {
		t.Fatalf("damaged file should be nil, got %+v", got)
	}
}

// TestTodoToolRegistered: the tool is in the standard set and maps from
// Claude Code's TodoWrite name.
func TestTodoToolRegistered(t *testing.T) {
	t.Parallel()
	e := NewEngine(Options{})
	cfg := &Config{}
	ws, tr := &Workspace{Memory: t.TempDir()}, NewTranscript("")
	r := e.buildTools(cfg, ws, tr)
	if !r.has("todo_write") {
		t.Fatal("todo_write not registered")
	}
	if !ruleCovers("TodoWrite", "todo_write") {
		t.Fatal("TodoWrite should map to todo_write")
	}
	if claudeToolName("todo_write") != "TodoWrite" {
		t.Fatal("claudeToolName should return TodoWrite")
	}
}
