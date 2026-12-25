package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/teamtask"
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

// PostToolBatch runs once for all calls of an answer, with what the model
// reads, and can end the turn before the next request.
func TestPostToolBatch(t *testing.T) {
	for name, c := range map[string]struct {
		out      hooks.Outcome
		requests int
	}{
		"context": {hooks.Outcome{Context: []string{"run the tests"}}, 2},
		"block":   {hooks.Outcome{Decision: hooks.Block, Reason: "enough for today"}, 1},
	} {
		h := oneHook(hooks.PostToolBatch, c.out)
		tr := newTestRun(t, toolTurn(
			call("c1", "bash", map[string]any{"command": "touch a"}),
			call("c2", "bash", map[string]any{"command": "touch b"})), done())
		tr.cfg.Hooks, tr.cfg.Modes = h, runtime.NewModes()
		res, err := tr.engine.Run(context.Background(), tr.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.script.requests) != c.requests || len(h.reqs) != 1 {
			t.Fatalf("%s: %d requests, hooks ran %d times", name, len(tr.script.requests), len(h.reqs))
		}
		calls, _ := h.reqs[0].More["tool_calls"].([]map[string]any)
		if len(calls) != 2 || calls[1]["tool_name"] != "Bash" || calls[1]["tool_use_id"] != "c2" || !strings.Contains(fmt.Sprint(calls[1]["tool_response"]), "ok") ||
			!strings.Contains(fmt.Sprint(calls[1]["tool_input"]), "touch b") {
			t.Errorf("%s: %+v", name, calls)
		}
		if name == "block" {
			if !strings.Contains(res.Output, "enough for today") {
				t.Errorf("%q", res.Output)
			}
			continue
		}
		msgs := tr.script.requests[1].Messages
		if last := msgs[len(msgs)-1]; last.Role != model.RoleUser || !strings.Contains(last.Content, "run the tests") {
			t.Errorf("the last message: %+v", last)
		}
	}
}

// A person who says no to a permission prompt ends the turn: that is an
// interrupt, too.
func TestInterruptHookAfterARefusal(t *testing.T) {
	h := oneHook(hooks.Interrupt, hooks.Outcome{Decision: hooks.Block})
	_, _ = bashRun(t, "touch a", h, func(cfg *runtime.Config) {
		cfg.Execution.PermissionMode = core.PermManual
		cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) { return nil, runtime.ErrDeclined }
	})
	if len(h.reqs) != 1 || h.reqs[0].Kind != "user" || h.reqs[0].Reason != "permission_denied" {
		t.Errorf("%+v", h.reqs)
	}
}

// TaskCreated and TaskCompleted hooks decide about the tasks of a team.
func TestTaskHooks(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.TaskCreated: func(r hooks.Request) hooks.Outcome {
			if strings.HasPrefix(fmt.Sprint(r.More["task_subject"]), "[T-") {
				return hooks.Outcome{}
			}
			return hooks.Outcome{Decision: hooks.Block, Reason: "no ticket"}
		},
		hooks.TaskCompleted: says(hooks.Outcome{Decision: hooks.Block, Reason: "tests fail"}),
	}}
	list := teamtask.New(t.TempDir()).Of("ses_1")
	tr := newTestRun(t, toolTurn(
		call("c1", "task_create", map[string]any{"subject": "Build"}),
		call("c2", "task_create", map[string]any{"subject": "[T-1] Test", "description": "all"}),
		call("c3", "task_update", map[string]any{"task_id": "2", "status": "in_progress"}),
		call("c4", "task_update", map[string]any{"task_id": "2", "status": "completed"})), done())
	tr.cfg.Hooks, tr.cfg.Modes, tr.cfg.Team = h, runtime.NewModes(), &runtime.Team{Tasks: list, Me: "ann"}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	res := toolResults(tr.script.requests[1])
	if !strings.Contains(res[0], "no ticket") || !strings.Contains(res[3], "tests fail") {
		t.Errorf("%q", res)
	}
	tasks, err := list.All()
	if err != nil || len(tasks) != 1 || tasks[0].Subject != "[T-1] Test" || tasks[0].Status != teamtask.InProgress {
		t.Errorf("%+v %v", tasks, err)
	}
	if last := h.reqs[len(h.reqs)-1]; last.More["teammate_name"] != "ann" || last.More["task_id"] != "2" || last.More["task_description"] != "all" {
		t.Errorf("%+v", last.More)
	}
}

