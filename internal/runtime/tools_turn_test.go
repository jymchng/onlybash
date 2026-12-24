package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/steadytest"
)

func transition(calls *int) runtime.TurnTool {
	return runtime.TurnTool{
		Schema: model.ToolSchema{Name: "advance", Description: "move on", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}},
		}},
		Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
			*calls++
			var a struct{ OK bool }
			_ = json.Unmarshal(raw, &a)
			if !a.OK {
				return map[string]any{"error": "not yet", "error_code": "not_ready"}, true
			}
			return map[string]any{"ok": true, "message": "Advanced."}, false
		},
		EndsTurn: true,
		Pinned:   true,
	}
}

// A successful turn-ending call completes the run after its round; later
// calls in the round get "not run" results; task.completed names the tool.
func TestTurnToolEndsTurn(t *testing.T) {
	t.Parallel()
	n := 0
	run := newTestRun(t,
		toolTurn(call("c1", "advance", map[string]any{"ok": true}), call("c2", "bash", map[string]any{"command": "touch never"})),
		textTurn("unreachable", model.Usage{}),
	)
	run.cfg.TurnTools = []runtime.TurnTool{transition(&n)}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "Advanced." || res.Turns != 1 || n != 1 {
		t.Fatalf("output %q turns %d calls %d", res.Output, res.Turns, n)
	}
	if func() bool { run.exec.mu.Lock(); defer run.exec.mu.Unlock(); return len(run.exec.requests) != 0 }() {
		t.Fatal("the call after the transition ran")
	}
	ev := run.eventOfType("task.completed")
	if ev == nil || ev.Data["ended_by_tool"] != "advance" {
		t.Fatalf("task.completed %+v", ev)
	}
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, e := range tr.Entries() {
		if e.Role == model.RoleTool {
			results = append(results, e.ToolCallID+":"+e.Content)
		}
	}
	if len(results) != 2 || !strings.HasPrefix(results[1], "c2:") || !strings.Contains(results[1], "not run: advance ended the turn") {
		t.Fatalf("tool results %q", results)
	}
	// Pinned: listed first.
	run.script.mu.Lock()
	first := run.script.requests[0]
	run.script.mu.Unlock()
	if first.Tools[0].Name != "advance" {
		t.Fatalf("first tool %q", first.Tools[0].Name)
	}
}

// A rejected call does not end the turn: the model corrects itself.
func TestTurnToolErrorDoesNotEndTurn(t *testing.T) {
	t.Parallel()
	n := 0
	run := newTestRun(t,
		toolTurn(call("c1", "advance", map[string]any{"ok": false})),
		toolTurn(call("c2", "advance", map[string]any{"ok": true})),
	)
	run.cfg.TurnTools = []runtime.TurnTool{transition(&n)}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Turns != 2 || n != 2 || res.Output != "Advanced." {
		t.Fatalf("turns %d calls %d output %q", res.Turns, n, res.Output)
	}
}

// EndsTurnIf decides per call; a non-ending turn tool leaves the run going.
func TestTurnToolEndsTurnIf(t *testing.T) {
	t.Parallel()
	tt := runtime.TurnTool{
		Schema: model.ToolSchema{Name: "note", Parameters: map[string]any{"type": "object"}},
		Call: func(context.Context, json.RawMessage) (map[string]any, bool) {
			return map[string]any{"ok": true, "end": false}, false
		},
		EndsTurnIf: func(d map[string]any) bool { return d["end"] == true },
	}
	run := newTestRun(t, toolTurn(call("c1", "note", map[string]any{})), textTurn("after", model.Usage{}))
	run.cfg.TurnTools = []runtime.TurnTool{tt}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "after" {
		t.Fatalf("%q %v", res.Output, err)
	}
}

// Deny rules and --tools never remove a turn tool; a built-in's name is
// never taken.
func TestTurnToolsSurviveFiltersAndKeepBuiltinNames(t *testing.T) {
	t.Parallel()
	n := 0
	run := newTestRun(t, textTurn("x", model.Usage{}))
	run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"advance"}}
	run.cfg.Task.Metadata = map[string]string{"tools": "none"}
	shadow := transition(&n)
	shadow.Schema.Name = "bash"
	run.cfg.TurnTools = []runtime.TurnTool{transition(&n), shadow}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	run.script.mu.Lock()
	tools := run.script.requests[0].Tools
	run.script.mu.Unlock()
	if !hasTool(tools, "advance") {
		t.Fatal("deny/--tools removed the turn tool")
	}
	if hasTool(tools, "bash") {
		t.Fatal("a turn tool took the bash name")
	}
}

