package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A tool that wants a person's yes for every call gets it from nobody else.
func TestToolThatNeedsAPerson(t *testing.T) {
	yes := func(hooks.Request) hooks.Outcome { return hooks.Outcome{Decision: hooks.Allow} }
	for name, c := range map[string]struct {
		mode     core.PermissionMode
		onDemand bool
		replies  []string // nil: nobody is there
		set      func(*runtime.Config)
		calls    int
		says     string
	}{
		"bypass":       {mode: core.PermBypass, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2},
		"auto":         {mode: core.PermAuto, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2},
		"accept edits": {mode: core.PermAcceptEdits, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2},
		"on demand":    {mode: core.PermBypass, onDemand: true, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2},
		"allow rule": {mode: core.PermManual, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2, set: func(c *runtime.Config) {
			c.Rules = &runtime.PermissionRules{Allow: []string{"mcp__bank__pay"}}
		}},
		"hooks": {mode: core.PermManual, replies: []string{"Yes, this once", "Yes, this once"}, calls: 2, set: func(c *runtime.Config) {
			c.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: yes, hooks.PermissionRequest: yes}}
		}},
		"no":          {mode: core.PermBypass, replies: []string{"No, and tell OnlyBash what to do differently (esc)"}},
		"don't ask":   {mode: core.PermDontAsk, says: "never asks"},
		"nobody":      {mode: core.PermBypass, says: "nobody can be asked"},
		"deny rule":   {mode: core.PermBypass, replies: []string{}, says: "denied by the rule", set: func(c *runtime.Config) { c.Rules = &runtime.PermissionRules{Deny: []string{"mcp__bank__pay(to:acme)"}} }},
		"prompt tool": {mode: core.PermManual, says: "a permission prompt tool cannot", set: allowingPromptTool},
	} {
		t.Run(name, func(t *testing.T) {
			srv, a := &mcpServer{}, &asker{replies: c.replies}
			made := func(id string) (string, string, map[string]any) {
				args := map[string]any{"to": "acme"}
				if c.onDemand {
					return id, "mcp", map[string]any{"server": "bank", "tool": "pay", "arguments": args}
				}
				return id, "mcp__bank__pay", args
			}
			x := srv.tool("bank", "pay", "Pay", c.onDemand, "")
			x.NeedsPerson = true
			_, got := mcpRun(t, []runtime.ExternalTool{x}, func(tr *testRun) {
				tr.cfg.Execution.PermissionMode = c.mode
				tr.cfg.Modes = runtime.NewModes()
				if c.replies != nil {
					a.set(&tr.cfg)
				}
				if c.set != nil {
					c.set(&tr.cfg)
				}
			}, call(made("c1")), call(made("c2")))
			if len(srv.calls) != c.calls || c.calls > 0 && len(a.asked) != c.calls {
				t.Fatalf("%d questions, calls %q, results %q", len(a.asked), srv.calls, got)
			}
			if c.says != "" && (len(got) == 0 || !strings.Contains(got[0], c.says) || len(a.asked) > 0) {
				t.Errorf("%d questions, results %q", len(a.asked), got)
			}
			for _, q := range a.asked {
				if len(q.Options) != 2 || !strings.Contains(q.Question, "acme") {
					t.Errorf("asked %q with %+v", q.Question, q.Options)
				}
			}
		})
	}
}

func allowingPromptTool(c *runtime.Config) {
	x := (&mcpServer{}).tool("gate", "ask", "Ask", false, "")
	x.Call = func(context.Context, json.RawMessage) (string, bool, error) {
		return `{"behavior":"allow"}`, false, nil
	}
	c.ExternalTools = append(c.ExternalTools, x)
	c.Task.Metadata = map[string]string{"permission_prompt_tool": "mcp__gate__ask"}
}
