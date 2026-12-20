package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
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