// S14 (027): no turn tools → the tool list and system prompt are exactly
// those of a run without the feature.
func TestNoTurnToolsIdenticalRequest(t *testing.T) {
	t.Parallel()
	a := newTestRun(t, textTurn("x", model.Usage{}))
	b := newTestRun(t, textTurn("x", model.Usage{}))
	b.cfg.TurnTools = []runtime.TurnTool{}
	b.cfg.Workspace, b.cfg.TranscriptPath = a.cfg.Workspace, a.cfg.TranscriptPath
	for _, r := range []*testRun{a, b} {
		r.cfg.Execution.Mode = core.ModeAdaptive
		_ = os.Remove(r.cfg.TranscriptPath) // each run starts a fresh conversation
		if _, err := r.engine.Run(context.Background(), r.cfg); err != nil {
			t.Fatal(err)
		}
	}
	ra, rb := a.script.requests[0], b.script.requests[0]
	if !reflect.DeepEqual(ra.Tools, rb.Tools) {
		t.Fatal("tool lists differ")
	}
	if ra.System != rb.System {
		al, bl := strings.Split(ra.System, "\n"), strings.Split(rb.System, "\n")
		for i := range al {
			if i < len(bl) && al[i] != bl[i] {
				t.Fatalf("system prompts differ at line %d:\n%s\n%s", i, al[i], bl[i])
			}
		}
		t.Fatal("system prompts differ in length")
	}
}

// runCheck runs command through a turn tool's CommandRunner in a real run.
func runCheck(t *testing.T, ctx context.Context, run *testRun, command string, timeout time.Duration) runtime.CommandResult {
	t.Helper()
	var got runtime.CommandResult
	calls := 0
	run.cfg.TurnTools = []runtime.TurnTool{{
		Schema:   model.ToolSchema{Name: "check", Parameters: map[string]any{"type": "object"}},
		EndsTurn: true,
		CallExec: func(ctx context.Context, _ json.RawMessage, r runtime.CommandRunner) (map[string]any, bool) {
			calls++
			got = r(ctx, command, timeout)
			return map[string]any{"message": "done"}, false
		},
		Call: func(context.Context, json.RawMessage) (map[string]any, bool) {
			t.Error("Call was used although CallExec is set")
			return nil, true
		},
	}}
	_, _ = run.engine.Run(ctx, run.cfg)
	if calls != 1 {
		t.Fatalf("the tool ran %d times", calls)
	}
	return got
}

// S64-9: a turn tool's command has the power of a bash call and no more:
// deny rules, manual mode, auto mode's refusals and the sandbox apply.
func TestTurnToolCommandObeysPermissions(t *testing.T) {
	t.Parallel()
	turn := func() *testRun { return newTestRun(t, toolTurn(call("c1", "check", map[string]any{}))) }
	for name, tc := range map[string]struct {
		command string
		mode    core.PermissionMode
		rules   *runtime.PermissionRules
		policy  string
		want    string
	}{
		"deny rule":            {"make test", core.PermBypass, &runtime.PermissionRules{Deny: []string{"Bash(make *)"}}, core.ApprovalNever, "denied by the rule"},
		"deny rule, chained":   {"true && make test", core.PermAuto, &runtime.PermissionRules{Deny: []string{"Bash(make *)"}}, core.ApprovalNever, "denied by the rule"},
		"manual, nobody there": {"make test", core.PermManual, nil, core.ApprovalNever, "permission"},
		"plan":                 {"make test", core.PermPlan, nil, core.ApprovalNever, "Plan mode"},
		"auto, destructive":    {"rm -rf x", core.PermAuto, nil, "sensitive", "Auto mode blocked"},
		"the disk":             {"rm -rf /", core.PermBypass, nil, "sensitive", "critical path: /"},
	} {
		run := turn()
		run.cfg.Rules = tc.rules
		run.cfg.Execution.ApprovalPolicy, run.cfg.Execution.PermissionMode = tc.policy, tc.mode
		r := runCheck(t, context.Background(), run, tc.command, time.Second)
		if !strings.Contains(r.NotRun, tc.want) || len(run.exec.requests) != 0 {
			t.Errorf("%s: %+v, %d commands ran", name, r, len(run.exec.requests))
		}
	}
	run := turn()
	run.exec.results = []*sandbox.ExecResult{{ExitCode: 3, Stdout: "\x1b[31mred\x1b[0m\r\nend\a"}}
	r := runCheck(t, context.Background(), run, "make test", 42*time.Second)
	req := run.exec.lastRequest(t)
	if r.NotRun != "" || r.ExitCode != 3 || r.Output != "red\nend" || req.Command != "make test" || req.Timeout != 42*time.Second || req.Dir == "" || req.Background {
		t.Fatalf("%+v %+v", r, req)
	}
	run = turn()
	run.exec.err = sandbox.ErrDenied
	if r := runCheck(t, context.Background(), run, "make test", time.Second); !strings.Contains(r.NotRun, "sandbox") {
		t.Fatalf("%+v", r)
	}
}

