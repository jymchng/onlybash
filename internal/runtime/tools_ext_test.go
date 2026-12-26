package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

func testSkills(t *testing.T) []skills.Skill {
	t.Helper()
	root := t.TempDir()
	mk := func(name, front, body string) {
		dir := filepath.Join(root, name)
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\n"+front+"\n---\n"+body), 0o644)
	}
	mk("pdf", "name: pdf\ndescription: Work with PDF files", "Use pdftotext.\nAlso see reference.md.\n")
	_ = os.WriteFile(filepath.Join(root, "pdf", "reference.md"), []byte("REFERENCE"), 0o644)
	mk("deploy", "name: deploy\ndescription: Deploy\ndisable-model-invocation: true", "Deploy $ARGUMENTS carefully.\n")
	found, problems := skills.Discover([]skills.Root{{Dir: root, Scope: skills.ScopeUser}})
	if len(problems) > 0 || len(found) != 2 {
		t.Fatalf("skills %+v %v", found, problems)
	}
	return found
}

func toolNamed(req model.Request, name string) *model.ToolSchema {
	for i := range req.Tools {
		if req.Tools[i].Name == name {
			return &req.Tools[i]
		}
	}
	return nil
}

func TestSkillToolListsAndLoads(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t,
		toolTurn(call("c1", "skill", map[string]string{"name": "pdf"}), call("c2", "skill", map[string]string{"name": "pdf", "file": "reference.md"}),
			call("c3", "skill", map[string]string{"name": "deploy"}), call("c4", "skill", map[string]string{"name": "pdf", "file": "../../etc/passwd"})),
		textTurn("done", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.Skills = testSkills(t)
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	first := tr.script.requests[0]
	sk := toolNamed(first, "skill")
	if sk == nil || !strings.Contains(sk.Description, "- pdf: Work with PDF files") || strings.Contains(sk.Description, "deploy") {
		t.Fatalf("skill tool description: %+v", sk)
	}
	var results []string
	for _, m := range tr.script.requests[1].Messages {
		if m.Role == model.RoleTool {
			results = append(results, m.Content)
		}
	}
	if len(results) != 4 {
		t.Fatalf("results %v", results)
	}
	if !strings.Contains(results[0], "Use pdftotext.") || !strings.Contains(results[0], "reference.md") {
		t.Fatalf("load: %s", results[0])
	}
	if !strings.Contains(results[1], "REFERENCE") {
		t.Fatalf("file: %s", results[1])
	}
	if !strings.Contains(results[2], "no skill") || !strings.Contains(results[3], "outside the skill directory") {
		t.Fatalf("errors: %s / %s", results[2], results[3])
	}
}

func TestSlashSkillPromptExpands(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
	tr.cfg.Skills = testSkills(t)
	tr.cfg.Prompt = "/deploy staging"
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	msgs := tr.script.requests[0].Messages
	got := msgs[len(msgs)-1].Content
	if !strings.Contains(got, "<command-name>/deploy</command-name>") || !strings.Contains(got, "It is loaded, do not load it again.") || !strings.Contains(got, "Deploy staging carefully.") {
		t.Fatalf("expanded prompt:\n%s", got)
	}

	// An unknown command is left alone.
	tr2 := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
	tr2.cfg.Skills = tr.cfg.Skills
	tr2.cfg.Prompt = "/etc/hosts is odd"
	if _, err := tr2.engine.Run(context.Background(), tr2.cfg); err != nil {
		t.Fatal(err)
	}
	msgs = tr2.script.requests[0].Messages
	if got := msgs[len(msgs)-1].Content; got != "/etc/hosts is odd" {
		t.Fatalf("passthrough %q", got)
	}
}

func TestExternalToolsCallAndApproval(t *testing.T) {
	t.Parallel()
	var gotArgs string
	ext := runtime.ExternalTool{
		Schema: model.ToolSchema{Name: "mcp__fake__echo", Description: "Echo", Parameters: map[string]any{"type": "object"}},
		Server: "fake",
		Call: func(_ context.Context, args json.RawMessage) (string, bool, error) {
			gotArgs = string(args)
			return "echo: hi", false, nil
		},
	}
	failing := runtime.ExternalTool{
		Schema: model.ToolSchema{Name: "mcp__fake__fail", Parameters: map[string]any{"type": "object"}},
		Server: "fake",
		Call:   func(context.Context, json.RawMessage) (string, bool, error) { return "it broke", true, nil },
	}
	tr := newTestRun(t,
		toolTurn(call("c1", "mcp__fake__echo", map[string]string{"text": "hi"}), call("c2", "mcp__fake__fail", map[string]string{})),
		textTurn("done", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.ExternalTools = []runtime.ExternalTool{ext, failing}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if toolNamed(tr.script.requests[0], "mcp__fake__echo") == nil {
		t.Fatal("external tool not offered")
	}
	if gotArgs != `{"text":"hi"}` {
		t.Fatalf("args %s", gotArgs)
	}
	var results []string
	for _, m := range tr.script.requests[1].Messages {
		if m.Role == model.RoleTool {
			results = append(results, m.Content)
		}
	}
	if !strings.Contains(results[0], "echo: hi") || !strings.Contains(results[1], "it broke") || !strings.Contains(results[1], "error") {
		t.Fatalf("results %v", results)
	}

	// Policy "always": the call is gated, and a denial reaches the model.
	denied := newTestRun(t,
		toolTurn(call("c1", "mcp__fake__echo", map[string]string{"text": "x"})),
		textTurn("done", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	gotArgs = ""
	denied.cfg.ExternalTools = []runtime.ExternalTool{ext}
	denied.cfg.Execution.ApprovalPolicy = core.ApprovalAlways
	denied.cfg.Approvals = func(_ context.Context, _ *core.Task, action, _ string) error {
		if action != "mcp__fake__echo" {
			t.Errorf("action %q", action)
		}
		return errors.New("not today")
	}
	if _, err := denied.engine.Run(context.Background(), denied.cfg); err != nil {
		t.Fatal(err)
	}
	if gotArgs != "" {
		t.Fatal("denied call ran")
	}
}
