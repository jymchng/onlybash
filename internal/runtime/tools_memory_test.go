package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

func TestAutoMemoryInPlanMode(t *testing.T) {
	t.Parallel()
	notes := &memory.Notes{Dir: t.TempDir()}
	const text = "durable note"
	if _, err := notes.Save(t.Context(), memory.Version(""), text); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		AutoMemory: notes,
		Execution:  core.ExecutionConfig{PermissionMode: core.PermPlan},
		Rules:      &PermissionRules{Allow: []string{"auto_memory"}},
	}
	tool := NewEngine(Options{}).autoMemoryTool(cfg)
	read := tool.exec(t.Context(), json.RawMessage("{}"))
	if read.IsError || read.Data["content"] != text || read.Data["version"] != memory.Version(text) {
		t.Fatalf("plan read: %+v", read)
	}
	args, err := json.Marshal(map[string]string{"version": memory.Version(text), "content": "changed"})
	if err != nil {
		t.Fatal(err)
	}
	write := tool.exec(t.Context(), args)
	if !write.IsError || !strings.Contains(write.encode(), "read-only") {
		t.Fatalf("plan write: %+v", write)
	}
	got, _, err := notes.Read()
	if err != nil || got != text {
		t.Fatalf("notes changed in plan mode: %q, %v", got, err)
	}
}

// Card #440: a model that wants to read a note sends every field, with an empty
// content. That reads; it neither asks nor saves.
func TestAutoMemoryEmptyContentReads(t *testing.T) {
	t.Parallel()
	notes := &memory.Notes{Dir: t.TempDir()}
	if _, err := notes.Put(t.Context(), &memory.Note{Name: "staging", Kind: "project", About: "where", Text: "heron"}); err != nil {
		t.Fatal(err)
	}
	tool := NewEngine(Options{}).autoMemoryTool(&Config{AutoMemory: notes, Execution: core.ExecutionConfig{PermissionMode: core.PermPlan}})
	for args, want := range map[string]string{
		`{"name":"staging","kind":"reference","description":"d","content":""}`: "heron",
		`{"name":"staging","content":" \n","version":""}`:                      "heron",
		`{"content":""}`:                "staging.md",
		`{"name":"other","content":""}`: "there is no note other",
	} {
		if got := tool.exec(t.Context(), json.RawMessage(args)).encode(); !strings.Contains(got, want) {
			t.Errorf("%s: %s", args, got)
		}
	}
	if x, err := notes.Note("staging"); err != nil || strings.TrimSpace(x.Text) != "heron" {
		t.Errorf("%+v %v", x, err)
	}
}

// promptOf runs one turn and returns its system prompt.
func promptOf(t *testing.T, cfg Config) string {
	t.Helper()
	p := model.NewFake([]model.FakeTurn{{Text: "done"}})
	cfg.Provider, cfg.Workspace, cfg.Prompt = p, t.TempDir(), "task"
	cfg.TranscriptPath = filepath.Join(cfg.Workspace, "memory", "transcript.json")
	if _, err := NewEngine(Options{}).Run(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	return p.Requests()[0].System
}

// S067-1: without scoped files the instructions are the bytes they were.
func TestNoIndexKeepsPrompt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("rule"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := memory.File{Root: dir, Name: "AGENTS.md", Scope: "Project"}
	got := promptOf(t, Config{MemoryFiles: []memory.File{file}, MemoryIndex: memory.Index{Dir: dir}})
	if want := fmt.Sprintf("\n### Project instructions (%q)\n\nrule\n", file.Path()); !strings.HasSuffix(got, want) || strings.Contains(got, "Scoped instructions") {
		t.Fatalf("prompt ends %q, want %q", got[max(0, len(got)-300):], want)
	}
}

// However much the project's files say, the administrator's are there whole.
func TestManagedInstructionsKeepTheirRoom(t *testing.T) {
	files := []memory.Loaded{{File: memory.File{Scope: memory.ScopeManaged}, Text: "COMPANY " + strings.Repeat("a", 900)}}
	for range 5 {
		files = append(files, memory.Loaded{File: memory.File{Scope: "Project"}, Text: strings.Repeat("p", 900)})
	}
	if got := memoryInstructions(files, 2_000); !strings.Contains(got, files[0].Text) || strings.Index(got, "COMPANY") > strings.Index(got, "ppp") {
		t.Errorf("%s", got)
	}
}

// bashOutputMaxChars goes before the budget and BASH_MAX_OUTPUT_LENGTH.
func TestBashOutputMaxChars(t *testing.T) {
	t.Setenv("BASH_MAX_OUTPUT_LENGTH", "100")
	p := model.NewFake([]model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "1", Name: "bash", Arguments: `{"command":"head -c 60000 /dev/zero | tr '\\0' x"}`}}}, {Text: "done"}})
	exec := core.DefaultExecutionConfig()
	exec.PermissionMode = core.PermBypass
	dir := t.TempDir()
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: dir})
	defer ex.Close()
	if _, err := NewEngine(Options{}).Run(t.Context(), Config{Provider: p, Executor: ex, Workspace: dir, TranscriptPath: filepath.Join(dir, "memory", "transcript.json"), Prompt: "task", Execution: exec, BashOutput: 50_000}); err != nil {
		t.Fatal(err)
	}
	msgs := p.Requests()[1].Messages
	if n := strings.Count(msgs[len(msgs)-1].Content, "x"); n < 45_000 || n > 50_010 /* the notes have some */ {
		t.Errorf("%d characters: %.500s", n, msgs[len(msgs)-1].Content)
	}
}

// S067-11: with a small input budget the index keeps to an eighth, instruction
// text gives way, and learned notes still fit.
func TestIndexSharesBudget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(strings.Repeat("rule ", 3000)), 0o600); err != nil {
		t.Fatal(err)
	}
	notes := &memory.Notes{Dir: t.TempDir()}
	if _, err := notes.Save(t.Context(), memory.Version(""), "durable note"); err != nil {
		t.Fatal(err)
	}
	index := memory.Index{Dir: dir}
	for i := range 500 {
		index.Entries = append(index.Entries, memory.Entry{Path: fmt.Sprintf("s%03d/AGENTS.md", i), Scope: fmt.Sprintf("s%03d/", i), Description: "Service"})
	}
	exec := core.DefaultExecutionConfig()
	exec.MaxTokens = 160_000 // 40,000 bytes of input, at most 20,000 of memory
	got := promptOf(t, Config{
		MemoryFiles: []memory.File{{Root: dir, Name: "AGENTS.md", Scope: "Project"}},
		MemoryIndex: index, AutoMemory: notes, Execution: exec,
	})
	start, end := strings.Index(got, "\n## Scoped instructions"), strings.Index(got, "\n## Learned project notes")
	if start < 0 || end < start || end-start > 20_000/8 {
		t.Fatalf("index at %d, notes at %d", start, end)
	}
	if !strings.Contains(got[start:end], "more not shown") || !strings.Contains(got[:start], "rule rule") || !strings.HasSuffix(got, "durable note") {
		t.Fatalf("missing parts:\n%s", got[start:])
	}
}
