package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A run's restrictions (--disallowedTools, --tools, --bare, a read-only
// phase's ceiling …) bind its subagents too, and turns a message starts in
// a restricted session. What it was granted (--allowedTools) stays its own.
func TestDelegatorInheritsRestrictions(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "done"}})
	_, task := seedAgentAndTask(t, srv, "delegate please")
	restrictions := map[string]string{
		"disallowed_tools": "Bash(rm *)", "tools": "Bash,Task", "bare": "true",
		"disable_skills": "true", "setting_sources": "user",
		"strict_mcp_config": "true", metaModeCeiling: string(core.PermPlan),
	}
	task.Metadata = map[string]string{"allowed_tools": "Bash(deploy *)"}
	for k, v := range restrictions {
		task.Metadata[k] = v
	}
	d := &delegator{exec: exec, parent: task, depth: 0}
	if _, err := d.Delegate(context.Background(), "helper", "look around"); err != nil {
		t.Fatal(err)
	}
	id, _ := parentEvents(t, srv, task.ID, "subagent.started")[0].Data["child_task_id"].(string)
	child, err := srv.Store.GetTask(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range restrictions {
		if child.Metadata[k] != v {
			t.Errorf("child %s = %q, want %q", k, child.Metadata[k], v)
		}
	}
	if v := child.Metadata["allowed_tools"]; v != "" {
		t.Errorf("child was granted the parent's allowed_tools %q", v)
	}
}

// The deny rule is enforced, not only copied: the child's command does not run.
func TestDelegatorChildObeysDisallowedTools(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"command": "echo ran > marker"})
	srv, exec := executorHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: string(args)}}},
		{Text: "done"},
	})
	_, task := seedAgentAndTask(t, srv, "delegate please")
	task.Metadata = map[string]string{"disallowed_tools": "Bash(echo *)"}
	d := &delegator{exec: exec, parent: task, depth: 0}
	if _, err := d.Delegate(context.Background(), "helper", "go"); err != nil {
		t.Fatal(err)
	}
	id, _ := parentEvents(t, srv, task.ID, "subagent.started")[0].Data["child_task_id"].(string)
	evs, err := srv.Store.ListEvents(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	denied := false
	for _, ev := range evs {
		if b, _ := json.Marshal(ev.Data); ev.Type == "tool.result" || ev.Type == "tool.end" || ev.Type == "tool.error" {
			denied = denied || strings.Contains(string(b), "denied by the rule")
		}
	}
	if !denied {
		for _, ev := range evs {
			t.Logf("%s %v", ev.Type, ev.Data)
		}
		t.Fatal("the child ran a command its parent was not allowed to run")
	}
}

// When the person changed the mode during the workflow, the phase's ceiling
// no longer binds the phase, so it does not bind its subagents either.
func TestDelegatorCeilingOverride(t *testing.T) {
	srv, _ := executorHarness(t, nil)
	parent := &core.Task{SessionID: "ses_p", Metadata: map[string]string{metaModeCeiling: string(core.PermPlan)}}
	meta := map[string]string{}
	srv.modes.SetDuringWorkflow("ses_p", core.PermAuto)
	inheritCeiling(meta, parent, srv.modes)
	if meta[metaModeCeiling] != "" {
		t.Fatalf("ceiling carried although overridden: %v", meta)
	}
}

func TestMessageTurnKeepsRestrictions(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}})
	_, last := seedAgentAndTask(t, srv, "first")
	last.Metadata = map[string]string{"disallowed_tools": "Bash(rm *)", "tools": "Bash", metaModeCeiling: string(core.PermPlan)}
	r := &recipient{agentID: last.AgentID, last: last, Recipient: runtime.Recipient{Name: "x", SessionID: last.SessionID}}
	id, err := exec.startMessageTurn(context.Background(), r, "hello", "ses_other")
	if err != nil {
		t.Fatal(err)
	}
	got, err := srv.Store.GetTask(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Metadata["disallowed_tools"] != "Bash(rm *)" || got.Metadata["tools"] != "Bash" {
		t.Errorf("message turn dropped the session's restrictions: %v", got.Metadata)
	}
	if got.Metadata[metaModeCeiling] != "" {
		t.Error("a finished phase's ceiling must not outlive the workflow")
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if got, _ = srv.Store.GetTask(context.Background(), id); got.State.Terminal() {
			return
		}
	}
	t.Fatal("message turn did not finish")
}
