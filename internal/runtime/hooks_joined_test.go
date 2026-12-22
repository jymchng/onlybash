package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Hooks (PRD-058) see the tool that runs when it is called through mcp
// (PRD-068), and can stop it.
func TestHooksSeeTheRealMCPTool(t *testing.T) {
	t.Parallel()
	srv := &mcpServer{}
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.PreToolUse: func(r hooks.Request) hooks.Outcome {
			if r.Tool == "mcp__gh__create" && string(r.Input) == `{"title":"x"}` {
				return hooks.Outcome{Decision: hooks.Block, Reason: "not here"}
			}
			return hooks.Outcome{}
		},
	}}
	_, got := mcpRun(t, []runtime.ExternalTool{srv.tool("gh", "create", "Create", true, issueSchema)},
		func(tr *testRun) { tr.cfg.Hooks = h }, raw("c1", `{"server":"gh","tool":"create","arguments":{"title":"x"}}`))
	if len(srv.calls) != 0 || len(got) != 1 || !strings.Contains(got[0], "not here") {
		t.Fatalf("ran %v, result %v", srv.calls, got)
	}
}

// A goal's check (PRD-064) is a bash call to the hooks. Their answer about
// the turn tool that runs it does not count for the command.
func TestHooksCoverACheckCommand(t *testing.T) {
	t.Parallel()
	onBash := func(o hooks.Outcome) func(hooks.Request) hooks.Outcome {
		return func(r hooks.Request) hooks.Outcome {
			if r.Tool == "bash" {
				return o
			}
			return hooks.Outcome{Decision: hooks.Allow}
		}
	}
	for name, tc := range map[string]struct {
		answer hooks.Outcome
		mode   core.PermissionMode
		want   string // in NotRun; "" when it runs
	}{
		"blocked":               {hooks.Outcome{Decision: hooks.Block, Reason: "frozen"}, core.PermBypass, "frozen"},
		"rewritten":             {hooks.Outcome{Input: json.RawMessage(`{"command":"true"}`)}, core.PermBypass, "changed the command"},
		"allow is not borrowed": {hooks.Outcome{}, core.PermManual, "permission"},
		"allowed itself":        {hooks.Outcome{Decision: hooks.Allow}, core.PermManual, ""},
	} {
		run := newTestRun(t, toolTurn(call("c1", "check", map[string]any{})))
		run.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: onBash(tc.answer)}}
		run.cfg.Execution.ApprovalPolicy, run.cfg.Execution.PermissionMode = core.ApprovalNever, tc.mode
		r := runCheck(t, context.Background(), run, "make test", time.Second)
		if tc.want == "" {
			if r.NotRun != "" || ran(run) != 1 {
				t.Errorf("%s: %+v", name, r)
			}
		} else if !strings.Contains(r.NotRun, tc.want) || ran(run) != 0 {
			t.Errorf("%s: %+v, ran %d", name, r, ran(run))
		}
	}
}
