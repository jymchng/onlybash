package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Calls of MCP tools that only read run side by side; one that may change
// something waits for them, and rules, questions and hooks stay as they are.
func TestMCPReadsRunTogether(t *testing.T) {
	allow := &runtime.PermissionRules{Allow: []string{"mcp__db"}}
	for name, c := range map[string]struct {
		lazy, person bool
		set          func(*runtime.Config)
		together     bool
	}{
		"allowed":           {set: func(cfg *runtime.Config) { cfg.Rules = allow }, together: true},
		"on demand":         {lazy: true, set: func(cfg *runtime.Config) { cfg.Rules = allow }, together: true},
		"bypass":            {set: func(cfg *runtime.Config) { cfg.Execution.PermissionMode = core.PermBypass }, together: true},
		"somebody is asked": {},
		"ask rule": {set: func(cfg *runtime.Config) {
			cfg.Rules = &runtime.PermissionRules{Allow: allow.Allow, Ask: []string{"mcp__db__read"}}
		}},
		"a person each time": {person: true, set: func(cfg *runtime.Config) { cfg.Rules = allow }},
		"hook": {set: func(cfg *runtime.Config) {
			cfg.Rules = allow
			cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{})}}
		}},
	} {
		var mu sync.Mutex
		running, most := 0, 0
		var log []string
		ext := func(tool string, reads bool) runtime.ExternalTool {
			return runtime.ExternalTool{Schema: model.ToolSchema{Name: "mcp__db__" + tool, Parameters: map[string]any{"type": "object"}}, Server: "db", Tool: tool,
				OnDemand: c.lazy, ReadOnly: reads, NeedsPerson: c.person,
				Call: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
					mu.Lock()
					running++
					most = max(most, running)
					log = append(log, "start "+tool)
					mu.Unlock()
					time.Sleep(150 * time.Millisecond)
					mu.Lock()
					running--
					log = append(log, "end "+tool)
					mu.Unlock()
					return "got " + string(args), false, nil
				}}
		}
		var calls []model.ToolCall
		for i, tool := range []string{"read", "read", "read", "write", "read"} {
			calls = append(calls, call(fmt.Sprint("c", i), "mcp__db__"+tool, map[string]any{"n": i}))
		}
		tr := newTestRun(t, toolTurn(calls...), done())
		tr.cfg.ExternalTools = []runtime.ExternalTool{ext("read", true), ext("write", false)}
		tr.cfg.Execution.PermissionMode = core.PermManual
		asked := 0
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked++
			return map[string]string{qs[0].Question: qs[0].Options[0].Label}, nil
		}
		if c.set != nil {
			c.set(&tr.cfg)
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if c.set == nil && asked != 5 {
			t.Errorf("%s: asked %d times", name, asked)
		}
		if most > 1 != c.together || c.together && most != 3 {
			t.Errorf("%s: %d at once", name, most)
		}
		if i := slices.Index(log, "start write"); len(log) != 10 || i != 6 || log[7] != "end write" {
			t.Errorf("%s: order %q", name, log)
		}
		for i, res := range toolResults(tr.script.requests[1]) {
			if !strings.Contains(res, fmt.Sprintf(`{\"n\":%d}`, i)) {
				t.Errorf("%s: result %d is %s", name, i, res)
			}
		}
	}
}
