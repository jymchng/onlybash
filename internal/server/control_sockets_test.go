package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// shortDir is for sockets.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "obs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d + "/s"
}

// socketHarness is executorHarness with control sockets on, in a short
// private folder (socket paths are limited to ~104 bytes).
func socketHarness(t *testing.T, script []model.FakeTurn) (*Server, *model.Fake) {
	t.Helper()
	t.Setenv("ONLYBASH_SOCKET_DIR", shortDir(t))
	fake := model.NewFake(script)
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(),
		Transport: "memory", LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake, ControlSockets: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, fake
}

func TestSessionControlSocket(t *testing.T) {
	srv, fake := socketHarness(t, []model.FakeTurn{{Text: "first answer"}, {Text: "pong from the session"}})
	_, task := seedAgentAndTask(t, srv, "hello")
	if err := srv.executor.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	done := waitTask(t, srv, task.ID)
	path := ctlsock.PathFor(done.SessionID)
	if fi, err := os.Stat(path); err != nil || fi.Mode()&os.ModeSocket == 0 {
		t.Fatalf("no socket at %s: %v", path, err)
	}
	// The model was told its address.
	reqs, _ := json.Marshal(fake.Requests())
	if !strings.Contains(string(reqs), "Control socket: uds:"+strings.Trim(strconv.Quote(path), `"`)) {
		t.Fatal("system prompt does not state the control socket")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := ctlsock.Call(ctx, path, ctlsock.Request{Op: "status"})
	if err != nil || st.State != "idle" || st.SessionID != done.SessionID || st.Agent != "t" {
		t.Fatalf("status = %+v, %v", st, err)
	}
	resp, err := ctlsock.Call(ctx, path, ctlsock.Request{Op: "send", Message: "ping?", From: "codex", Wait: true})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if resp.Status != "started" || resp.Output != "pong from the session" || resp.State != string(core.TaskCompleted) {
		t.Fatalf("send = %+v", resp)
	}
	msgTask, err := srv.Store.GetTask(ctx, resp.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if msgTask.SessionID != done.SessionID ||
		!strings.Contains(msgTask.Input, `<cross-session-message from="uds-peer" from-name="codex">`) ||
		!strings.Contains(msgTask.Input, "not from your user") {
		t.Fatalf("message turn input = %q", msgTask.Input)
	}
	if _, err := ctlsock.Call(ctx, path, ctlsock.Request{Op: "bogus"}); err == nil {
		t.Fatal("unknown op accepted")
	}

	// Deleting the session closes its socket.
	if err := srv.Store.DeleteSession(ctx, done.SessionID); err != nil {
		t.Fatal(err)
	}
	srv.ctl.reconcile(ctx)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("socket of a deleted session is still there")
	}
}

// send_message to a uds: address reaches that session and gives this
// session's own socket as reply_to.
func TestSendMessageToSocketAddress(t *testing.T) {
	srv, _ := socketHarness(t, []model.FakeTurn{{Text: "a"}, {Text: "b"}, {Text: "c"}})
	_, first := seedAgentAndTask(t, srv, "one")
	if err := srv.executor.Run(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	a := waitTask(t, srv, first.ID)
	second := &core.Task{ID: "tsk_two", AgentID: first.AgentID, State: core.TaskAccepted, Input: "two",
		Execution: first.Execution, CreatedAt: core.Now(), Version: 1}
	if err := srv.Store.CreateTask(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(context.Background(), second.ID); err != nil {
		t.Fatal(err)
	}
	b := waitTask(t, srv, second.ID)
	if a.SessionID == b.SessionID {
		t.Fatal("expected two sessions")
	}
	sessB, _ := srv.Store.GetSession(context.Background(), b.SessionID)
	m := &messenger{exec: srv.executor, task: b, session: sessB}
	d, err := m.Send(context.Background(), ctlsock.Address(ctlsock.PathFor(a.SessionID)), "hi from B")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if d.SessionID != a.SessionID || d.Status != "started" {
		t.Fatalf("delivery = %+v", d)
	}
	got := waitTask(t, srv, d.TaskID)
	if !strings.Contains(got.Input, "from="+strconv.Quote("uds:"+ctlsock.PathFor(b.SessionID))) || !strings.Contains(got.Input, "reply with send_message") {
		t.Fatalf("input = %q", got.Input)
	}
	if _, err := m.Send(context.Background(), ctlsock.Address(ctlsock.PathFor(b.SessionID)), "self"); err == nil {
		t.Fatal("sending to its own socket should fail")
	}
}

// Card #290: a session older than the newest ones lost its socket every few
// seconds, and opened again meanwhile it lost it for good.
func TestControlSocketStaysWhenAskedFor(t *testing.T) {
	srv, _ := socketHarness(t, nil)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour)
	for i := range maxControlSockets + 3 {
		id := fmt.Sprintf("ses_%03d", i)
		if err := srv.Store.CreateSession(ctx, &core.Session{ID: id, Version: 1, CreatedAt: at, UpdatedAt: at.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	srv.ctl.reconcile(ctx)
	if srv.ctl.path("ses_000") != "" || srv.ctl.path("ses_258") == "" {
		t.Fatal("not the newest sessions have a socket")
	}
	p, err := srv.ctl.open1("ses_000")
	if err != nil {
		t.Fatal(err)
	}
	srv.ctl.reconcile(ctx)
	if srv.ctl.path("ses_000") != p {
		t.Error("the socket somebody asked for is closed")
	}
	if _, err := ctlsock.Call(ctx, p, ctlsock.Request{Op: "ping"}); err != nil {
		t.Error(err)
	}
	if err := srv.Store.DeleteSession(ctx, "ses_000"); err != nil {
		t.Fatal(err)
	}
	srv.ctl.reconcile(ctx)
	if srv.ctl.path("ses_000") != "" {
		t.Error("a deleted session keeps its socket")
	}
	srv.ctl.mu.Lock()
	defer srv.ctl.mu.Unlock()
	if n := len(srv.ctl.asked); n != 0 {
		t.Errorf("%d sessions are still remembered", n)
	}
}

// A turn that a message starts asks where the session's client would have
// asked. It used to ask in the approval queue, which no terminal shows.
func TestMessageTurnAsksWhereTheClientWould(t *testing.T) {
	for _, c := range []struct {
		name string
		meta map[string]string
		kind string // of the pending approval; "none": refused without one
	}{
		{"a person's session", map[string]string{InteractiveKey: "true", NoApprovalQueueKey: "true"}, core.ApprovalKindQuestion},
		{"a background session", map[string]string{InteractiveKey: "true", runtime.UnattendedKey: "true"}, core.ApprovalKindQuestion},
		{"a subagent of a person's session", map[string]string{"delegated": "true", PromptUserKey: "true", NoApprovalQueueKey: "true"}, core.ApprovalKindQuestion},
		{"print mode", map[string]string{NoApprovalQueueKey: "true"}, "none"},
		{"an API client that decides approvals", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			touch := func(id string) model.FakeTurn {
				return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: id, Name: "bash", Arguments: `{"command":"touch made-by-message"}`}}}
			}
			script := []model.FakeTurn{{Text: "hello"}, touch("one"), {Text: "done"}, touch("two"), {Text: "done"}}
			if c.kind == core.ApprovalKindQuestion { // "no" ends the turn
				script = []model.FakeTurn{{Text: "hello"}, touch("one"), touch("two")}
			}
			srv, _ := socketHarness(t, script)
			ctx := context.Background()
			_, first := seedAgentAndTask(t, srv, "hi")
			first.Metadata = c.meta
			first.Execution.PermissionMode = core.PermManual
			if err := srv.Store.UpdateTask(ctx, first, first.Version); err != nil {
				t.Fatal(err)
			}
			if err := srv.executor.Run(ctx, first.ID); err != nil {
				t.Fatal(err)
			}
			sid := waitTask(t, srv, first.ID).SessionID

			// The second message follows a turn that no client started.
			for range 2 {
				resp, err := ctlsock.Call(ctx, ctlsock.PathFor(sid), ctlsock.Request{Op: "send", Message: "make the file", From: "codex"})
				if err != nil || resp.Status != "started" {
					t.Fatalf("send = %+v, %v", resp, err)
				}
				var asked *core.Approval
				var task *core.Task
				for end := time.Now().Add(20 * time.Second); asked == nil && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
					task, _ = srv.Store.GetTask(ctx, resp.TaskID)
					if list, _ := srv.Store.ListApprovals(ctx, resp.TaskID, core.ApprovalPending); len(list) > 0 {
						asked = list[0]
					} else if task.State.Terminal() {
						break
					}
				}
				if c.kind == "none" {
					if asked != nil || task.State != core.TaskCompleted {
						t.Fatalf("asked %+v, task %s", asked, task.State)
					}
					continue
				}
				if asked == nil || asked.Kind != c.kind {
					t.Fatalf("asked %+v, want kind %q", asked, c.kind)
				}
				if err := srv.Store.DecideApproval(ctx, asked.ID, core.ApprovalDenied, "user", core.Now()); err != nil {
					t.Fatal(err)
				}
				waitTask(t, srv, resp.TaskID)
			}
		})
	}
}
