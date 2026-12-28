package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// deferring is a print-mode conversation whose hook puts off "touch a" until
// say is something else.
type deferring struct {
	t   *testing.T
	tr  *testRun
	say hooks.Outcome
	h   *fakeHooks
}

func newDeferring(t *testing.T, turns ...*model.Response) *deferring {
	d := &deferring{t: t, tr: newTestRun(t, turns...), say: hooks.Outcome{Decision: hooks.Defer}}
	d.h = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: func(r hooks.Request) hooks.Outcome {
		if strings.Contains(string(r.Input), "touch a") {
			return d.say
		}
		return hooks.Outcome{}
	}}}
	d.tr.cfg.Hooks, d.tr.cfg.Modes = d.h, runtime.NewModes()
	d.tr.cfg.Task.Metadata = map[string]string{"await_background_agents": "true"}
	return d
}

// run is one start of onlybash -p; without a prompt it resumes. It returns
// the data of the run's last event.
func (d *deferring) run(prompt string) (map[string]any, error) {
	d.t.Helper()
	d.tr.events, d.tr.exec.requests, d.tr.script.requests, d.h.reqs = nil, nil, nil, nil
	d.tr.cfg.Prompt, d.tr.cfg.NoPrompt = prompt, prompt == ""
	d.tr.cfg.Task.State = core.TaskAccepted
	_, err := d.tr.engine.Run(context.Background(), d.tr.cfg)
	last := d.tr.events[len(d.tr.events)-1]
	if last.Type != "task.completed" && last.Type != "task.failed" {
		d.t.Fatalf("the last event is %s", last.Type)
	}
	return last.Data, err
}

func (d *deferring) waits(data map[string]any) bool {
	call, _ := json.Marshal(data["deferred_tool_use"])
	return data["stop_reason"] == "tool_deferred" && string(call) == `{"id":"c1","name":"bash","input":{"command":"touch a"}}`
}

func TestDeferredCall(t *testing.T) {
	touch := func(id, name string) model.ToolCall {
		return call(id, "bash", map[string]any{"command": "touch " + name})
	}
	d := newDeferring(t, toolTurn(touch("c1", "a"), touch("c2", "b"), call("c3", "bash", map[string]any{"command": "touch aa"})), done(), done())
	data, err := d.run("go")
	if err != nil || !d.waits(data) || len(d.tr.script.requests) != 1 {
		t.Fatalf("%v %v", data, err)
	}
	if ran(d.tr) != 1 || d.tr.exec.requests[0].Command != "touch b" {
		t.Errorf("ran %+v", d.tr.exec.requests)
	}
	if d.tr.hasEvent("tool.refused") {
		t.Error("a call that waits was reported as refused")
	}

	// It can be put off again, with nothing sent to the model.
	if data, err = d.run(""); err != nil || !d.waits(data) || len(d.tr.script.requests) != 0 || ran(d.tr) != 0 {
		t.Fatalf("again: %v %v", data, err)
	}

	d.say = hooks.Outcome{Decision: hooks.Allow, Input: json.RawMessage(`{"command":"touch a answered"}`)}
	data, err = d.run("")
	if err != nil || data["deferred_tool_use"] != nil || ran(d.tr) != 1 || d.tr.exec.requests[0].Command != "touch a answered" {
		t.Fatalf("resumed: %v %v %+v", data, err, d.tr.exec.requests)
	}
	msgs := d.tr.script.requests[0].Messages
	if last := msgs[len(msgs)-1]; last.Role != model.RoleTool {
		t.Errorf("the model got more than results: %+v", last)
	}
	got := toolResults(d.tr.script.requests[0])
	if len(got) != 3 || !strings.Contains(got[0], `"exit_code":0`) || !strings.Contains(got[2], "Make this call again") {
		t.Errorf("results %q", got)
	}

	if _, err = d.run(""); err == nil || !strings.Contains(err.Error(), "no call waits") {
		t.Errorf("a second time: %v", err)
	}
}

func TestDeferredCallRefusedAndDropped(t *testing.T) {
	first := toolTurn(call("c1", "bash", map[string]any{"command": "touch a"}))
	d := newDeferring(t, first, done())
	_, _ = d.run("go")
	d.say = hooks.Outcome{Decision: hooks.Block, Reason: "no thanks"}
	if data, err := d.run(""); err != nil || data["deferred_tool_use"] != nil || ran(d.tr) != 0 || !strings.Contains(toolResults(d.tr.script.requests[0])[0], "no thanks") {
		t.Errorf("denied: %v %v", data, err)
	}

	d = newDeferring(t, first, done())
	_, _ = d.run("go")
	if data, err := d.run("something else"); err != nil || data["deferred_tool_use"] != nil || ran(d.tr) != 0 || !strings.Contains(toolResults(d.tr.script.requests[0])[0], "has not been made yet") {
		t.Errorf("dropped: %v %v", data, err)
	}
	if _, err := d.run(""); err == nil {
		t.Error("a dropped call still waits")
	}
}

func TestDeferredToolGone(t *testing.T) {
	d := newDeferring(t, toolTurn(call("c1", "bash", map[string]any{"command": "touch a"})), done())
	_, _ = d.run("go")
	rules := d.tr.cfg.Rules
	d.tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash"}}
	data, err := d.run("")
	if err == nil || !strings.HasPrefix(err.Error(), "bash isn't available") || data["stop_reason"] != "tool_deferred_unavailable" || data["deferred_tool_use"] == nil || len(d.h.reqs) != 0 {
		t.Errorf("%v %v", data, err)
	}
	d.tr.cfg.Rules, d.say = rules, hooks.Outcome{Decision: hooks.Allow}
	if _, err := d.run(""); err != nil || ran(d.tr) != 1 {
		t.Errorf("with the tool again: %v, ran %d", err, ran(d.tr))
	}
}

// Nobody would resume these: the call goes through the usual checks.
func TestDeferElsewhere(t *testing.T) {
	for name, md := range map[string]map[string]string{
		"terminal": {}, "schedule": {"await_background_agents": "true", core.MetaSchedule: "s"},
	} {
		d := newDeferring(t, toolTurn(call("c1", "bash", map[string]any{"command": "touch a"})), done())
		d.tr.cfg.Task.Metadata = md
		asked := 0
		d.tr.cfg.Execution.PermissionMode, d.tr.cfg.Ask = core.PermManual, func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked++
			return map[string]string{qs[0].Question: qs[0].Options[0].Label}, nil
		}
		data, err := d.run("go")
		if said := says1(d.tr, hooks.PreToolUse); err != nil || data["deferred_tool_use"] != nil || ran(d.tr) != 1 || asked != 1 || len(said) != 1 {
			t.Errorf("%s: %v %v, ran %d, asked %d, said %q", name, data, err, ran(d.tr), asked, said)
		}
	}
}
