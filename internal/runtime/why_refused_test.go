package runtime_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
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
	refusal := func(source, command string) map[string]any {
		_, run := blockRun(t, runtime.NewModes(), func(c *runtime.Config) {
			c.Rules = &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}, Source: map[string]string{"Bash(touch *)": source}}
		}, command)
		end := lastOf(run, "tool.end")
		if end["refused"] == nil {
			t.Fatalf("it ran: %v", end)
		}
		parts, _ := end["refusal"].(map[string]any)
		return parts
	}
	if got, want := refusal(settings, "touch x"), (map[string]any{"by": "rule", "rule": "Bash(touch *)", "source": settings}); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := refusal("the agent file x", "touch x"); fmt.Sprint(got) != "map[by:rule from:the agent file x rule:Bash(touch *)]" {
		t.Errorf("a source in English words: %v", got)
	}
	if got := refusal(settings, "rm -rf d0"); fmt.Sprint(got) != "map[by:auto_mode]" {
		t.Errorf("a fixed check of auto mode: %v", got)
	}
	outside := filepath.ToSlash(filepath.Join(t.TempDir(), "x")) // for the shell of Windows too
	got := refusal(settings, "cp a "+outside)
	if want := fmt.Sprintf("[map[files:%s why:outside]]", outside); got["by"] != "auto_mode" || filepath.ToSlash(fmt.Sprint(got["writes"])) != want {
		t.Errorf("a file outside the project: %v", got)
	}
	if got := refusal(settings, "cp a .git/config"); fmt.Sprint(got["writes"]) != "[map[files:.git/config why:protected]]" {
		t.Errorf("a protected file: %v", got)
	}
}

// A long reason of a hook says that it is cut, and where the rest is.
func TestHookReasonInPartsIsWhole(t *testing.T) {
	t.Parallel()
	_, run := blockRun(t, runtime.NewModes(), func(c *runtime.Config) {
		c.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{"PreToolUse": says(hooks.Outcome{Decision: hooks.Block, Reason: strings.Repeat("x", 10_100)})}}
	}, "ls")
	end := lastOf(run, "tool.end")
	parts, _ := end["refusal"].(map[string]any)
	reason := fmt.Sprint(parts["reason"])
	if parts["by"] != "hook" || !strings.Contains(reason, "[cut") || !strings.HasSuffix(fmt.Sprint(end["refused"]), reason) {
		t.Errorf("by %v, the end of the reason: %q", parts["by"], reason[max(0, len(reason)-80):])
	}
}

// A file that a rule closes is named: the rule can be a pattern.
func TestRefusedReadNamesTheFile(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, toolTurn(call("r", "read", map[string]any{"path": "secret.env"})), done())
	run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Read(*.env)"}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	parts, _ := lastOf(run, "tool.end")["refusal"].(map[string]any)
	if parts["by"] != "rule" || filepath.Base(fmt.Sprint(parts["path"])) != "secret.env" {
		t.Errorf("%v", lastOf(run, "tool.end"))
	}
}

// The list of what auto mode blocked has the same parts.
func TestBlockInParts(t *testing.T) {
	t.Parallel()
	modes := runtime.NewModes()
	blockRun(t, modes, nil, "cp a .git/config")
	blocks := modes.AutoBlocks("ses_b")
	if len(blocks) != 1 || fmt.Sprint(blocks[0].Refusal) != "map[by:auto_mode writes:[map[files:.git/config why:protected]]]" {
		t.Errorf("%+v", blocks)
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
