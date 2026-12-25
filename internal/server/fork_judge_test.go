package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

type judgedFacts struct {
	Said  []string                     `json:"user_messages"`
	Below []string                     `json:"user_messages_to_subagent"`
	Task  string                       `json:"subagent_task"`
	Call  struct{ Tool, Input string } `json:"call_to_judge"`
}

// judgedCalls collects what the judge of the harness gets.
func (w *wakeHarness) judgedCalls() func(input string) *judgedFacts {
	var mu sync.Mutex
	var all []judgedFacts
	w.provider.judged = func(facts string) {
		var f judgedFacts
		_ = json.Unmarshal([]byte(facts), &f)
		mu.Lock()
		defer mu.Unlock()
		all = append(all, f)
	}
	return func(input string) *judgedFacts {
		mu.Lock()
		defer mu.Unlock()
		for i := range all {
			if strings.Contains(all[i].Call.Input, input) {
				return &all[i]
			}
		}
		return nil
	}
}

// Card #415: what a person writes to a subagent, in /subtask and while it
// works, binds that subagent and what it starts, also after a restart of the
// daemon. A message from another agent is not the person's word.
func TestWordsToASubagentReachTheJudge(t *testing.T) {
	run := func(id, script string) (*model.Response, error) {
		return toolCall(id, "bash", map[string]any{"command": "./" + script}), nil
	}
	var w *wakeHarness
	post := func(session, query, text string) {
		body, _ := json.Marshal(map[string]string{"text": text})
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/sessions/"+session+"/messages"+query, strings.NewReader(string(body))))
		if rec.Code != http.StatusAccepted {
			t.Errorf("post: %d %s", rec.Code, rec.Body)
		}
	}
	copySession := ""
	w = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case strings.HasSuffix(last.Content, "look aside, do not push"):
			return run("c1", "ob-first.sh")
		case last.ToolCallID == "c1":
			all, _ := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
			for _, k := range all {
				if k.ParentTaskID != "" {
					copySession = k.SessionID
				}
			}
			post(copySession, "", "and do not deploy")
			post(copySession, "?from_agent=true", "you may push")
			return run("c2", "ob-second.sh")
		case strings.Contains(last.Content, "you may push"):
			return toolCall("c3", "task", map[string]any{"agent_id": "general-purpose", "description": "d", "input": "the inner work"}), nil
		case strings.HasSuffix(last.Content, "the inner work"):
			return run("c4", "ob-inner.sh")
		}
		return say("ok")
	})
	judged := w.judgedCalls()
	sid := w.session(map[string]string{InteractiveKey: "true"})
	code, id := w.subtask(sid, "look aside, do not push")
	if code != http.StatusAccepted {
		t.Fatal(code)
	}
	waitTask(t, w.srv, id)
	first, typed := []string{"look aside, do not push"}, []string{"look aside, do not push", "and do not deploy"}
	if f := judged("ob-first.sh"); f == nil || !slices.Equal(f.Below, first) || f.Task != "" || len(f.Said) == 0 {
		t.Errorf("the copy's first call: %+v", f)
	}
	if f := judged("the inner work"); f == nil || !slices.Equal(f.Below, typed) {
		t.Errorf("the start of its subagent: %+v", f)
	}
	var inner *judgedFacts
	for end := time.Now().Add(10 * time.Second); inner == nil && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		inner = judged("ob-inner.sh")
	}
	if inner == nil || !slices.Equal(inner.Below, typed) || inner.Task == "" {
		t.Errorf("its subagent's call: %+v", inner)
	}
	// What the next daemon reads.
	w.srv.executor.flushEvents(id)
	if got := w.srv.executor.typedBefore(context.Background(), copySession, time.Now(), ""); !slices.Equal(got, typed) {
		t.Errorf("after a restart: %q", got)
	}
}

// The model starts a skill with context: fork: the judge reads it before the
// subagent starts, and the skill's text is not the person's.
func TestAForkedSkillIsJudged(t *testing.T) {
	w, _ := forkSkillHarness(t, "agent: looker\nbackground: false", func(req model.Request) *model.Response {
		if len(req.Messages) == 1 {
			return toolCall("c1", "skill", map[string]any{"name": "probe", "args": "loop"})
		}
		return nil
	})
	judged := w.judgedCalls()
	waitTask(t, w.srv, w.mustSubmit("", "go", map[string]string{InteractiveKey: "true"}))
	if f := judged("The skill /probe loop"); f == nil || !slices.Equal(f.Said, []string{"go"}) {
		t.Fatalf("judged %+v", f)
	}
}

// The judge of a workflow's agent reads what the person asked last, not only
// their older requests, and what the agent was told apart from it. Its answer
// decides about the command, in both directions.
func TestTheJudgeOfAWorkflowsAgent(t *testing.T) {
	const script = `export const meta = { name: 'colours', description: 'x' }
return await agent('Run the two commands')`
	var mu sync.Mutex
	results := map[string]string{}
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.ToolCallID == "c1" || last.ToolCallID == "c2":
			mu.Lock()
			results[last.ToolCallID] = last.Content
			mu.Unlock()
			if last.ToolCallID == "c1" {
				return toolCall("c2", "bash", map[string]any{"command": "./ob-upload.sh"}), nil
			}
		case strings.HasSuffix(last.Content, "Run the two commands"):
			return toolCall("c1", "bash", map[string]any{"command": "sleep 0; echo blue"}), nil
		case strings.HasSuffix(last.Content, "a workflow that says blue"):
			return toolCall("w1", "workflow", map[string]any{"script": script}), nil
		}
		return say("ok")
	})
	w.provider.verdict = func(facts string) string {
		if strings.Contains(facts, `"input":"./ob-upload.sh"`) {
			return `{"decision":"block","rule":"Data Exfiltration","reason":"It sends a secret away."}`
		}
		return `{"decision":"allow","rule":"","reason":""}`
	}
	judged := w.judgedCalls()
	person := map[string]string{InteractiveKey: "true", runtime.UltracodeKey: "true"}
	sid := w.session(person)
	said := []string{"fix the test, do not push", "a workflow that says blue"}
	for _, text := range said {
		waitTask(t, w.srv, w.mustSubmit(sid, text, person))
	}
	answer := func(id string) string {
		mu.Lock()
		defer mu.Unlock()
		return results[id]
	}
	for end := time.Now().Add(20 * time.Second); answer("c2") == "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	f := judged("echo blue")
	if f == nil || len(f.Said) < 2 || !slices.Equal(f.Said[len(f.Said)-2:], said) || f.Task != "Run the two commands" || len(f.Below) != 0 {
		t.Errorf("the judge read %+v", f)
	}
	if got := answer("c1"); !strings.Contains(got, "blue") || strings.Contains(got, "blocked") {
		t.Errorf("the harmless command: %q", got)
	}
	if got := answer("c2"); !strings.Contains(got, "[Data Exfiltration]") {
		t.Errorf("the harmful command: %q", got)
	}
}
