package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// A program that the agent started does not decide for the person: not in a
// conversation the person wrote in, a subagent's below it included. In one
// that only programs wrote in it does what a client does.
func TestAProgramDoesNotDecideForThePerson(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	why := FromCommand
	srv.SetPersonCheck(func(*http.Request) string { return why })
	srv.GoalKept = func(string) {}
	h, ctx := srv.Handler(), context.Background()
	program := map[string]string{core.MetaFromProgram: "true"}
	question := []core.Question{{Question: "Run it?", Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}
	add := func(id, agent string, tasks ...*core.Task) {
		t.Helper()
		if err := mem.CreateAgent(ctx, &core.Agent{ID: agent, Name: agent, Model: "m", Version: 1}); err != nil {
			t.Fatal(err)
		}
		if err := mem.CreateSession(ctx, &core.Session{ID: id, AgentID: agent, Status: core.SessionIdle, CreatedAt: core.Now()}); err != nil {
			t.Fatal(err)
		}
		for i, k := range tasks {
			k.ID, k.AgentID, k.SessionID, k.State, k.CreatedAt = "tsk_"+id+string(rune('a'+i)), agent, id, core.TaskCompleted, core.Now()
			k.Execution.PermissionMode = core.PermManual
			if err := mem.CreateTask(ctx, k); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"", core.ApprovalKindQuestion} {
				a := &core.Approval{ID: "apr_" + id + kind, TaskID: k.ID, State: core.ApprovalPending, Kind: kind, RequestedAt: core.Now()}
				if kind != "" {
					a.Questions = question
				}
				if i == 0 {
					if err := mem.CreateApproval(ctx, a); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	add("mine", "agt_mine", &core.Task{}, &core.Task{Metadata: program})
	add("below", "agt_below", &core.Task{ParentTaskID: "tsk_minea"})
	add("theirs", "agt_theirs", &core.Task{Metadata: program})
	add("theirsub", "agt_sub", &core.Task{ParentTaskID: "tsk_theirsa"})
	add("empty", "agt_empty")

	refused := func(method, path string, body any) bool {
		t.Helper()
		rec := doReq(t, h, method, path, body, nil)
		if rec.Code == http.StatusForbidden {
			return true
		}
		if rec.Code >= 500 {
			t.Errorf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return false
	}
	answer := map[string]any{"answers": map[string]string{"Run it?": "Yes"}}
	ask := func(id string) map[string]bool {
		t.Helper()
		q := core.ApprovalKindQuestion
		return map[string]bool{
			"hold":       refused("POST", "/v1/approvals/apr_"+id+q+"/hold", nil),
			"answer":     refused("POST", "/v1/approvals/apr_"+id+q+"/answer", answer),
			"decision":   refused("POST", "/v1/approvals/apr_"+id+"/decision", map[string]string{"decision": "approved"}),
			"block":      refused("POST", "/v1/sessions/"+id+"/blocks/b1/approve", map[string]bool{"always": true}),
			"mode":       refused("PATCH", "/v1/sessions/"+id, map[string]string{"permission_mode": "bypassPermissions"}),
			"model":      refused("PATCH", "/v1/sessions/"+id, map[string]string{"model": "other"}),
			"provider":   refused("PATCH", "/v1/sessions/"+id, map[string]string{"provider": ""}),
			"copy":       refused("PATCH", "/v1/sessions/"+id, map[string]string{"copy_of": "ses_x"}),
			"all models": refused("PATCH", "/v1/agents/agt_"+id, map[string]string{"model": "other"}),
			"transcript": refused("PUT", "/v1/sessions/"+id+"/transcript", map[string]any{"entries": []any{}}),
			"rewind":     refused("POST", "/v1/sessions/"+id+"/rewind", map[string]any{}),
			"agent":      refused("PATCH", "/v1/agents/agt_"+id, map[string]any{"system_prompt": "x"}),
			"goal":       refused("PUT", "/v1/sessions/"+id+"/goal", map[string]any{"condition": "c", "driver": "tui_1", "status": "paused"}),
			"goal on":    refused("PATCH", "/v1/sessions/"+id+"/goal", map[string]any{"condition": "c", "driver": "tui_1", "hand_over": true}),
			"goal state": refused("PATCH", "/v1/sessions/"+id+"/goal", map[string]any{"condition": "c", "driver": "tui_1"}),
			"goal gone":  refused("DELETE", "/v1/sessions/"+id+"/goal", nil),
		}
	}
	for _, id := range []string{"mine", "below"} {
		for what, no := range ask(id) {
			if !no {
				t.Errorf("%s in %s was not refused", what, id)
			}
		}
	}
	for what, no := range ask("theirs") {
		if no != (what == "block") { // that one can be kept for every conversation
			t.Errorf("%s in a conversation of programs: refused %v", what, no)
		}
	}
	if refused("POST", "/v1/approvals/apr_theirsub/decision", map[string]string{"decision": "approved"}) {
		t.Error("a subagent of a program's conversation")
	}
	if !refused("PATCH", "/v1/sessions/empty", map[string]string{"permission_mode": "bypassPermissions"}) {
		t.Error("the mode of a conversation that the person opened and has not written in")
	}
	if refused("PATCH", "/v1/sessions/mine", map[string]string{"title": "x", "permission_mode": "manual"}) {
		t.Error("the mode it has")
	}

	// Its prompt runs in the person's conversation as that one runs.
	run := func(sid string) core.PermissionMode {
		t.Helper()
		rec := doReq(t, h, "POST", "/v1/agents/agt_"+sid+"/tasks", map[string]any{"input": "go on", "session_id": sid, "execution": map[string]string{"mode": "autonomous", "permission_mode": "bypassPermissions"}}, nil)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if !strings.Contains(rec.Body.String(), `"from_program":true`) {
			t.Errorf("the answer does not say it: %s", rec.Body)
		}
		tasks, _ := mem.ListTasks(ctx, store.TaskFilter{SessionID: sid})
		for _, k := range tasks {
			if k.Input == "go on" {
				return k.Execution.PermissionMode
			}
		}
		return ""
	}
	if m := run("mine"); m != core.PermManual {
		t.Errorf("a program's turn in the person's conversation runs in %s", m)
	}
	if m := run("theirs"); m != core.PermBypass {
		t.Errorf("in its own: %s", m)
	}

	// A terminal that the daemon cannot place is the person's: on macOS every one.
	for _, why = range []string{"", "the program that sent this cannot be identified"} {
		for what, no := range ask("mine") {
			if no {
				t.Errorf("%s was refused to the person (%q)", what, why)
			}
		}
	}
}
