package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func TestConversationSelection(t *testing.T) {
	task := func(id, dir string, stamp int64) *core.Task {
		return &core.Task{SessionID: id, Metadata: map[string]string{"project_dir": dir}, CreatedAt: time.Unix(stamp, 0)}
	}
	child := task("child", "/one", 8)
	child.ParentTaskID = "parent"
	rows := conversationTasks([]*core.Task{task("a", "/one", 1), task("b", "/one", 2), child, task("c", "/two", 4), task("a", "/one", 6)}, func(dir string) bool { return dir == "/one" })
	if len(rows) != 2 || rows[0].SessionID != "a" || rows[1].SessionID != "b" {
		t.Fatalf("wrong conversations %v", rows)
	}
	p := conversationPicker{rows: rows, titles: map[string]string{"b": "Gateway fix"}}
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("gateway")})
	p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if p.chosen != "b" {
		t.Fatalf("picked %q", p.chosen)
	}
}

// PRD-077: --resume with a phrase from an answer.
func TestConversationPickerSearchesMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions/details" { // an older server
			http.NotFound(w, r)
			return
		}
		if r.Method+r.URL.Path != "POST/v1/sessions/search" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprintln(w, `{"session_id":"b","role":"assistant","text":"the cache was stale"}`)
		fmt.Fprintln(w, `{"done":true,"searched":2}`)
	}))
	defer srv.Close()
	p := &conversationPicker{rows: []*core.Task{{SessionID: "a", Input: "one"}, {SessionID: "b", Input: "two"}},
		query: "cache was", client: client.New(srv.URL), dir: "/one"}
	p.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		for cmd != nil {
			msg := cmd()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					run(c)
				}
				return
			}
			_, cmd = p.Update(msg)
		}
	}
	run(p.Init())
	if view := p.View(); !strings.Contains(view, "agent: the cache was stale") || !strings.Contains(view, "this project (/one)") {
		t.Fatalf("view:\n%s", view)
	}
	if rows := p.filtered(); len(rows) != 1 || rows[0].SessionID != "b" {
		t.Fatalf("%v", rows)
	}
	if _, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || p.chosen != "b" {
		t.Fatalf("picked %q", p.chosen)
	}
}

func TestAgentsJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions" {
			fmt.Fprint(w, `{"sessions":[]}`)
			return
		}
		if r.URL.Path == "/v1/workflow-runs" { // the GOAL-MAX column (PRD-026)
			fmt.Fprint(w, `{"workflow_runs":[{"workflow_run_id":"wfr_1","session_id":"ses_1","state":"paused"}]}`)
			return
		}
		if r.URL.Path != "/v1/tasks" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		fmt.Fprint(w, nativeDirs(`{"tasks":[{"session_id":"ses_1","task_id":"tsk_old","state":"RUNNING","metadata":{"project_dir":"/a"}},{"session_id":"ses_1","task_id":"tsk_done","state":"COMPLETED","created_at":"2026-01-05T00:00:00Z","metadata":{"project_dir":"/a"}},{"session_id":"ses_2","state":"RUNNING","metadata":{"project_dir":"/ab"}},{"session_id":"ses_3","state":"RUNNING","metadata":{"project_dir":"/a/sub"}}]}`))
	}))
	defer server.Close()
	for _, tc := range []struct {
		all  bool
		want int
	}{{false, 1}, {true, 2}} {
		args := []string{"agents", "--json", "--server", server.URL, "--cwd", "/a"}
		if tc.all {
			args = append(args, "--all")
		}
		var out, stderr bytes.Buffer
		if code := runCLI(args, &out, &stderr); code != 0 {
			t.Fatalf("agents exited %d: %s", code, stderr.String())
		}
		var rows []agentSessionRow
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != tc.want {
			t.Fatalf("agents returned %s (%v)", out.String(), err)
		}
		for _, r := range rows {
			if (r.SessionID == "ses_1") != (r.GoalMax == "paused") {
				t.Fatalf("goal-max column: %+v", r)
			}
		}
	}
}

func TestAttachSessionSelectors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"sessions":[{"session_id":"ses_aaa1","title":"Analysis alpha"},{"session_id":"ses_aaa2","title":"Analysis beta"},{"session_id":"ses_xyz","agent_id":"agt_xyz"}]}`)
	})
	mux.HandleFunc("/v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"agents":[{"id":"agt_xyz","name":"runner"}]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, tc := range []struct {
		query, message string
		code           int
	}{
		{"ses_aaa2", "Session ses_aaa2 · Analysis beta", 0}, {"ALPHA", "Session ses_aaa1", 0}, {"ses_x", "Session ses_xyz", 0}, {"unner", "Session ses_xyz", 0}, {"aaa-no", "no session matching", 1}, {"Analysis", "2 sessions match", 1},
	} {
		code, out, errOut := run("--server", srv.URL, "attach", tc.query)
		if code != tc.code || !strings.Contains(out+errOut, tc.message) {
			t.Errorf("%s: %d %q %q", tc.query, code, out, errOut)
		}
	}
}

func TestBackgroundResumeCopiesRunningSession(t *testing.T) {
	var copied, submitted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/sessions/ses_old":
			fmt.Fprint(w, `{"session_id":"ses_old","agent_id":"agt_1","workspace":"/project"}`)
		case "GET /v1/sessions/ses_old/transcript":
			fmt.Fprint(w, `{"entries":[{"role":"user","content":"previous"}]}`)
		case "GET /v1/tasks":
			fmt.Fprint(w, `{"tasks":[{"task_id":"tsk_running","session_id":"ses_old","state":"RUNNING"}]}`)
		case "GET /v1/agents/agt_1":
			fmt.Fprint(w, `{"id":"agt_1","model":"offline","execution":{"max_budget":0.5}}`)
		case "POST /v1/agents/agt_1/sessions":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["workspace"] != "/project" {
				t.Errorf("workspace %#v", body)
			}
			fmt.Fprint(w, `{"session_id":"ses_copy","agent_id":"agt_1"}`)
		case "PATCH /v1/sessions/ses_copy":
			var patch struct{ Background bool }
			if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || !patch.Background {
				t.Errorf("background patch: %+v", patch)
			}
		case "PUT /v1/sessions/ses_copy/transcript":
			var body struct{ Entries []struct{ Content string } }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Entries) != 1 || body.Entries[0].Content != "previous" {
				t.Errorf("copied transcript %+v", body)
			}
			copied = true
		case "POST /v1/agents/agt_1/tasks":
			var body struct {
				SessionID string `json:"session_id"`
				Input     string
				Execution core.ExecutionConfig
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SessionID != "ses_copy" || body.Input != "follow up" || body.Execution.MaxBudgetUSD != 0.5 {
				t.Errorf("task %+v", body)
			}
			submitted = true
			fmt.Fprint(w, `{"task_id":"tsk_copy"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	code, out, errOut := run("--server", srv.URL, "--bg", "--resume", "ses_old", "--json", "follow up")
	var result map[string]string
	if err := json.Unmarshal([]byte(out), &result); err != nil || code != 0 || !copied || !submitted || result["session_id"] != "ses_copy" || result["copied_from"] != "ses_old" {
		t.Fatalf("exit %d, out %q, err %q", code, out, errOut)
	}
}

