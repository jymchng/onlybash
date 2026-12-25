package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRespawn(t *testing.T) {
	var asked []string
	var sent map[string]any
	over := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		busy := `{"task_id":"tsk_b","agent_id":"agt_1","session_id":"ses_busy","state":"RUNNING","execution":{"permission_mode":"auto"},
			"metadata":{"project_dir":"/work","disallowed_tools":"Bash(git push *)","named_files":"/x","skip_critical_rm":"true"}}`
		if over {
			busy = strings.Replace(busy, "RUNNING", "CANCELLED", 1)
		}
		answers := map[string]string{
			"/v1/sessions":     `{"sessions":[{"session_id":"ses_busy","background":true,"permission_mode":"manual"},{"session_id":"ses_idle"},{"session_id":"ses_none"}]}`,
			"/v1/tasks/tsk_b":  busy,
			"/v1/runtime/info": `{}`,
		}
		if r.Method == "GET" && r.URL.Path == "/v1/tasks" {
			body := ""
			switch r.URL.Query().Get("session_id") {
			case "ses_busy":
				body = busy
			case "ses_idle":
				body = `{"task_id":"tsk_i","session_id":"ses_idle","state":"COMPLETED"}`
			}
			_, _ = io.WriteString(w, `{"tasks":[`+body+`]}`)
			return
		}
		if r.Method == "GET" {
			_, _ = io.WriteString(w, answers[r.URL.Path])
			return
		}
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			over = true
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		_, _ = io.WriteString(w, `{"task_id":"tsk_n"}`)
	}))
	defer srv.Close()

	if code, out, errOut := run("respawn", "ses_idle", "--server", srv.URL); code != 0 || strings.Join(asked, " ") != "PATCH /v1/sessions/ses_idle" || !strings.Contains(out, "waits for a message") {
		t.Fatalf("idle: exit %d, asked %q\n%s%s", code, asked, out, errOut)
	}
	asked = nil
	code, out, errOut := run("respawn", "--all", "--server", srv.URL)
	if want := "POST /v1/tasks/tsk_b/cancel PATCH /v1/sessions/ses_busy POST /v1/agents/agt_1/tasks"; code != 0 || strings.Join(asked, " ") != want || !strings.Contains(out, "goes on with its work") {
		t.Fatalf("all: exit %d, asked %q\n%s%s", code, asked, out, errOut)
	}
	// The new turn has the old one's limits, and the mode the session has now.
	meta, _ := sent["metadata"].(map[string]any)
	exec, _ := sent["execution"].(map[string]any)
	if meta["disallowed_tools"] != "Bash(git push *)" || meta["project_dir"] != "/work" || meta["named_files"] != nil || meta["skip_critical_rm"] != nil || exec["permission_mode"] != "manual" {
		t.Fatalf("sent %v", sent)
	}
	for _, args := range [][]string{{"respawn"}, {"respawn", "--all", "ses_idle"}, {"respawn", "a", "b"}} {
		if code, _, _ := run(append(args, "--server", srv.URL)...); code != exitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	for _, id := range []string{"ses_none", "nobody"} {
		if code, _, _ := run("respawn", id, "--server", srv.URL); code != exitError {
			t.Errorf("%s: exit %d", id, code)
		}
	}
}