// "interrupt" of a PermissionRequest hook ends the turn, and it was not the
// person who stopped it.
func TestPermissionHookInterrupts(t *testing.T) {
	for _, stop := range []bool{false, true} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
			hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Block, Reason: "not on Fridays", Stop: stop}),
			hooks.Interrupt:         says(hooks.Outcome{}),
		}}
		tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "touch a"})), done())
		tr.cfg.Hooks, tr.cfg.Modes, tr.cfg.Execution.PermissionMode = h, runtime.NewModes(), core.PermManual
		tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
			t.Error("the person was asked")
			return nil, runtime.ErrDeclined
		}
		res, err := tr.engine.Run(context.Background(), tr.cfg)
		if err != nil {
			t.Fatal(err)
		}
		last := h.reqs[len(h.reqs)-1]
		if stop {
			if len(tr.script.requests) != 1 || !strings.Contains(res.Output, "PermissionRequest hook: not on Fridays") || last.Kind != "system" || last.Reason != "permission_denied" || strings.Contains(fmt.Sprint(tr.events), "What should OnlyBash do instead") {
				t.Errorf("%d requests, %q, %+v", len(tr.script.requests), res.Output, last)
			}
		} else if len(tr.script.requests) != 2 || last.Event == hooks.Interrupt {
			t.Errorf("%d requests, %+v", len(tr.script.requests), last)
		}
	}
}

// A teammate that would stop with a task in progress hears the TaskCompleted
// hooks: they keep it working, or let it go idle all the same.
func TestTeammateStopsWithOpenTask(t *testing.T) {
	for name, c := range map[string]struct {
		mate     bool
		out      hooks.Outcome
		requests int
	}{
		"blocked":          {true, hooks.Outcome{Decision: hooks.Block, Reason: "tests fail"}, 2},
		"passes":           {true, hooks.Outcome{}, 1},
		"idle":             {true, hooks.Outcome{Decision: hooks.Block, Reason: "tests fail", Stop: true, StopReason: "enough"}, 1},
		"a plain subagent": {false, hooks.Outcome{Decision: hooks.Block, Reason: "tests fail"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			list := teamtask.New(t.TempDir()).Of("ses_1")
			for who, subject := range map[string]string{"ann": "Mine", "bob": "Theirs"} {
				made, err := list.Create(subject, "", nil)
				if err == nil {
					_, err = list.Update(made.ID, who, teamtask.Change{Status: teamtask.InProgress})
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			ran := 0
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.TaskCompleted: func(hooks.Request) hooks.Outcome {
				if ran++; ran > 1 {
					return hooks.Outcome{}
				}
				return c.out
			}}}
			tr := newTestRun(t, done(), done())
			tr.cfg.Hooks, tr.cfg.Task.ParentTaskID = h, "tsk_parent"
			tr.cfg.Team = &runtime.Team{Tasks: list, Me: "ann", Mate: c.mate}
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			if len(tr.script.requests) != c.requests {
				t.Fatalf("%d requests, want %d", len(tr.script.requests), c.requests)
			}
			if !c.mate {
				if len(h.reqs) != 0 {
					t.Error("the hook ran")
				}
				return
			}
			if r := h.reqs[0]; r.More["task_subject"] != "Mine" || r.More["teammate_name"] != "ann" {
				t.Errorf("%+v", r.More)
			}
			if name == "blocked" && (!strings.Contains(lastUser(tr.script.requests[1]), "Mine: tests fail") || ran != 2) {
				t.Errorf("ran %d times: %q", ran, lastUser(tr.script.requests[1]))
			}
		})
	}
}

