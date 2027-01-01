//go:build linux

package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
)

// TestSaysToASocket is no test of its own: programs that
// TestAProgramSpeaksForItsConversation starts are this one.
func TestSaysToASocket(t *testing.T) {
	path := os.Getenv("SAY_TO")
	if path == "" {
		t.Skip("run by TestAProgramSpeaksForItsConversation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := ctlsock.Call(ctx, path, ctlsock.Request{Op: "send", Message: "do it", Mode: os.Getenv("SAY_MODE"), FromProgram: os.Getenv("SAY_PROGRAM") != ""})
	if resp == nil {
		resp = &ctlsock.Response{Error: err.Error()}
	}
	b, _ := json.Marshal(resp)
	out := os.Getenv("SAY_OUT")
	if err := os.WriteFile(out+".part", b, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Rename(out+".part", out)
}

// says runs such a program as a command of a session, "" for none. A loose one
// has cut itself off from the command.
func says(t *testing.T, sessionID, to, mode string, loose, program bool, env ...string) ctlsock.Response {
	t.Helper()
	out := filepath.Join(t.TempDir(), "answer")
	vars := map[string]string{"SAY_TO": to, "SAY_MODE": mode, "SAY_OUT": out, "BIN": os.Args[0]}
	if program {
		vars["SAY_PROGRAM"] = "1"
	}
	for _, name := range env {
		vars[name] = "1"
	}
	allowed := []string{}
	for name := range vars {
		allowed = append(allowed, name)
	}
	line := `"$BIN" -test.run '^TestSaysToASocket$'`
	if loose {
		line = "(sleep 0.5; " + line + ") >/dev/null 2>&1 &"
	}
	ctx := context.Background()
	if sessionID != "" {
		ctx = sandbox.For(ctx, sessionID)
	}
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: t.TempDir(), AllowedEnv: allowed})
	res, err := ex.Exec(ctx, sandbox.ExecRequest{Command: line, Env: vars, Timeout: time.Minute})
	if err != nil {
		t.Fatalf("%v %+v", err, res)
	}
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(out); err == nil {
			var resp ctlsock.Response
			if err := json.Unmarshal(b, &resp); err != nil {
				t.Fatal(err)
			}
			return resp
		}
	}
	t.Fatalf("no answer: %+v", res)
	return ctlsock.Response{}
}

// A program that a command of an agent starts speaks on a control socket for
// the conversation of that command, whatever it says of itself: a turn that it
// starts is in no looser mode, and it joins none in a looser one. When nobody
// can tell for which conversation, the strictest mode holds. A person's own
// program has no limit.
func TestAProgramSpeaksForItsConversation(t *testing.T) {
	ctx := context.Background()
	script := []model.FakeTurn{}
	for range 16 {
		script = append(script, model.FakeTurn{Text: "ok"})
	}
	srv, _ := socketHarness(t, script)
	seedAgentAndTask(t, srv, "x")
	add := func(name string, mode core.PermissionMode, state core.TaskState) string {
		agents, err := srv.Store.ListAgents(ctx, store.AgentFilter{})
		if err != nil || len(agents) == 0 {
			t.Fatal("no agent", err)
		}
		s := &core.Session{ID: "ses_" + name, AgentID: agents[0].ID, Title: name, MachineID: "machine-test", Status: "active", CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
		k := &core.Task{ID: "tsk_" + name, AgentID: agents[0].ID, SessionID: s.ID, State: state, Input: "in", Execution: agents[0].Execution, CreatedAt: core.Now(), Version: 1, Metadata: map[string]string{}}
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
	narrow, wide := add("narrow", core.PermDontAsk, core.TaskRunning), add("wide", core.PermBypass, core.TaskRunning)
	planning := add("planning", core.PermPlan, core.TaskRunning)
	add("busy", core.PermBypass, core.TaskRunning)
	const none, plan, dontAsk = "", string(core.PermPlan), string(core.PermDontAsk)
	for i, c := range []struct {
		name, session, stated string
		loose, program        bool
		env                   []string
		want                  string
	}{
		{name: "a command", session: narrow, want: dontAsk},
		{name: "a command of a session in plan mode", session: planning, want: plan},
		{name: "a command that claims a mode", session: narrow, stated: "bypassPermissions", want: dontAsk},
		{name: "a command of a session in a loose mode", session: wide, want: none},
		{name: "a hook of nobody", want: plan},
		{name: "one that cut itself loose", session: wide, loose: true, env: []string{sandbox.InCommand}, want: plan},
		{name: "one that says what it is", loose: true, program: true, stated: "bypassPermissions", want: plan},
		{name: "a person's", loose: true, want: none},
		{name: "another daemon's agent", loose: true, stated: "plan", want: plan},
	} {
		t.Run(c.name, func(t *testing.T) {
			to := add("idle"+string(rune('a'+i)), core.PermBypass, core.TaskCompleted)
			resp := says(t, c.session, srv.ctl.ensure(to), c.stated, c.loose, c.program, c.env...)
			if !resp.OK || resp.Status != "started" || resp.PermissionMode != c.want {
				t.Errorf("one that is idle: %+v, want mode %q", resp, c.want)
			}
			if resp.TaskID != "" {
				waitTask(t, srv, resp.TaskID)
			}
			resp = says(t, c.session, srv.ctl.ensure("ses_busy"), c.stated, c.loose, c.program, c.env...)
			if resp.OK != (c.want == none) || !resp.OK && !strings.Contains(resp.Error, "looser mode") {
				t.Errorf("one at work: %+v", resp)
			}
		})
	}
	// It may write to its own conversation, as "tell me when it is done".
	if resp := says(t, narrow, srv.ctl.ensure(narrow), "", false, false); !resp.OK || resp.Status != "queued" {
		t.Errorf("its own: %+v", resp)
	}
}
