//go:build linux

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
)

type posted struct {
	Code int
	Body string
}

// TestPostsToTheAPI is no test of its own: programs that
// TestAProgramsRequestHasItsLimits starts are this one.
func TestPostsToTheAPI(t *testing.T) {
	to := os.Getenv("POST_TO")
	if to == "" {
		t.Skip("run by TestAProgramsRequestHasItsLimits")
	}
	c := &http.Client{Timeout: 20 * time.Second}
	if sock := os.Getenv("POST_SOCKET"); sock != "" {
		c.Transport = &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return net.Dial("unix", sock) }}
	}
	var out posted
	req, err := http.NewRequest(http.MethodPost, to, strings.NewReader(os.Getenv("POST_BODY")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if said := os.Getenv("POST_SAYS"); said != "" {
		req.Header.Set(core.ProgramHeader, said)
	}
	res, err := c.Do(req)
	if err != nil {
		out.Body = err.Error()
	} else {
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		out = posted{res.StatusCode, string(b)}
	}
	b, _ := json.Marshal(out)
	file := os.Getenv("POST_OUT")
	if err := os.WriteFile(file+".part", b, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Rename(file+".part", file)
}

// What a program of an agent asks of the API in a conversation of the person
// has the limits of the conversation it works for, over the port and over the
// daemon's socket: the turn that it starts there is in no looser mode, and a
// turn in a looser one takes no message from it. The person has no limit.
func TestAProgramsRequestHasItsLimits(t *testing.T) {
	ctx := context.Background()
	script := []model.FakeTurn{}
	for range 40 {
		script = append(script, model.FakeTurn{Text: "ok"})
	}
	srv, _ := socketHarness(t, script)
	ag, _ := seedAgentAndTask(t, srv, "x")
	add := func(name string, mode core.PermissionMode, state core.TaskState) string {
		s := &core.Session{ID: "ses_" + name, AgentID: ag.ID, Title: name, MachineID: "machine-test", Status: "active", CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
		k := &core.Task{ID: "tsk_" + name, AgentID: ag.ID, SessionID: s.ID, State: state, Input: "in", Execution: ag.Execution, CreatedAt: core.Now(), Version: 1, Metadata: map[string]string{}}
		if err := srv.Store.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := srv.Store.CreateTask(ctx, k); err != nil {
			t.Fatal(err)
		}
		if err := srv.modes.Set(s.ID, mode); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	h := httptest.NewUnstartedServer(srv.API.Handler())
	h.Config.ConnContext = rememberOrigin
	h.Start()
	defer h.Close()
	dir := shortDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "api.sock")
	own, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = h.Config.Serve(own) }()

	// posts sends a request from a command of a session, "" for none; loose has
	// it cut itself off from the command, as a person's program is.
	posts := func(t *testing.T, session, socket, path string, loose bool, says string, body any, env ...string) posted {
		t.Helper()
		b, _ := json.Marshal(body)
		out := filepath.Join(t.TempDir(), "answer")
		vars := map[string]string{"POST_TO": h.URL + path, "POST_SOCKET": socket, "POST_BODY": string(b), "POST_OUT": out, "BIN": os.Args[0], "POST_SAYS": says}
		for _, name := range env {
			vars[name] = "1"
		}
		allowed := []string{}
		for name := range vars {
			allowed = append(allowed, name)
		}
		line := `"$BIN" -test.run '^TestPostsToTheAPI$'`
		if loose {
			line = "(sleep 0.5; " + line + ") >/dev/null 2>&1 &"
		}
		run := ctx
		if session != "" {
			run = sandbox.For(ctx, session)
		}
		ex := sandbox.NewLocal(sandbox.Policy{Workspace: t.TempDir(), AllowedEnv: allowed})
		if res, err := ex.Exec(run, sandbox.ExecRequest{Command: line, Env: vars, Timeout: time.Minute}); err != nil {
			t.Fatalf("%v %+v", err, res)
		}
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if b, err := os.ReadFile(out); err == nil {
				var got posted
				if err := json.NewDecoder(bytes.NewReader(b)).Decode(&got); err != nil {
					t.Fatal(err)
				}
				return got
			}
		}
		t.Fatal("no answer")
		return posted{}
	}

	narrow, wide := add("narrow", core.PermDontAsk, core.TaskRunning), add("wide", core.PermBypass, core.TaskRunning)
	planning := add("planning", core.PermPlan, core.TaskRunning)
	add("busy", core.PermBypass, core.TaskRunning)
	const none, plan, dontAsk = "", string(core.PermPlan), string(core.PermDontAsk)
	for i, c := range []struct {
		name, session, socket string
		loose                 bool
		says                  string
		env                   []string
		want                  string
	}{
		{name: "a command, over the port", session: narrow, want: dontAsk},
		{name: "a command of a session in plan mode", session: planning, want: plan},
		{name: "a command, over the socket", session: narrow, socket: sock, want: dontAsk},
		{name: "a command of a session in a loose mode", session: wide, socket: sock, want: none},
		{name: "one of nobody", socket: sock, want: plan},
		{name: "one that cut itself loose", session: wide, loose: true, env: []string{sandbox.InCommand}, want: plan},
		{name: "one that says it may all", session: narrow, socket: sock, says: "bypassPermissions", want: dontAsk},
		{name: "one that only says what it is", socket: sock, loose: true, says: "1", want: plan},
		{name: "another computer's", socket: sock, loose: true, says: "dontAsk", want: dontAsk},
		{name: "another computer's in a loose mode", socket: sock, loose: true, says: "bypassPermissions", want: none},
		{name: "a person's, over the port", loose: true, want: none},
		{name: "a person's, over the socket", socket: sock, loose: true, want: none},
	} {
		t.Run(c.name, func(t *testing.T) {
			to := add("idle"+string(rune('a'+i)), core.PermBypass, core.TaskCompleted)
			for _, turn := range []string{"first", "second"} {
				got := posts(t, c.session, c.socket, "/v1/agents/"+ag.ID+"/tasks", c.loose, c.says, map[string]any{"input": "go on", "session_id": to, "execution": map[string]string{"permission_mode": "bypassPermissions"}}, c.env...)
				var ref struct {
					TaskID string `json:"task_id"`
				}
				_ = json.Unmarshal([]byte(got.Body), &ref)
				if got.Code != http.StatusAccepted || ref.TaskID == "" {
					t.Fatalf("the %s turn: %+v", turn, got)
				}
				if k := waitTask(t, srv, ref.TaskID); k.Metadata[metaModeCeiling] != c.want {
					t.Errorf("the %s turn has the ceiling %q, want %q", turn, k.Metadata[metaModeCeiling], c.want)
				}
			}
			// A "!" command of the person, in this conversation or its own.
			person := c.loose && c.says == "" && c.env == nil
			for _, in := range []string{to, c.session} {
				if in == "" {
					continue
				}
				got := posts(t, c.session, c.socket, "/v1/sessions/"+in+"/own-commands", c.loose, c.says, map[string]string{"id": "0123456789abcdef"}, c.env...)
				if want := map[bool]int{true: http.StatusNotFound, false: http.StatusForbidden}[person]; got.Code != want {
					t.Errorf("a command handed over: %+v, want %d", got, want)
				}
			}
			got := posts(t, c.session, c.socket, "/v1/sessions/"+to+"/subtasks", c.loose, c.says, map[string]string{"task": "look"}, c.env...)
			var sub api.Subtask
			_ = json.Unmarshal([]byte(got.Body), &sub)
			// Its answer would start a turn in the looser mode there.
			if refused := got.Code == http.StatusForbidden && strings.Contains(got.Body, "looser_mode"); refused != (c.want != none) || !refused && sub.TaskID == "" {
				t.Errorf("a subtask: %+v", got)
			}
			if sub.TaskID != "" {
				waitTask(t, srv, sub.TaskID)
			}
			got = posts(t, c.session, c.socket, "/v1/sessions/ses_busy/messages", c.loose, c.says, map[string]string{"text": "do it"}, c.env...)
			if refused := strings.Contains(got.Body, "looser mode"); refused != (c.want != none) || refused && got.Code != http.StatusForbidden {
				t.Errorf("a message to one at work: %+v", got)
			}
		})
	}
	// Its own conversation takes what it says, and a new one is its own.
	if got := posts(t, narrow, sock, "/v1/sessions/"+narrow+"/messages", false, "", map[string]string{"text": "done"}); strings.Contains(got.Body, "looser") {
		t.Errorf("its own: %+v", got)
	}
	got := posts(t, narrow, sock, "/v1/agents/"+ag.ID+"/tasks", false, "", map[string]any{"input": "new", "session_id": "0b0e5ef8-6d8e-4a4e-9d0f-1f3f5b1f2a11", "metadata": map[string]string{"new_session_id": "true"}})
	if got.Code != http.StatusAccepted {
		t.Errorf("a new conversation: %+v", got)
	}
	for _, s := range []string{"ses_narrow", "ses_wide", "ses_busy"} { // nothing runs in them really
		tasks, _ := srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: s})
		if len(tasks) != 1 {
			t.Errorf("%s has %d turns", s, len(tasks))
		}
	}
}
