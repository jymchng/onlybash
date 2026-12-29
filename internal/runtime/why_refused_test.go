package runtime_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func lastOf(run *testRun, kind string) map[string]any {
	var data map[string]any
	for _, ev := range run.events {
		if ev.Type == kind {
			data = ev.Data
		}
	}
	return data
}

// A client that speaks another language reads why a call did not run in
// parts, and which limit ended a turn, not the English words (card #534).
func TestRefusalInParts(t *testing.T) {
	t.Parallel()
	settings := filepath.Join(t.TempDir(), "settings.json")
	refusal := func(mode core.PermissionMode, source, command string) map[string]any {
		run := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": command})), textTurn("done", model.Usage{InputTokens: 5}))
		run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}, Source: map[string]string{"Bash(touch *)": source}}
		run.cfg.Execution.PermissionMode = mode
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		end := lastOf(run, "tool.end")
		if end["refused"] == nil {
			t.Fatalf("it ran: %v", end)
		}
		parts, _ := end["refusal"].(map[string]any)
		return parts
	}
	if got, want := refusal(core.PermAuto, settings, "touch x"), (map[string]any{"by": "rule", "rule": "Bash(touch *)", "source": settings}); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := refusal(core.PermAuto, "the agent file x", "touch x"); fmt.Sprint(got) != "map[by:rule rule:Bash(touch *)]" {
		t.Errorf("a source in English words: %v", got)
	}
	if got := refusal(core.PermAuto, settings, "rm -rf ../else"); fmt.Sprint(got) != "map[by:auto_mode]" {
		t.Errorf("a fixed check of auto mode: %v", got)
	}
}

func TestLimitInParts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		set  func(*core.ExecutionConfig)
		want string
	}{
		{"tokens", func(e *core.ExecutionConfig) { e.MaxTokens = 100 }, "map[kind:tokens max:100 used:120]"},
		{"turns", func(e *core.ExecutionConfig) { e.MaxTurns = 1 }, "map[kind:turns max:1]"},
	} {
		note := func(id string) *model.Response {
			return toolTurn(call(id, "transcript", map[string]any{"action": "append", "content": "note"}))
		}
		run := newTestRun(t, note("a"), note("b"), textTurn("done", model.Usage{InputTokens: 5}))
		c.set(&run.cfg.Execution)
		if _, err := run.engine.Run(context.Background(), run.cfg); err == nil {
			t.Fatalf("%s: no end", c.name)
		}
		if got := fmt.Sprint(lastOf(run, "task.failed")["limit"]); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