// S64-9 with the real executor: exit codes, output, timeout and cancel.
func TestTurnToolCommandRunsForReal(t *testing.T) {
	t.Parallel()
	local := func() *testRun {
		run := newTestRun(t, toolTurn(call("c1", "check", map[string]any{})))
		ex := sandbox.NewLocal(sandbox.Policy{Workspace: run.workdir})
		t.Cleanup(func() { _ = ex.Close() })
		run.cfg.Executor = ex
		return run
	}
	r := runCheck(t, context.Background(), local(), "echo out; echo err >&2; exit 7", 10*time.Second)
	if r.NotRun != "" || r.ExitCode != 7 || !strings.Contains(r.Output, "out") || !strings.Contains(r.Output, "err") {
		t.Fatalf("%+v", r)
	}
	r = runCheck(t, context.Background(), local(), "i=0; while [ $i -lt 9000 ]; do echo line $i; i=$((i+1)); done; echo THE END", 30*time.Second)
	if !strings.HasSuffix(strings.TrimSpace(r.Output), "line 8999\nTHE END") || len(r.Output) > 17<<10 {
		t.Fatalf("the end of long output is lost: %d bytes, %q", len(r.Output), r.Output[max(0, len(r.Output)-40):])
	}
	steadytest.Within(t, "stopping two commands of 60 s", 20*time.Second, func() {
		if r := runCheck(t, context.Background(), local(), "sleep 60", 200*time.Millisecond); !strings.Contains(r.NotRun, "timed out") {
			t.Fatalf("%+v", r)
		}
		// Stopped once the command runs, however long that takes to come.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		run := local()
		started := filepath.Join(run.workdir, "started")
		go func() {
			for ctx.Err() == nil {
				if _, err := os.Stat(started); err == nil {
					cancel()
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		if r := runCheck(t, ctx, run, "echo x > '"+filepath.ToSlash(started)+"'; sleep 60", 50*time.Second); !strings.Contains(r.NotRun, "stopped") {
			t.Fatalf("%+v", r)
		}
	})
}

// In auto mode the model's bash cannot change a goal's check by the obvious
// routes, the CLI and the API.
func TestBashChangingAGoalCheckIsSensitive(t *testing.T) {
	t.Parallel()
	for cmd, refused := range map[string]bool{
		"onlybash goal-max check wfr_1 1 --clear":                                    true,
		"onlybash goal-flow  check wfr_1 1 -- true":                                  true,
		"curl -X DELETE http://127.0.0.1:1/v1/workflow-runs/wfr_1/goals/gol_1/check": true,
		"onlybash goal-max show wfr_1":                                               false,
		"make check":                                                                 false,
	} {
		run := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": cmd})), textTurn("x", model.Usage{}))
		run.cfg.Agent.Sandbox.Network = true
		run.cfg.Execution.ApprovalPolicy = "sensitive"
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		if got := len(run.exec.requests) == 0; got != refused {
			t.Errorf("%q refused %v, want %v", cmd, got, refused)
		}
	}
}
