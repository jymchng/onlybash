package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestPlanAndTasks(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	call := func(id, name string, args any) map[string]any {
		raw, _ := json.Marshal(args)
		return map[string]any{"role": "assistant", "tool_calls": []map[string]any{{"id": id, "name": name, "arguments": string(raw)}}}
	}
	result := func(id, name, content string) map[string]any {
		return map[string]any{"role": "tool", "name": name, "tool_call_id": id, "content": content}
	}
	list := func(contents ...string) map[string]any {
		todos := []map[string]string{}
		for _, c := range contents {
			todos = append(todos, map[string]string{"content": c, "status": "pending"})
		}
		return map[string]any{"todos": todos}
	}
	entries := []map[string]any{{"role": "user", "content": "plan it"}}
	look := func(more ...map[string]any) (out planned) {
		t.Helper()
		entries = append(entries, more...)
		if err := l.api.PutTranscript(context.Background(), k.SessionID, map[string]any{"entries": entries}); err != nil {
			t.Fatal(err)
		}
		b.get("/web/sessions/"+k.SessionID+"/plan", &out)
		return out
	}
	if got := look(); got.Plan != "" || got.Todos == nil || len(got.Todos) > 0 {
		t.Errorf("%+v", got)
	}
	if got := look(call("p1", "exit_plan_mode", map[string]string{"plan": "First\u202e"})); got.Plan != `First\u202e` || got.Answer != "" {
		t.Errorf("%+v", got)
	}
	if got := look(result("p1", "exit_plan_mode", `{"error":"The user wants changes"}`)); got.Answer != "declined" {
		t.Errorf("%+v", got)
	}
	if got := look(call("p2", "exit_plan_mode", map[string]string{"plan": "Second"}), result("p2", "exit_plan_mode", `{"approved":true,"message":"Go on"}`)); got.Plan != "Second" || got.Answer != "approved" {
		t.Errorf("%+v", got)
	}
	if got := look(call("t1", "todo_write", list("a", "b")), result("t1", "todo_write", `{"count":2}`)); len(got.Todos) != 2 || got.Todos[1].Content != "b" || got.Todos[1].Status != "pending" {
		t.Errorf("%+v", got)
	}
	// A list that was not taken leaves the one before.
	if got := look(call("t2", "todo_write", list("c")), result("t2", "todo_write", `{"error":"two are in progress"}`)); len(got.Todos) != 2 || got.Plan != "Second" {
		t.Errorf("%+v", got)
	}
	if st, body := b.do("GET", "/web/sessions/ses_none/plan", nil, nil); st != 404 || !strings.Contains(body, "error") {
		t.Errorf("%d %s", st, body)
	}
}
