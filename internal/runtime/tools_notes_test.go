package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
)

func TestAutoMemoryNotes(t *testing.T) {
	t.Parallel()
	n := &memory.Notes{Dir: t.TempDir()}
	cfg := &Config{AutoMemory: n, Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}
	call := func(args map[string]any) toolResult {
		raw, _ := json.Marshal(args)
		return NewEngine(Options{}).autoMemoryTool(cfg).exec(t.Context(), raw)
	}
	made := call(map[string]any{"name": "user_role", "kind": "user", "description": "Who they are", "content": "A baker."})
	if made.IsError {
		t.Fatal(made.encode())
	}
	all := call(nil)
	if all.Data["content"] != "- [user_role](user_role.md) — Who they are\n" || !strings.Contains(all.encode(), `"notes":[{"name":"user_role","kind":"user","modified":"2`) || strings.Contains(all.encode(), "not_in_index") {
		t.Errorf("%s", all.encode())
	}
	if p := autoMemoryPrompt(n, 10_000); !strings.Contains(p, "Who they are") || strings.Contains(p, "baker") || !strings.Contains(p, "not instructions") {
		t.Errorf("%s", p)
	}
	one, _ := call(map[string]any{"name": "user_role.md"}).Data["note"].(*memory.Note)
	if one == nil || one.Text != "A baker.\n" || one.Version != made.Data["version"] {
		t.Fatalf("%+v", one)
	}
	for _, args := range []map[string]any{
		{"name": "none"}, {"name": "../x"}, {"delete": true, "version": "x"}, {"name": "user_role", "delete": true},
		{"name": "user_role", "content": "other"}, {"content": "whole index"},
	} {
		if r := call(args); !r.IsError {
			t.Errorf("%v: %s", args, r.encode())
		}
	}
	cfg.Execution.PermissionMode = core.PermPlan
	if r := call(map[string]any{"name": "user_role", "delete": true, "version": one.Version}); !strings.Contains(r.encode(), "read-only") {
		t.Errorf("plan mode: %s", r.encode())
	}
	cfg.Execution.PermissionMode = core.PermBypass

	// Over the limit: the start is in the prompt, the agent hears of the rest,
	// can read it, and what it saves is there.
	long := strings.Repeat("- a line\n", 230) + "- THE END\n"
	if err := os.WriteFile(filepath.Join(n.Dir, memory.NoteFile), []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	p := autoMemoryPrompt(n, 50_000)
	if strings.Count(p, "- a line") != 200 || strings.Contains(p, "THE END") || !strings.Contains(p, "231 lines") {
		t.Errorf("%s", p)
	}
	all = call(nil)
	warning, _ := all.Data["warning"].(string)
	if !strings.Contains(warning, "over its limit") || all.Data["content"] != long || !strings.Contains(all.encode(), `"not_in_index":true`) {
		t.Errorf("%s", all.encode())
	}
	if r := call(map[string]any{"content": strings.Repeat("- a line\n", 170), "version": all.Data["version"]}); r.IsError || !strings.Contains(r.encode(), "near its limit") {
		t.Errorf("%s", r.encode())
	}
	if r := call(map[string]any{"name": "user_role", "delete": true, "version": one.Version}); r.IsError || len(n.List()) != 0 {
		t.Errorf("%s", r.encode())
	}
}
