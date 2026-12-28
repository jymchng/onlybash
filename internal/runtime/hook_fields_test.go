package runtime_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

type savedIn string

func (f savedIn) File() string      { return string(f) }
func (f savedIn) Save(string) error { return nil }

func sameJSON(t *testing.T, what string, got any, want string) {
	t.Helper()
	b, _ := json.Marshal(got)
	var a, c any
	if json.Unmarshal(b, &a) != nil || json.Unmarshal([]byte(want), &c) != nil || !reflect.DeepEqual(a, c) {
		t.Errorf("%s: got %s, want %s", what, b, want)
	}
}

// Fields of code.claude.com, hooks, read 2026-12-28: mcp_server for the tools of
// a server, permission_suggestions, is_interrupt.
func TestHookFieldsOfATool(t *testing.T) {
	tool := func(fails bool) []runtime.ExternalTool {
		return []runtime.ExternalTool{{Schema: model.ToolSchema{Name: "mcp__bank__pay", Parameters: map[string]any{"type": "object"}}, Server: "bank", Tool: "pay", Source: "project",
			Call: func(context.Context, json.RawMessage) (string, bool, error) { return "it says", fails, nil }}}
	}
	for _, fails := range []bool{false, true} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{}}
		for _, ev := range []string{hooks.PreToolUse, hooks.PermissionRequest, hooks.PostToolUse, hooks.PostToolUseFailure} {
			h.on[ev] = says(hooks.Outcome{})
		}
		h.on[hooks.PermissionRequest] = says(hooks.Outcome{Decision: hooks.Allow})
		tr := newTestRun(t, toolTurn(call("c1", "mcp__bank__pay", map[string]any{})), done())
		tr.cfg.ExternalTools, tr.cfg.HookTools, tr.cfg.Hooks, tr.cfg.Modes = tool(fails), tool(fails), h, runtime.NewModes()
		tr.cfg.Execution.PermissionMode, tr.cfg.Rules, tr.cfg.RuleStore = core.PermManual, &runtime.PermissionRules{}, savedIn("/p/.onlybash/settings.local.json")
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if len(h.reqs) != 3 {
			t.Fatalf("%d events", len(h.reqs))
		}
		for _, r := range h.reqs {
			sameJSON(t, r.Event, r.More["mcp_server"], `{"name":"bank","source":"project"}`)
			if r.Event == hooks.PermissionRequest {
				sameJSON(t, "suggestions", r.More["permission_suggestions"], `[{"type":"addRules","rules":[{"toolName":"mcp__bank__pay"}],"behavior":"allow","destination":"localSettings"}]`)
			} else if r.More["permission_suggestions"] != nil {
				t.Errorf("%s: %v", r.Event, r.More)
			}
			if r.Event == hooks.PostToolUseFailure != (r.More["is_interrupt"] == false) {
				t.Errorf("%s: %v", r.Event, r.More)
			}
		}
	}
	for cmd, want := range map[string]string{
		"touch a":         `[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"touch a"}],"behavior":"allow","destination":"localSettings"}]`,
		"echo $(date) >a": `null`, // no rule can be saved for it
	} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Block})}}
		bashRun(t, cmd, h, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules, cfg.RuleStore = core.PermManual, &runtime.PermissionRules{}, savedIn("/p/.onlybash/settings.local.json")
		})
		if len(h.reqs) != 1 || h.reqs[0].More["mcp_server"] != nil {
			t.Fatalf("%s: %+v", cmd, h.reqs)
		}
		sameJSON(t, cmd, h.reqs[0].More["permission_suggestions"], want)
	}
}

func TestHookFieldsAtTheEnd(t *testing.T) {
	for _, sub := range []bool{false, true} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: says(hooks.Outcome{}), hooks.SubagentStop: says(hooks.Outcome{})}}
		tr := newTestRun(t, done())
		tr.cfg.Hooks = h
		tr.cfg.HookFields = &runtime.HookFields{Waiting: func(context.Context) map[string]any { return map[string]any{"background_tasks": []any{}} }}
		if sub {
			tr.cfg.Task.ParentTaskID, tr.cfg.HookFields.MainTranscript = "tsk_main", "/main.json"
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if len(h.reqs) != 1 {
			t.Fatalf("%d events", len(h.reqs))
		}
		r := h.reqs[0]
		sameJSON(t, r.Event, r.More["background_tasks"], `[]`)
		if own, _ := r.More["agent_transcript_path"].(string); sub != (r.TranscriptPath == "/main.json") || sub != (own != "" && own != "/main.json") {
			t.Errorf("subagent %t: %s %v", sub, r.TranscriptPath, r.More)
		}
	}
}

// A command that ends with an exit code has failed, but not a grep that found
// nothing.
func TestHooksAboutAFailedCommand(t *testing.T) {
	for _, c := range []struct {
		cmd, event, said string
		code             int
	}{
		{"npm test", hooks.PostToolUseFailure, "Exit code 1\nout\nerr", 1},
		{"grep x y", hooks.PostToolUse, "", 1},
		{"grep x y", hooks.PostToolUseFailure, "Exit code 2\nout\nerr", 2},
		{"npm test", hooks.PostToolUse, "", 0},
	} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PostToolUse: says(hooks.Outcome{}), hooks.PostToolUseFailure: says(hooks.Outcome{})}}
		tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": c.cmd})), done())
		tr.exec.results = []*sandbox.ExecResult{{ExitCode: c.code, Stdout: "out\n", Stderr: "err\n"}}
		tr.cfg.Hooks = h
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if len(h.reqs) != 1 || h.reqs[0].Event != c.event || h.reqs[0].Error != c.said {
			t.Errorf("%s, exit code %d: %+v", c.cmd, c.code, h.reqs)
		}
	}
}
