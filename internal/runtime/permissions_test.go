package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// permRun runs one turn that writes a file and runs a command, in mode,
// answering any permission prompt with answer ("" = no prompt expected).
func permRun(t *testing.T, mode core.PermissionMode, answer string) (results []string, asked []core.Question, tr *testRun) {
	t.Helper()
	tr = newTestRun(t,
		toolTurn(
			call("c1", "write", map[string]any{"path": "a.txt", "content": "x"}),
			call("c2", "bash", map[string]any{"command": "touch b.txt && echo made"}),
		),
		textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.PermissionMode = mode
	tr.cfg.Session = &core.Session{ID: "ses_perm"}
	tr.cfg.Modes = runtime.NewModes()
	tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = append(asked, qs...)
		if answer == "" {
			t.Fatalf("unexpected prompt: %s", qs[0].Question)
		}
		if answer == "esc" {
			return nil, runtime.ErrDeclined
		}
		for _, o := range qs[0].Options {
			if strings.HasPrefix(o.Label, answer) {
				return map[string]string{qs[0].Question: o.Label}, nil
			}
		}
		return map[string]string{qs[0].Question: answer}, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(tr.script.requests) > 1 {
		results = toolResults(tr.script.requests[1])
	}
	return results, asked, tr
}

func exists(tr *testRun, name string) bool {
	if name == "b.txt" { // made by the command: did it run?
		tr.exec.mu.Lock()
		defer tr.exec.mu.Unlock()
		return len(tr.exec.requests) > 0
	}
	_, err := os.Stat(filepath.Join(tr.cfg.Workspace, name))
	return err == nil
}

func TestPermissionModes(t *testing.T) {
	t.Run("auto runs both", func(t *testing.T) {
		_, asked, tr := permRun(t, core.PermAuto, "")
		if len(asked) != 0 || !exists(tr, "a.txt") || !exists(tr, "b.txt") {
			t.Fatalf("asked %d", len(asked))
		}
	})
	t.Run("bypass runs both", func(t *testing.T) {
		_, _, tr := permRun(t, core.PermBypass, "")
		if !exists(tr, "a.txt") || !exists(tr, "b.txt") {
			t.Fatal("not run")
		}
	})
	t.Run("acceptEdits edits and runs simple file commands", func(t *testing.T) {
		_, asked, tr := permRun(t, core.PermAcceptEdits, "")
		if len(asked) != 0 || !exists(tr, "a.txt") || !exists(tr, "b.txt") {
			t.Fatalf("asked %d", len(asked))
		}
	})
	t.Run("manual asks; yes runs", func(t *testing.T) {
		_, asked, tr := permRun(t, core.PermManual, "Yes")
		if len(asked) != 2 || !exists(tr, "a.txt") || !exists(tr, "b.txt") {
			t.Fatalf("asked %d", len(asked))
		}
		if !strings.Contains(asked[1].Question, "touch b.txt") || asked[1].Header != "Bash command" {
			t.Fatalf("prompt: %+v", asked[1])
		}
	})
	t.Run("manual: allow all edits switches to acceptEdits", func(t *testing.T) {
		_, asked, tr := permRun(t, core.PermManual, "Yes, ")
		if m, _ := tr.cfg.Modes.Get("ses_perm"); m != core.PermAcceptEdits {
			t.Fatalf("mode = %q", m)
		}
		// The command was then covered by acceptEdits (touch), so only the
		// edit asked.
		if len(asked) != 1 {
			t.Fatalf("asked %d", len(asked))
		}
	})
	t.Run("manual: no stops the turn", func(t *testing.T) {
		res, _, tr := permRun(t, core.PermManual, "No")
		if exists(tr, "a.txt") || exists(tr, "b.txt") {
			t.Fatal("ran after no")
		}
		if len(tr.script.requests) != 1 {
			t.Fatalf("the turn went on: %d requests", len(tr.script.requests))
		}
		_ = res
	})
	t.Run("plan refuses changes", func(t *testing.T) {
		res, asked, tr := permRun(t, core.PermPlan, "")
		if len(asked) != 0 || exists(tr, "a.txt") || exists(tr, "b.txt") {
			t.Fatal("plan mode changed files")
		}
		if !strings.Contains(res[0], "Plan mode is on") || !strings.Contains(res[1], "read-only") {
			t.Fatalf("results: %v", res)
		}
		if !strings.Contains(tr.script.requests[0].Messages[len(tr.script.requests[0].Messages)-1].Content, "Plan mode is on") {
			t.Fatal("no plan reminder")
		}
	})
}

func TestAutoModeBlocksRiskyCommands(t *testing.T) {
	tr := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "rm -rf /tmp/whatever"})),
		textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
		t.Fatal("auto mode prompted")
		return nil, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if res := toolResults(tr.script.requests[1]); !strings.Contains(res[0], "Auto mode blocked") {
		t.Fatalf("result: %v", res)
	}
}

