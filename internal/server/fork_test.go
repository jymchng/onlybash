package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

func (w *wakeHarness) subtask(sid, task string) (code int, childID string) {
	body, _ := json.Marshal(map[string]string{"task": task, "description": "Look aside"})
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/sessions/"+sid+"/subtasks", strings.NewReader(string(body))))
	var out struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.TaskID
}

// The subagent of /subtask has the conversation: its first request begins
// with the bytes of the conversation's own, so the provider's cache is used.
func TestSubtaskHasTheConversation(t *testing.T) {
	var mu sync.Mutex
	var reqs []model.Request
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		req.Messages = append([]model.Message(nil), req.Messages...)
		reqs = append(reqs, req)
		if strings.HasSuffix(lastMessage(req), "count the tests") {
			return say("There are 12.")
		}
		return say("ok")
	})
	flags := map[string]string{InteractiveKey: "true", "append_system_prompt": "Be brief.", "effort": "high",
		"allowed_tools": "bash(ls *)", "disallowed_tools": "web_search"}
	sid := w.session(flags)
	if err := w.srv.modes.Set(sid, core.PermAcceptEdits); err != nil {
		t.Fatal(err)
	}
	code, id := w.subtask(sid, "count the tests")
	if code != http.StatusAccepted || id == "" {
		t.Fatal(code, id)
	}
	child := waitTask(t, w.srv, id)
	if child.State != core.TaskCompleted || child.ParentTaskID == "" || child.SessionID == sid || child.Execution.PermissionMode != core.PermAcceptEdits {
		t.Errorf("child %+v", child)
	}
	for k, v := range flags {
		if k != InteractiveKey && child.Metadata[k] != v {
			t.Errorf("%s = %q", k, child.Metadata[k])
		}
	}
	mu.Lock()
	first, forked := reqs[0], reqs[len(reqs)-1]
	mu.Unlock()
	if first.System != forked.System {
		t.Errorf("another system prompt:\n%s\n---\n%s", first.System, forked.System)
	}
	if !reflect.DeepEqual(first.Tools, forked.Tools) {
		t.Error("other tools")
	}
	if first.Cache != forked.Cache || first.Effort != forked.Effort || first.Model != forked.Model {
		t.Errorf("%+v %q %q, want %+v %q %q", forked.Cache, forked.Effort, forked.Model, first.Cache, first.Effort, first.Model)
	}
	n := len(first.Messages)
	if len(forked.Messages) != n+2 || !reflect.DeepEqual(first.Messages, forked.Messages[:n]) {
		t.Errorf("messages %+v\nwant first %+v", forked.Messages, first.Messages)
	}
	// Its answer reaches the conversation, which goes on without the task.
	var wakes []*core.Task
	for end := time.Now().Add(10 * time.Second); len(wakes) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		w.clock.Advance(wakeGather)
		wakes = w.wakes(sid)
	}
	if len(wakes) != 1 {
		t.Fatalf("%d wakes", len(wakes))
	}
	waitTask(t, w.srv, wakes[0].ID)
	mu.Lock()
	defer mu.Unlock()
	if told := lastMessage(reqs[len(reqs)-1]); !strings.Contains(told, "There are 12.") || !strings.Contains(told, "Look aside") {
		t.Errorf("told %q", told)
	}
}

func TestSubtaskRefused(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	now := core.Now()
	empty := &core.Session{ID: core.NewID(core.PrefixSession), AgentID: w.agent.ID, Runtime: core.RuntimeFreehand, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := w.srv.Store.CreateSession(context.Background(), empty); err != nil {
		t.Fatal(err)
	}
	if code, _ := w.subtask(empty.ID, "x"); code != http.StatusConflict {
		t.Errorf("no conversation: %d", code)
	}
	if code, _ := w.subtask("ses_none", "x"); code != http.StatusNotFound {
		t.Errorf("no session: %d", code)
	}
	sid := w.session(map[string]string{InteractiveKey: "true", "disallowed_tools": "Agent(fork)"})
	if code, _ := w.subtask(sid, " "); code != http.StatusBadRequest {
		t.Errorf("no task: %d", code)
	}
	if code, _ := w.subtask(sid, "x"); code == http.StatusAccepted {
		t.Error("a rule against it was passed over")
	}
	kids, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
	if err != nil || len(kids) != 1 {
		t.Errorf("%d tasks, %v", len(kids), err)
	}
}