// Card #280: a --bg task carries the effort level, --effort's before the one
// in the settings.
func TestBackgroundTaskCarriesEffort(t *testing.T) {
	home := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"effortLevel":"low"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tasks"):
			var body struct{ Metadata map[string]string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = body.Metadata["effort"]
			fmt.Fprint(w, `{"task_id":"tsk_1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agents":
			fmt.Fprint(w, `{"agents":[]}`)
		default:
			fmt.Fprint(w, `{"id":"x_1","model":"gpt-5.6","provider":"openai"}`)
		}
	}))
	defer srv.Close()
	for want, args := range map[string][]string{"low": nil, "high": {"--effort", "high"}, "medium": {"--settings", `{"effortLevel":"medium"}`},
		"max": {"--effort", "max"}, "turbo": {"--effort", "turbo"}, "warp": {"--settings", `{"effortLevel":"warp"}`}} {
		got = ""
		if code, out, errOut := run(append([]string{"--server", srv.URL, "--bg", "--json"}, append(args, "a task")...)...); code != 0 || got != want {
			t.Errorf("%v: effort %q, want %q (exit %d, %s %s)", args, got, want, code, out, errOut)
		}
	}
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "minimal")
	if code, _, errOut := run("--server", srv.URL, "--bg", "--effort", "high", "a task"); code != 0 || got != "minimal" {
		t.Errorf("the variable: effort %q (exit %d, %s)", got, code, errOut)
	}
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "hihg")
	if code, _, errOut := run("--server", srv.URL, "--bg", "a task"); code != exitUsage || !strings.Contains(errOut, "ONLYBASH_EFFORT_LEVEL") {
		t.Errorf("a wrong value: exit %d, %s", code, errOut)
	}
}

func TestPrintAndBackgroundConflict(t *testing.T) {
	code, _, errOut := run("-p", "--bg", "a task")
	if code != exitError || !strings.Contains(errOut, "conflict") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

// A named session with no top-level task in this directory is still a
// conversation the operator can open; `agents --json` used to omit it (and
// the hub inherited the gap), so it could not be attached at all.
func TestAgentsJSONListsNamedSessionsWithoutTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			fmt.Fprint(w, `{"tasks":[]}`)
		case "/v1/workflow-runs":
			fmt.Fprint(w, `{"workflow_runs":[]}`)
		case "/v1/sessions":
			fmt.Fprint(w, nativeDirs(`{"sessions":[
				{"session_id":"ses_named","title":"Named Empty","workspace":"/a"},
				{"session_id":"ses_other","title":"Elsewhere","workspace":"/b"},
				{"session_id":"ses_anon","workspace":"/a"}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	var out, stderr bytes.Buffer
	if code := runCLI([]string{"agents", "--json", "--server", server.URL, "--cwd", "/a"}, &out, &stderr); code != 0 {
		t.Fatalf("agents exited %d: %s", code, stderr.String())
	}
	var rows []agentSessionRow
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("agents returned %s (%v)", out.String(), err)
	}
	// The named session in this directory lists; another directory's named
	// session and this directory's unnamed, task-less session do not.
	if len(rows) != 1 || rows[0].SessionID != "ses_named" || rows[0].Name != "Named Empty" {
		t.Fatalf("rows = %+v", rows)
	}
}

// An unready active provider warns instead of blocking the launch: the TUI can
// still be opened to pick another provider with /model.
func TestUnreadyProviderIsAWarningNotABlocker(t *testing.T) {
	w := providerNotReadyWarning(&config.Config{Provider: "opencode"})
	if !strings.Contains(w, "opencode") || !strings.Contains(w, "not ready") || !strings.Contains(w, "/model") {
		t.Fatalf("warning = %q", w)
	}
}

// nativeDirs gives the folders /a, /ab, /b and /a/sub in JSON a drive letter
// on Windows, as --cwd /a gets one.
func nativeDirs(body string) string {
	for _, d := range []string{"/a", "/ab", "/b", "/a/sub"} {
		abs, _ := filepath.Abs(d)
		q, _ := json.Marshal(abs)
		body = strings.ReplaceAll(body, `"`+d+`"`, string(q))
	}
	return body
}