func TestExitPlanMode(t *testing.T) {
	tr := newTestRun(t,
		toolTurn(call("c1", "exit_plan_mode", map[string]any{"plan": "1. edit a.txt"})),
		toolTurn(call("c2", "write", map[string]any{"path": "a.txt", "content": "x"})),
		textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.PermissionMode = core.PermPlan
	tr.cfg.Session = &core.Session{ID: "ses_plan"}
	tr.cfg.Modes = runtime.NewModes()
	var events []string
	prev := tr.cfg.Events
	tr.cfg.Events = func(ev core.Event) {
		if ev.Type == "permission.mode" {
			events = append(events, ev.Data["mode"].(string))
		}
		if prev != nil {
			prev(ev)
		}
	}
	tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		if qs[0].Header != "Plan" || !strings.Contains(qs[0].Question, "1. edit a.txt") {
			t.Fatalf("plan prompt: %+v", qs[0])
		}
		return map[string]string{qs[0].Question: "Yes, and auto-accept edits"}, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if !exists(tr, "a.txt") || len(events) != 1 || events[0] != "acceptEdits" {
		t.Fatalf("after approval: file=%v events=%v", exists(tr, "a.txt"), events)
	}
}

// The model turns plan mode on by itself; then nothing changes until the
// person approves the plan, and the mode from before is offered back.
func TestEnterPlanMode(t *testing.T) {
	for _, c := range []struct {
		from    core.PermissionMode
		noAuto  bool
		between core.PermissionMode // chosen by the person before the plan is there
		label   string
		want    string
	}{
		{core.PermAuto, false, "", "Yes, and use auto mode", "auto"},
		{core.PermAuto, true, "", "Yes, and auto-accept edits", "acceptEdits"},
		{core.PermBypass, false, "", "Yes, and go back to bypassing permissions", "bypassPermissions"},
		{core.PermManual, false, "", "Yes, and auto-accept edits", "acceptEdits"},
		{core.PermAuto, false, core.PermManual, "Yes, and auto-accept edits", "acceptEdits"},
	} {
		tr := newTestRun(t,
			toolTurn(call("c1", "enter_plan_mode", map[string]any{})),
			toolTurn(call("c2", "bash", map[string]any{"command": "touch early.txt"})),
			toolTurn(call("c3", "exit_plan_mode", map[string]any{"plan": "1. touch"})),
			textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
		)
		tr.cfg.Execution.PermissionMode, tr.cfg.NoAuto = c.from, c.noAuto
		tr.cfg.Session = &core.Session{ID: "ses_plan"}
		tr.cfg.Modes = runtime.NewModes()
		var modes []string
		tr.cfg.Events = func(ev core.Event) {
			if ev.Type == "permission.mode" {
				modes = append(modes, ev.Data["mode"].(string))
				if c.between != "" && len(modes) == 1 {
					_ = tr.cfg.Modes.Set("ses_plan", c.between)
					_ = tr.cfg.Modes.Set("ses_plan", core.PermPlan)
				}
			}
		}
		asked := ""
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked = qs[0].Options[0].Label
			return map[string]string{qs[0].Question: asked}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if exists(tr, "early.txt") {
			t.Errorf("%s: a command changed something in plan mode", c.from)
		}
		if asked != c.label || len(modes) != 2 || modes[0] != "plan" || modes[1] != c.want {
			t.Errorf("%s: offered %q, modes %v; want %q, %s", c.from, asked, modes, c.label, c.want)
		}
	}
	// Nobody to approve a plan, or a subagent: the tool is not there.
	for name, change := range map[string]func(*runtime.Config){
		"nobody":   func(cfg *runtime.Config) { cfg.Ask = nil },
		"subagent": func(cfg *runtime.Config) { cfg.Task = &core.Task{ID: "tsk_c", ParentTaskID: "tsk_p"} },
	} {
		tr := newTestRun(t, textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
		tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) { return nil, nil }
		change(&tr.cfg)
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		for _, tool := range tr.script.requests[0].Tools {
			if tool.Name == "enter_plan_mode" {
				t.Errorf("%s: has enter_plan_mode", name)
			}
		}
	}
	// A copy of the conversation has its tools, but does not change its mode.
	tr := newTestRun(t, toolTurn(call("c1", "enter_plan_mode", map[string]any{})), textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
	tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) { return nil, nil }
	tr.cfg.Task, tr.cfg.Fork = &core.Task{ID: "tsk_c", ParentTaskID: "tsk_p"}, &runtime.Fork{SessionID: "ses_p"}
	tr.cfg.Events = func(ev core.Event) {
		if ev.Type == "permission.mode" {
			t.Error("a copy turned plan mode on")
		}
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	last := tr.script.requests[1].Messages
	if got := last[len(last)-1].Content; !strings.Contains(got, "only the main agent") {
		t.Errorf("a copy was told %q", got)
	}
}

// Settings rules: allow skips the prompt in manual mode, deny refuses even
// in bypass mode, and dontAsk refuses what it would otherwise ask about.
func TestPermissionRulesAndDontAsk(t *testing.T) {
	run := func(mode core.PermissionMode, rules *runtime.PermissionRules) ([]string, int) {
		tr := newTestRun(t,
			toolTurn(call("c1", "bash", map[string]any{"command": "touch b.txt"})),
			textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
		)
		tr.cfg.Execution.PermissionMode = mode
		tr.cfg.Rules = rules
		prompts := 0
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			prompts++
			return map[string]string{qs[0].Question: "Yes"}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		return toolResults(tr.script.requests[1]), prompts
	}
	if res, n := run(core.PermManual, &runtime.PermissionRules{Allow: []string{"Bash(touch *)"}}); n != 0 || strings.Contains(res[0], "error") {
		t.Fatalf("allow rule: prompts %d, %v", n, res)
	}
	if res, n := run(core.PermBypass, &runtime.PermissionRules{Deny: []string{"Bash(touch:*)"}}); n != 0 || !strings.Contains(res[0], "denied by the rule") {
		t.Fatalf("deny in bypass: prompts %d, %v", n, res)
	}
	if res, n := run(core.PermDontAsk, nil); n != 0 || !strings.Contains(res[0], "dontAsk") {
		t.Fatalf("dontAsk: prompts %d, %v", n, res)
	}
	if _, n := run(core.PermAcceptEdits, &runtime.PermissionRules{Ask: []string{"Bash(touch *)"}}); n != 1 {
		t.Fatalf("ask rule: prompts %d", n)
	}
}

func TestPermissionPromptTool(t *testing.T) {
	tr := newTestRun(t,
		toolTurn(
			call("c1", "write", map[string]any{"path": "a.txt", "content": "x"}),
			call("c2", "bash", map[string]any{"command": "touch b.txt && echo made"}),
		),
		textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.PermissionMode = core.PermManual
	tr.cfg.Session = &core.Session{ID: "ses_ppt"}
	tr.cfg.Modes = runtime.NewModes()
	tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
		t.Fatal("the user was asked; the prompt tool should answer")
		return nil, nil
	}
	var seen []string
	tr.cfg.ExternalTools = []runtime.ExternalTool{{
		Schema: model.ToolSchema{Name: "mcp__perm__approve", Parameters: map[string]any{"type": "object"}},
		Call: func(_ context.Context, args json.RawMessage) (string, bool, error) {
			seen = append(seen, string(args))
			if strings.Contains(string(args), `"tool_name":"Write"`) {
				return `{"behavior":"allow"}`, false, nil
			}
			return `{"behavior":"deny","message":"No shell commands today."}`, false, nil
		},
	}}
	tr.cfg.Task.Metadata = map[string]string{"permission_prompt_tool": "mcp__perm__approve"}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	results := toolResults(tr.script.requests[1])
	if len(seen) != 2 || !strings.Contains(seen[1], `"command":"touch b.txt && echo made"`) {
		t.Fatalf("prompt tool calls: %v", seen)
	}
	if !exists(tr, "a.txt") || exists(tr, "b.txt") || !strings.Contains(results[1], "No shell commands today.") {
		t.Fatalf("results %v", results)
	}
}

// A subagent of an interactive conversation has no Ask (no
// ask_user_question tool) but a PermissionAsk: in auto mode a risky command
// is refused like main's, never parked in the approval gate (where nobody
// answered and the agent hung); in default mode the person is asked.
func TestSubagentPermissionPrompts(t *testing.T) {
	gated := false
	tr := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "rm -rf /tmp/whatever"})),
		textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	tr.cfg.Approvals = func(context.Context, *core.Task, string, string) error {
		gated = true
		return nil
	}
	tr.cfg.PermissionAsk = func(context.Context, []core.Question) (map[string]string, error) {
		t.Fatal("auto mode prompted")
		return nil, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if res := toolResults(tr.script.requests[1]); gated || !strings.Contains(res[0], "Auto mode blocked") {
		t.Fatalf("gated=%v result: %v", gated, res)
	}

	var asked []core.Question
	tr = newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "touch b.txt"})),
		textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	tr.cfg.Execution.PermissionMode = core.PermManual
	tr.cfg.Session = &core.Session{ID: "ses_sub"}
	tr.cfg.Modes = runtime.NewModes()
	tr.cfg.Approvals = func(context.Context, *core.Task, string, string) error {
		t.Fatal("went to the approval gate instead of the person")
		return nil
	}
	tr.cfg.PermissionAsk = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = append(asked, qs...)
		return map[string]string{qs[0].Question: "Yes"}, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !exists(tr, "b.txt") {
		t.Fatalf("asked %d, ran %v", len(asked), exists(tr, "b.txt"))
	}
	for _, s := range tr.script.requests[0].Tools {
		if s.Name == "ask_user_question" {
			t.Fatal("a subagent must not get ask_user_question")
		}
	}
}

