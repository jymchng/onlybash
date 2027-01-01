package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// forkSkillHarness has the skill probe and an agent file for it. A model
// request is answered by what it is: the conversation's or the subagent's.
func forkSkillHarness(t *testing.T, head string, main func(req model.Request) *model.Response) (w *wakeHarness, asked func() (conversation, subagent []model.Request)) {
	t.Helper()
	var mu sync.Mutex
	var ours, child []model.Request
	w = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		req.Messages = append([]model.Message(nil), req.Messages...)
		if strings.HasPrefix(req.Messages[0].Content, "Do what the") {
			child = append(child, req)
			return say("Found 3 of them.")
		}
		ours = append(ours, req)
		if main != nil {
			if r := main(req); r != nil {
				return r, nil
			}
		}
		return say("ok")
	})
	for path, text := range map[string]string{
		"skills/probe/SKILL.md": "---\ndescription: Probe\ncontext: fork\n" + head + "\n---\nCount every $ARGUMENTS.",
		"agents/looker.md":      "---\nname: looker\ndescription: Looks\n---\nYou only look.",
	} {
		path = filepath.Join(os.Getenv("ONLYBASH_HOME"), path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return w, func() ([]model.Request, []model.Request) {
		mu.Lock()
		defer mu.Unlock()
		return ours, child
	}
}

// A person types a skill with context: fork: a subagent does it, without the
// conversation, and the turn needs no model.
func TestForkedSkillTyped(t *testing.T) {
	w, asked := forkSkillHarness(t, "agent: looker\neffort: low\ndisallowed-tools: web_fetch", nil)
	sid := w.session(interactive)
	before, _ := asked()
	turn := waitTask(t, w.srv, w.mustSubmit(sid, "/probe loop", interactive))
	if turn.State != core.TaskCompleted || !strings.Contains(turn.Result, "/probe runs in a subagent (looker)") {
		t.Errorf("turn %s %q %s", turn.State, turn.Result, turn.Error)
	}
	var wakes []*core.Task
	for end := time.Now().Add(10 * time.Second); len(wakes) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		w.clock.Advance(wakeGather)
		wakes = w.wakes(sid)
	}
	if len(wakes) != 1 {
		t.Fatalf("%d wakes", len(wakes))
	}
	waitTask(t, w.srv, wakes[0].ID)
	ours, child := asked()
	if len(child) != 1 || len(child[0].Messages) != 1 {
		t.Fatalf("subagent asked %d times: %+v", len(child), child)
	}
	req := child[0]
	if m := req.Messages[0].Content; !strings.Contains(m, "Count every loop.") || !strings.HasPrefix(req.System, "You only look.") || req.Effort != "low" {
		t.Errorf("effort %q, asked %q", req.Effort, m)
	}
	for _, tool := range req.Tools {
		if tool.Name == "web_fetch" {
			t.Error("the skill's disallowed tool is offered")
		}
	}
	if told := lastMessage(ours[len(ours)-1]); !strings.Contains(told, `The skill "/probe loop" has run`) || !strings.Contains(told, "do not run it again") {
		t.Errorf("told %q", told)
	}
	if len(ours) != len(before)+1 || !strings.Contains(lastMessage(ours[len(ours)-1]), "Found 3 of them.") || ours[len(ours)-1].Effort == "low" {
		t.Errorf("the conversation was asked %d times, last %q", len(ours)-len(before), lastMessage(ours[len(ours)-1]))
	}
}

// While a use of the skill works, the turn of the next one waits for its answer.
func TestForkedSkillASecondTime(t *testing.T) {
	hold := make(chan struct{})
	w, _ := forkSkillHarness(t, "agent: looker", nil)
	fn := w.provider.fn
	w.provider.fn = func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.Contains(req.Messages[0].Content, "Count every first") {
			<-hold
		}
		return fn(ctx, req)
	}
	sid := w.session(interactive)
	if turn := waitTask(t, w.srv, w.mustSubmit(sid, "/probe first", interactive)); !strings.Contains(turn.Result, "runs in a subagent") {
		t.Fatalf("the first: %q", turn.Result)
	}
	if turn := waitTask(t, w.srv, w.mustSubmit(sid, "/probe second", interactive)); turn.Result != "Found 3 of them." {
		t.Errorf("the second: %q", turn.Result)
	}
	close(hold)
	eventually(t, "the first is over", func() bool { return w.srv.shells.RunningAgents(sid) == 0 })
	if turn := waitTask(t, w.srv, w.mustSubmit(sid, "/probe third", interactive)); !strings.Contains(turn.Result, "runs in a subagent") {
		t.Errorf("the third: %q", turn.Result)
	}
}

// The subagent has the skill's text. When it asks for the skill all the same, it
// gets the text, and no further subagent starts.
func TestForkedSkillAsksForItself(t *testing.T) {
	w, _ := forkSkillHarness(t, "background: false", nil)
	fn := w.provider.fn
	var mu sync.Mutex
	var told []string
	w.provider.fn = func(ctx context.Context, req model.Request) (*model.Response, error) {
		if !strings.Contains(req.Messages[0].Content, "Count every loop.") {
			return fn(ctx, req)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(req.Messages) > 1 {
			told = append(told, lastMessage(req))
			return say("Found 3 of them.")
		}
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "skill", Arguments: `{"name":"probe","args":"loop"}`}}}}, nil
	}
	turn := waitTask(t, w.srv, w.mustSubmit("", "/probe loop", interactive))
	mu.Lock()
	defer mu.Unlock()
	if turn.Result != "Found 3 of them." || len(told) != 1 || !strings.Contains(told[0], `"instructions":"Count every loop."`) {
		t.Errorf("result %q %s, told %q", turn.Result, turn.Error, told)
	}
}

func TestForkedSkillWaits(t *testing.T) {
	w, _ := forkSkillHarness(t, "background: false", nil)
	turn := waitTask(t, w.srv, w.mustSubmit("", "/probe loop", interactive))
	if turn.Result != "Found 3 of them." {
		t.Errorf("result %q %s", turn.Result, turn.Error)
	}
}

// The model loads it: rules about the subagent count, and where a run may
// start none it reads the skill itself.
func TestForkedSkillRules(t *testing.T) {
	for name, c := range map[string]struct {
		denied, want string
		started      int
	}{
		"allowed":        {"", "dispatched", 1},
		"this agent":     {"Agent(looker)", "denied by the rule", 0},
		"another":        {"Agent(other)", "dispatched", 1},
		"no agent":       {"Agent", "Count every loop.", 0},
		"not this skill": {"Skill(probe)", "denied by the rule", 0},
	} {
		t.Run(name, func(t *testing.T) {
			w, asked := forkSkillHarness(t, "agent: looker", func(req model.Request) *model.Response {
				if len(req.Messages) == 1 {
					return toolCall("c1", "skill", map[string]any{"name": "probe", "args": "loop"})
				}
				return nil
			})
			meta := map[string]string{InteractiveKey: "true"}
			if c.denied != "" {
				meta["disallowed_tools"] = c.denied
			}
			waitTask(t, w.srv, w.mustSubmit("", "go", meta))
			ours, _ := asked()
			if len(ours) < 2 {
				t.Fatal("no second request")
			}
			if got := ours[1].Messages[2].Content; !strings.Contains(got, c.want) {
				t.Errorf("told %q", got)
			}
			all, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
			started := 0
			for _, k := range all {
				if k.ParentTaskID != "" {
					started++
					waitTask(t, w.srv, k.ID)
				}
			}
			if err != nil || started != c.started {
				t.Errorf("%d subagents %v", started, err)
			}
		})
	}
}
