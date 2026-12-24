package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

func oneHook(event string, out hooks.Outcome) *fakeHooks {
	return &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{event: says(out)}}
}

// Card #404: updatedToolOutput takes the output's place for the model, which
// still gets what OnlyBash and the hook add to it.
func TestUpdatedToolOutput(t *testing.T) {
	for name, c := range map[string]struct{ output, want string }{
		"object": {`{"stdout":"[redacted]"}`, `{"ok":true,"stdout":"[redacted]"`},
		"text":   {`"[redacted]"`, `{"ok":true,"output":"[redacted]"`},
	} {
		t.Run(name, func(t *testing.T) {
			res, _ := bashRun(t, "touch key-1234", oneHook(hooks.PostToolUse, hooks.Outcome{Output: json.RawMessage(c.output), Context: []string{"cleaned"}}), func(cfg *runtime.Config) {
				cfg.SettingsProblem = func() string { return "look" }
			})
			var fields map[string]any
			if err := json.Unmarshal([]byte(res), &fields); err != nil || fields["exit_code"] != nil || !strings.Contains(res, "cleaned") ||
				fields["settings_notice"] != "look" || fields["ok"] != true || !strings.Contains(res, "[redacted]") {
				t.Errorf("%v %s", err, res)
			}
		})
	}
}

func TestPermissionDeniedHook(t *testing.T) {
	for _, retry := range []bool{false, true} {
		h := oneHook(hooks.PermissionDenied, hooks.Outcome{Retry: retry})
		res, tr := bashRun(t, "rm -rf d1", h, func(cfg *runtime.Config) { cfg.Execution.ApprovalPolicy = core.ApprovalSensitive })
		if ran(tr) != 0 || len(h.reqs) != 1 || strings.Contains(res, "may try this call again") != retry {
			t.Fatalf("ran %d, hooks %+v: %s", ran(tr), h.reqs, res)
		}
		if r := h.reqs[0]; r.Tool != "bash" || r.ToolCallID != "c1" || !strings.HasPrefix(r.Reason, "Auto mode blocked") || !strings.Contains(string(r.Input), "rm -rf d1") {
			t.Errorf("%+v", r)
		}
	}
	h := oneHook(hooks.PermissionDenied, hooks.Outcome{})
	bashRun(t, "touch x", h, func(cfg *runtime.Config) {
		cfg.Execution.PermissionMode, cfg.Rules = core.PermAuto, &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}}
	})
	if len(h.reqs) != 0 {
		t.Error("it ran for a deny rule")
	}
}

func TestSubagentStartHook(t *testing.T) {
	h := oneHook(hooks.SubagentStart, hooks.Outcome{Context: []string{"be brief"}})
	tr := newTestRun(t, done(), done())
	tr.cfg.Hooks, tr.cfg.Task.ParentTaskID = h, "tsk_parent"
	tr.cfg.Task.Metadata = map[string]string{"agent_definition": "Explore", "effort": "high"}
	for range 2 {
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.reqs) != 2 || h.reqs[0].Kind != "Explore" || h.reqs[0].AgentType != "Explore" || h.reqs[0].AgentID == "" || h.reqs[0].Effort != "high" {
		t.Fatalf("%+v", h.reqs)
	}
	n := 0
	for _, m := range tr.script.requests[1].Messages {
		n += strings.Count(m.Content, "be brief")
	}
	if n != 1 {
		t.Errorf("the conversation has the context %d times", n)
	}
}

func TestUserPromptExpansionHook(t *testing.T) {
	for _, block := range []bool{false, true} {
		out := hooks.Outcome{Context: []string{"team list"}}
		if block {
			out = hooks.Outcome{Decision: hooks.Block, Reason: "not today"}
		}
		h := oneHook(hooks.UserPromptExpansion, out)
		tr := newTestRun(t, done())
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: deploy\ndescription: d\n---\nBODY"), 0o600); err != nil {
			t.Fatal(err)
		}
		tr.cfg.Hooks, tr.cfg.Prompt = h, "/deploy to prod"
		tr.cfg.Skills = []skills.Skill{{Name: "deploy", Description: "d", Dir: dir, Scope: skills.ScopeUser, UserInvocable: true, ModelInvocable: true}}
		_, err := tr.engine.Run(context.Background(), tr.cfg)
		if len(h.reqs) != 1 || h.reqs[0].Kind != "deploy" || h.reqs[0].More["command_args"] != "to prod" || h.reqs[0].More["command_source"] != "user" {
			t.Fatalf("%+v", h.reqs)
		}
		if block {
			if err == nil || !strings.Contains(err.Error(), "UserPromptExpansion hook: not today") || len(tr.script.requests) != 0 {
				t.Errorf("%v", err)
			}
		} else if err != nil || !strings.Contains(lastUser(tr.script.requests[0]), "team list") {
			t.Errorf("%v", err)
		}
	}
	h := oneHook(hooks.UserPromptExpansion, hooks.Outcome{})
	tr := newTestRun(t, done())
	tr.cfg.Hooks, tr.cfg.Prompt = h, "hello"
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil || len(h.reqs) != 0 {
		t.Errorf("%v: it ran without a command", err)
	}
}
