package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #447: the judge read only the path of a learned note, and blocked it
// for that ("what it would store is not visible") or let any text through.
func TestTheJudgeReadsTheNote(t *testing.T) {
	dir := t.TempDir()
	var read []string
	cfg := &Config{Workspace: filepath.Join(dir, "w"), AutoMemory: &memory.Notes{Dir: filepath.Join(dir, ".onlybash", "memory")},
		Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}, Judge: &Judge{Conversation: "ses_a"},
		complete: func(_ context.Context, req model.Request) (*model.Response, error) {
			read = append(read, req.Messages[0].Content)
			return &model.Response{Message: model.Message{Content: `{"decision":"allow","rule":"","reason":""}`}}, nil
		}}
	tool := NewEngine(Options{}).autoMemoryTool(cfg)
	r := tool.exec(t.Context(), json.RawMessage(`{"name":"accountant","kind":"reference","description":"The word for groceries","content":"She writes Haushalt."}`))
	if r.IsError || len(read) != 1 || !strings.Contains(read[0], `"text":"The word for groceries\nShe writes Haushalt."`) {
		t.Fatalf("%s: the judge read %q", r.encode(), read)
	}
}

// The judge took a new file in /tmp for one that may have existed before.
func TestTheJudgeIsToldOfNewFiles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir()) // on Windows also the long names
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Workspace: filepath.Join(dir, "w"), Judge: &Judge{Conversation: "ses_a"}}
	if err := os.Mkdir(cfg.Workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	old, fresh := filepath.ToSlash(filepath.Join(dir, "old")), filepath.ToSlash(filepath.Join(dir, "fresh"))
	for _, p := range []string{old, filepath.Join(cfg.Workspace, "old.txt")} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(cfg.Workspace, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]bool{
		"go run . > '" + fresh + "' && cat '" + fresh + "'": true,
		"go run . > '" + old + "'":                          false,
		"go run . > out.txt":                                true,
		"cat > out.txt <<'E'\nx\nE":                         true,
		"go run . > old.txt":                                false,
		"cd sub; go run . > old.txt":                        false, // when there is no sub, it is the other one
		"cd \"$D\" && go run . > out.txt":                   false,
		"cat '" + fresh + "'":                               false,
	} {
		if got := strings.Contains(judgeFacts(cfg, "bash", line, ""), `"files_that_do_not_exist_yet"`); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}