func TestTurnPermissionModeSelection(t *testing.T) {
	for _, tt := range []struct {
		name      string
		inherited bool
		live      core.PermissionMode
		during    bool // live mode chosen while a workflow was active
		task      core.PermissionMode
		ceiling   core.PermissionMode
		noBypass  bool
		noAuto    bool
		wantMode  core.PermissionMode
		wantWrite bool
	}{
		{name: "explicit turn replaces live mode", live: core.PermPlan, task: core.PermBypass, wantMode: core.PermBypass, wantWrite: true},
		{name: "inherited turn keeps live mode", inherited: true, live: core.PermPlan, task: core.PermAuto, wantMode: core.PermPlan},
		{name: "inherited bypass remains active", inherited: true, live: core.PermBypass, task: core.PermAuto, wantMode: core.PermBypass, wantWrite: true},
		{name: "inherited turn uses fallback", inherited: true, task: core.PermAuto, wantWrite: true},
		{name: "mode chosen during workflow overrides phase ceiling", inherited: true, live: core.PermBypass, during: true, task: core.PermAuto, ceiling: core.PermPlan, wantMode: core.PermBypass, wantWrite: true},
		{name: "start mode stays under phase ceiling", inherited: true, live: core.PermBypass, task: core.PermAuto, ceiling: core.PermPlan, wantMode: core.PermBypass, wantWrite: false},
		{name: "phase ceiling applies without live mode", inherited: true, task: core.PermAuto, ceiling: core.PermPlan, wantWrite: false},
		{name: "explicit turn mode stays under phase ceiling", task: core.PermBypass, ceiling: core.PermPlan, wantMode: core.PermBypass, wantWrite: false},
		{name: "managed bypass restriction stays active", inherited: true, live: core.PermBypass, task: core.PermAuto, noBypass: true, wantMode: core.PermBypass},
		{name: "managed bypass restriction survives mid-workflow override", inherited: true, live: core.PermBypass, during: true, task: core.PermAuto, ceiling: core.PermPlan, noBypass: true, wantMode: core.PermBypass, wantWrite: false},
		{name: "managed auto restriction stays active", inherited: true, live: core.PermAuto, task: core.PermBypass, noAuto: true, wantMode: core.PermAuto},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := newTestRun(t,
				toolTurn(call("write", "write", map[string]any{"path": "a.txt", "content": "x"})),
				textTurn("done", model.Usage{}),
			)
			tr.cfg.Session = &core.Session{ID: "ses_mode"}
			tr.cfg.Modes = runtime.NewModes()
			if tt.live != "" {
				if tt.during {
					tr.cfg.Modes.SetDuringWorkflow(tr.cfg.Session.ID, tt.live)
				} else {
					tr.cfg.Modes.Set(tr.cfg.Session.ID, tt.live)
				}
			}
			tr.cfg.Execution.PermissionMode = tt.task
			tr.cfg.InheritPermissionMode = tt.inherited
			tr.cfg.ModeCeiling = tt.ceiling
			tr.cfg.NoBypass, tr.cfg.NoAuto = tt.noBypass, tt.noAuto
			tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				// Manual mode under managed restrictions must not auto-approve.
				return map[string]string{qs[0].Question: "No"}, nil
			}
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			if got := exists(tr, "a.txt"); got != tt.wantWrite {
				t.Fatalf("file written = %v, want %v", got, tt.wantWrite)
			}
			if got, _ := tr.cfg.Modes.Get(tr.cfg.Session.ID); got != tt.wantMode {
				t.Fatalf("session mode = %q, want %q", got, tt.wantMode)
			}
		})
	}
}

