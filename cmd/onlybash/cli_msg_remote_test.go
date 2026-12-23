package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// onlybash msg box:name writes to the session on its host and prints its
// answer (card #319).
func TestMsgToAnotherMachine(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	const box = "/v1/remote/hosts/box"
	var sent map[string]any
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = map[string]any{}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/remote/hosts":
			out = map[string]any{"hosts": []map[string]any{{"name": "box", "status": "ready"}}}
		case "GET " + box + "/v1/sessions":
			out = map[string]any{"sessions": []core.Session{{ID: "ses_1", AgentID: "agt_1", Title: "scout"}}}
		case "GET " + box + "/v1/agents":
			out = map[string]any{"agents": []any{}}
		case "GET " + box + "/v1/tasks":
			out = map[string]any{"tasks": []core.Task{{ID: "tsk_0", State: core.TaskCompleted, Metadata: map[string]string{"project_dir": "/there"}}}}
		case "POST " + box + "/v1/agents/agt_1/tasks":
			_ = json.NewDecoder(r.Body).Decode(&sent)
			out = map[string]any{"task_id": "tsk_1"}
		case "GET " + box + "/v1/tasks/tsk_1":
			out = core.Task{ID: "tsk_1", State: core.TaskCompleted, Result: "the answer"}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer daemon.Close()
	var out, errb bytes.Buffer
	if code := runMsg([]string{"--server", daemon.URL, "--wait", "box:scout", "how", "far?"}, &out, &errb); code != exitOK || out.String() != "the answer\n" {
		t.Fatalf("%d %q %q", code, out.String(), errb.String())
	}
	input, _ := sent["input"].(string)
	meta, _ := sent["metadata"].(map[string]any)
	if !strings.Contains(input, "how far?") || !strings.Contains(input, "not from your user") || meta["project_dir"] != "/there" {
		t.Fatalf("sent %v", sent)
	}
	errb.Reset()
	if code := runMsg([]string{"--server", daemon.URL, "--status", "box:scout"}, &out, &errb); code == exitOK || !strings.Contains(errb.String(), "onlybash attach") {
		t.Fatalf("--status: %d %q", code, errb.String())
	}
}