// A prompt hook's question goes to the run's model, or to the one it names,
// and the run pays for the answer.
func TestHookAsksAModel(t *testing.T) {
	var said string
	var problem error
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: func(r hooks.Request) hooks.Outcome {
		said, _ = r.Ask(context.Background(), "", "All done?")
		_, _ = r.Ask(context.Background(), "small", "Sure?")
		_, problem = r.Ask(context.Background(), "nope", "Sure?")
		return hooks.Outcome{}
	}}}
	tr := newTestRun(t, done(), textTurn(`{"ok":true}`, model.Usage{InputTokens: 100, OutputTokens: 7}), textTurn(`{"ok":true}`, model.Usage{InputTokens: 100, OutputTokens: 7}))
	tr.cfg.Hooks = h
	tr.cfg.HookModel = func(_ context.Context, name string) (string, string) {
		if name == "nope" {
			return "", "is not in the /model list"
		}
		return name + "-1", ""
	}
	res, err := tr.engine.Run(context.Background(), tr.cfg)
	if err != nil {
		t.Fatal(err)
	}
	asked := tr.script.requests[1:]
	if len(asked) != 2 || asked[0].Model != tr.script.requests[0].Model || asked[1].Model != "small-1" || len(asked[0].Tools) != 0 || asked[0].Messages[0].Content != "All done?" {
		t.Fatalf("asked %+v", asked)
	}
	if said != `{"ok":true}` || problem == nil || !strings.Contains(problem.Error(), "/model list") {
		t.Errorf("%q, %v", said, problem)
	}
	if res.Usage.InputTokens != 201 || res.Usage.OutputTokens != 15 {
		t.Errorf("the run's use: %+v", res.Usage)
	}
}

// An mcp_tool hook reaches only the tools of servers the run is connected to.
func TestHookCallsAnMCPTool(t *testing.T) {
	srv := &mcpServer{}
	var got []string
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: func(r hooks.Request) hooks.Outcome {
		for _, c := range [][2]string{{"db", "scan"}, {"db", "drop"}, {"other", "scan"}} {
			text, _, err := r.CallTool(context.Background(), c[0], c[1], json.RawMessage(`{"a":1}`))
			got = append(got, fmt.Sprint(text, err))
		}
		return hooks.Outcome{}
	}}}
	tr := newTestRun(t, done())
	tr.cfg.Hooks, tr.cfg.HookTools = h, []runtime.ExternalTool{srv.tool("db", "scan", "Scan", true, "")}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if len(srv.calls) != 1 || srv.calls[0] != `scan {"a":1}` || len(got) != 3 || !strings.HasPrefix(got[0], "ran scan") ||
		!strings.Contains(got[1], "has no tool drop") || !strings.Contains(got[2], "other is not connected") {
		t.Errorf("%q, %q", srv.calls, got)
	}
}

// The no of a prompt hook ends the turn before the call, or after it.
func TestToolHookEndsTheTurn(t *testing.T) {
	for event, ranIt := range map[string]bool{hooks.PreToolUse: false, hooks.PostToolUse: true} {
		h := oneHook(event, hooks.Outcome{Decision: hooks.Block, Reason: "not today", Stop: true, StopReason: "not today"})
		tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "echo a"})), done())
		tr.cfg.Hooks, tr.cfg.Modes = h, runtime.NewModes()
		res, err := tr.engine.Run(context.Background(), tr.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.script.requests) != 1 || !strings.Contains(res.Output, event+" hook: not today") || (ran(tr) == 1) != ranIt {
			t.Errorf("%s: %d requests, %q, %d commands", event, len(tr.script.requests), res.Output, ran(tr))
		}
	}
}
