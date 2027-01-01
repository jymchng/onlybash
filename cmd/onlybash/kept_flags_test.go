package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// keptServer has one conversation that was started with flags, and keeps what
// it is sent.
type keptServer struct {
	*httptest.Server
	mu     sync.Mutex
	sent   []sentTurn
	opened map[string]string
}

type sentTurn struct {
	Metadata  map[string]string
	Execution struct {
		Mode string `json:"permission_mode"`
	}
}

func newKeptServer(t *testing.T, flags map[string]string, background bool, mode string) *keptServer {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	meta := maps.Clone(flags)
	meta["interactive"], meta["project_dir"], meta["skip_critical_rm"] = "true", dir, "true"
	task, _ := json.Marshal(map[string]any{"task_id": "tsk_1", "agent_id": "agt_1", "session_id": "ses_1", "state": "COMPLETED", "input": "begin",
		"created_at": "2026-12-31T00:00:00Z", "execution": map[string]string{"permission_mode": mode}, "metadata": meta})
	session, _ := json.Marshal(map[string]any{"session_id": "ses_1", "agent_id": "agt_1", "workspace": dir, "background": background && !strings.Contains(t.Name(), "stopped"), "keeps_flags": background, "permission_mode": mode, "created_at": "2026-12-31T00:00:00Z"})
	k := &keptServer{}
	k.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks"):
			var in sentTurn
			_ = json.NewDecoder(r.Body).Decode(&in)
			k.mu.Lock()
			k.sent = append(k.sent, in)
			k.mu.Unlock()
			fmt.Fprint(w, `{"task_id":"tsk_2"}`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/opened"):
			var in struct{ Metadata map[string]string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			k.mu.Lock()
			k.opened = in.Metadata
			k.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1/tasks/tsk_2":
			fmt.Fprint(w, `{"task_id":"tsk_2","session_id":"ses_1","state":"COMPLETED","result":"done"}`)
		case r.URL.Path == "/v1/tasks/tsk_2/result":
			fmt.Fprint(w, `{"task_id":"tsk_2","state":"COMPLETED","output":"done"}`)
		case r.URL.Path == "/v1/tasks":
			_, _ = io.WriteString(w, `{"tasks":[`+string(task)+`]}`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/sessions"):
			fmt.Fprint(w, `{"session_id":"ses_2"}`)
		case r.URL.Path == "/v1/sessions":
			k.mu.Lock()
			defer k.mu.Unlock()
			_, _ = io.WriteString(w, `{"sessions":[`+string(session)+`]}`)
		case r.URL.Path == "/v1/sessions/ses_1":
			k.mu.Lock()
			defer k.mu.Unlock()
			if r.Method == "PATCH" {
				now := map[string]any{}
				_ = json.Unmarshal(session, &now)
				_ = json.NewDecoder(r.Body).Decode(&now)
				session, _ = json.Marshal(now)
			}
			_, _ = w.Write(session)
		case r.URL.Path == "/v1/runtime/info":
			fmt.Fprint(w, `{"capabilities":["settings","restricted","agents"]}`)
		case r.URL.Path == "/v1/agents":
			fmt.Fprint(w, `{"agents":[{"id":"agt_1","name":"one","model":"m"}]}`)
		case r.URL.Path == "/v1/agents/agt_1":
			fmt.Fprint(w, `{"id":"agt_1","name":"one","model":"m"}`)
		case strings.HasSuffix(r.URL.Path, "/transcript"):
			fmt.Fprint(w, `{"entries":[{"role":"user","content":"begin"}]}`)
		case strings.HasSuffix(r.URL.Path, "/stream"):
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: task.completed\ndata: {\"type\":\"task.completed\",\"task_id\":\"tsk_2\",\"session_id\":\"ses_1\",\"data\":{\"output\":\"done\"}}\n\n")
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(k.Close)
	return k
}

func (k *keptServer) last() (sentTurn, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.sent) == 0 {
		return sentTurn{}, false
	}
	return k.sent[len(k.sent)-1], true
}

var restricting = map[string]string{
	"disallowed_tools": "Bash(touch *)", "tools": "Read", "settings": `{"permissions":{"deny":["Bash(touch *)"]}}`, "setting_sources": "user", "bare": "true",
}

// A conversation in the background goes on with the flags it was started with.
func TestBackgroundResumeKeepsTheFlags(t *testing.T) {
	for key, value := range restricting {
		t.Run(key, func(t *testing.T) {
			k := newKeptServer(t, map[string]string{key: value}, true, "manual")
			code, out, errOut := run("--server", k.URL, "--bg", "--resume", "ses_1", "go on")
			got, _ := k.last()
			if code != 0 || got.Metadata[key] != value || got.Metadata["skip_critical_rm"] != "" {
				t.Fatalf("exit %d, sent %v\n%s%s", code, got.Metadata, out, errOut)
			}
			if !strings.Contains(errOut, "This conversation keeps the flags it was started with: --") {
				t.Errorf("not said: %q", errOut)
			}
		})
	}
	t.Run("a flag that is given replaces its own", func(t *testing.T) {
		k := newKeptServer(t, restricting, true, "manual")
		code, _, errOut := run("--server", k.URL, "--bg", "--resume", "ses_1", "--disallowed-tools", "Edit", "--tools", "default", "--", "go on")
		got, _ := k.last()
		if code != 0 || got.Metadata["disallowed_tools"] != "Edit" || got.Metadata["tools"] != "" || got.Metadata["bare"] != "true" {
			t.Fatalf("exit %d, sent %v\n%s", code, got.Metadata, errOut)
		}
	})
	t.Run("what is gone stops it", func(t *testing.T) {
		k := newKeptServer(t, map[string]string{"settings": `{"permissions":`}, true, "manual")
		code, _, errOut := run("--server", k.URL, "--bg", "--resume", "ses_1", "go on")
		if _, sent := k.last(); code == 0 || sent || !strings.Contains(errOut, "so it is not opened") {
			t.Errorf("exit %d, sent %v, %s", code, sent, errOut)
		}
		dir := t.TempDir()
		turn := &core.Task{SessionID: "ses_1", Metadata: map[string]string{"interactive": "true", "add_dirs": dir + "\n" + filepath.Join(dir, "gone")}}
		if kept, err := keptFlags(&core.Session{ID: "ses_1"}, []*core.Task{turn}, false); err != nil || kept["add_dirs"] != dir {
			t.Errorf("a folder that only allowed something: %v %v", kept, err)
		}
		turn.Metadata["plugin_dirs"] = filepath.Join(dir, "gone")
		if _, err := keptFlags(&core.Session{ID: "ses_1"}, []*core.Task{turn}, false); err == nil || !strings.Contains(err.Error(), "so it is not opened") {
			t.Errorf("a plugin that is gone: %v", err)
		}
	})
	t.Run("one that waits for its first prompt", func(t *testing.T) {
		k := newKeptServer(t, map[string]string{}, true, "manual")
		code, _, errOut := run("--server", k.URL, "--bg", "--resume", "ses_1", "--tools", "Read")
		if code != 0 || k.opened["tools"] != "Read" {
			t.Fatalf("exit %d, kept %v\n%s", code, k.opened, errOut)
		}
	})
}

// A run with -p has the flags it is given, and the mode of a new conversation
// or the narrower one of its own.
func TestPrintGoesOnAsANewConversation(t *testing.T) {
	for _, c := range []struct{ was, flag, want string }{
		{"bypassPermissions", "manual", "manual"}, {"bypassPermissions", "plan", "plan"}, {"acceptEdits", "manual", "manual"}, {"plan", "acceptEdits", "plan"}, {"manual", "auto", "manual"},
	} {
		k := newKeptServer(t, map[string]string{"disallowed_tools": "Bash(touch *)"}, true, c.was)
		code, out, errOut := run("--server", k.URL, "-p", "--resume", "ses_1", "--settings", `{"permissions":{"defaultMode":"`+c.flag+`"}}`, "go on")
		got, sent := k.last()
		if !sent || got.Execution.Mode != c.want || got.Metadata["disallowed_tools"] != "" {
			t.Errorf("%s with %s: exit %d, sent %+v\n%s%s", c.was, c.flag, code, got, out, errOut)
		}
	}
}