func TestModesCeilingOverride(t *testing.T) {
	m := runtime.NewModes()
	m.Set("ses_a", core.PermBypass)
	if m.OverridesCeiling("ses_a") {
		t.Fatal("Set must not override a phase ceiling")
	}
	m.SetDuringWorkflow("ses_a", core.PermBypass)
	if !m.OverridesCeiling("ses_a") {
		t.Fatal("SetDuringWorkflow must override a phase ceiling")
	}
	m.ClearCeilingOverride("ses_a")
	if m.OverridesCeiling("ses_a") {
		t.Fatal("ClearCeilingOverride did not clear")
	}
	if got, ok := m.Get("ses_a"); !ok || got != core.PermBypass {
		t.Fatalf("mode = %q, %v; want bypassPermissions kept", got, ok)
	}
}

// S68-4: no permission rule, mode or approval is weaker (or stronger) when
// an MCP tool is reached through the on-demand mcp tool (PRD-068).
func TestOnDemandMCPPermissionParity(t *testing.T) {
	type outcome struct {
		ran   int
		asked string
		gated string
	}
	play := func(onDemand bool, mode core.PermissionMode, rules *runtime.PermissionRules, answer string, policy string) outcome {
		s := &mcpServer{}
		var out outcome
		c := func(id string) model.ToolCall {
			if onDemand {
				return raw(id, `{"server":"github","tool":"create_issue","arguments":{"title":"x"}}`)
			}
			return call(id, "mcp__github__create_issue", map[string]any{"title": "x"})
		}
		// Twice, so "don't ask again" is compared too.
		mcpRun(t, []runtime.ExternalTool{s.tool("github", "create_issue", "Create", onDemand, issueSchema)}, func(tr *testRun) {
			tr.cfg.Modes = runtime.NewModes()
			tr.cfg.Rules = rules
			tr.cfg.Execution.PermissionMode = mode
			tr.cfg.Execution.ApprovalPolicy = policy
			tr.cfg.Approvals = func(_ context.Context, _ *core.Task, action, detail string) error {
				out.gated += action + " " + detail + "\n"
				return nil
			}
			if answer == "" {
				return
			}
			tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				out.asked += qs[0].Question + "\n"
				for _, o := range qs[0].Options {
					if strings.HasPrefix(o.Label, answer) {
						return map[string]string{qs[0].Question: o.Label}, nil
					}
				}
				return nil, runtime.ErrDeclined
			}
		}, c("c1"), c("c2"))
		out.ran = len(s.calls)
		return out
	}
	modes := []core.PermissionMode{core.PermAuto, core.PermManual, core.PermAcceptEdits, core.PermPlan, core.PermBypass, core.PermDontAsk}
	patterns := []string{"mcp__github__create_issue", "mcp__github", "mcp__github__*", "mcp__other", "mcp"}
	prompted, ran, refused := 0, 0, 0
	for _, mode := range modes {
		for _, kind := range []string{"none", "allow", "ask", "deny"} {
			for _, p := range patterns {
				rules := &runtime.PermissionRules{}
				switch kind {
				case "allow":
					rules.Allow = []string{p}
				case "ask":
					rules.Ask = []string{p}
				case "deny":
					rules.Deny = []string{p}
				}
				if kind == "deny" && p == "mcp" {
					continue // takes the mcp tool itself away: stricter on purpose
				}
				for _, answer := range []string{"Yes, and don't ask again", "No", ""} {
					for _, policy := range []string{core.ApprovalNever, core.ApprovalAlways} {
						eager, lazy := play(false, mode, rules, answer, policy), play(true, mode, rules, answer, policy)
						if eager != lazy {
							t.Errorf("%s, %s %s, answer %q, policy %s: eager %+v, on demand %+v", mode, kind, p, answer, policy, eager, lazy)
						}
						if lazy.asked != "" {
							prompted++
						}
						if lazy.ran > 0 {
							ran++
						} else {
							refused++
						}
					}
				}
			}
		}
	}
	if prompted == 0 || ran == 0 || refused == 0 {
		t.Fatalf("matrix proves nothing: prompted %d, ran %d, refused %d", prompted, ran, refused)
	}
}
