package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// forkServer records what /fork and /subtask ask of the server.
func forkServer(t *testing.T) (*client.Client, func() map[string]map[string]any) {
	t.Helper()
	var mu sync.Mutex
	got := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if strings.HasSuffix(r.URL.Path, "/transcript") {
				_, _ = w.Write([]byte(`{"entries":[{"role":"user","content":"hi"},{"role":"assistant","content":"yes"},{"role":"assistant","tool_calls":[{"id":"a"}]}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"session_id":"ses_1"}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		key := r.Method + " " + r.URL.Path
		if got[key] == nil {
			got[key] = map[string]any{}
		}
		for k, v := range body {
			got[key][k] = v
		}
		if strings.HasSuffix(r.URL.Path, "/subtasks") {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"task_id":"tsk_c","parent_task_id":"tsk_p","agent_id":"agt_c"}`))
			return
		}
		_, _ = w.Write([]byte(`{"session_id":"ses_2","task_id":"tsk_2"}`))
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL), func() map[string]map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func TestForkStaysHere(t *testing.T) {
	c, sent := forkServer(t)
	m := newModel(plainOpts())
	m.opts.Client, m.opts.AgentID, m.sessionID, m.running = c, "agt_1", "ses_1", true
	m.opts.Permission = core.PermAcceptEdits
	msg := m.forkCommand("write the docs")()
	mm := update(t, m, msg)
	if h := strings.Join(mm.history, ""); mm.sessionID != "ses_1" || !mm.running || !strings.Contains(h, "Copy running in the background: write the docs (ses_2)") {
		t.Errorf("in %s:\n%s", mm.sessionID, h)
	}
	got := sent()
	if entries, _ := got["PUT /v1/sessions/ses_2/transcript"]["entries"].([]any); len(entries) != 2 {
		t.Errorf("copied %v", entries)
	}
	if p := got["PATCH /v1/sessions/ses_2"]; p["background"] != true || p["permission_mode"] != "acceptEdits" || p["copy_of"] != "ses_1" {
		t.Errorf("session %v", p)
	}
	task := got["POST /v1/agents/agt_1/tasks"]
	if md, _ := task["metadata"].(map[string]any); task["input"] != "write the docs" || task["session_id"] != "ses_2" || md["unattended"] != "true" {
		t.Errorf("task %v", task)
	}

	m.sessionID = ""
	if cmd := m.forkCommand(""); cmd != nil {
		t.Error("a copy of nothing")
	}
}

func TestSubtaskShowsItsAgent(t *testing.T) {
	c, sent := forkServer(t)
	m := newModel(plainOpts())
	m.opts.Client, m.sessionID = c, "ses_1"
	if m.subtaskCommand("  ") != nil {
		t.Error("a subtask of nothing")
	}
	mm := update(t, m, m.subtaskCommand("count the tests")())
	if len(mm.subagents) != 1 || mm.subagents[0].TaskID != "tsk_c" || mm.subagents[0].Brief != "count the tests" || !containsString(mm.rootTasks, "tsk_p") {
		t.Errorf("agents %+v, roots %v", mm.subagents, mm.rootTasks)
	}
	if b := sent()["POST /v1/sessions/ses_1/subtasks"]; b["task"] != "count the tests" {
		t.Errorf("sent %v", b)
	}
}
