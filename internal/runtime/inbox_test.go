package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func lastUser(req model.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == model.RoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

// TestInboxAtToolBoundary: a message typed while a tool runs reaches the
// model with that tool's result, not after the turn, and clients hear of
// it (user.message).
func TestInboxAtToolBoundary(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	g := &gatedExec{release: make(chan struct{})}
	tr := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "slow build"})),
		textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.Executor, tr.cfg.Shells = g, shells
	if shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m0", Text: "early"}) {
		t.Fatal("no turn runs yet: the post must be refused")
	}
	done := make(chan error, 1)
	go func() { _, err := tr.engine.Run(context.Background(), tr.cfg); done <- err }()
	waitFor(t, func() bool { return len(shells.List("ses_test")) == 1 })
	if !shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m1", Text: "use subagents to help you"}) {
		t.Fatal("the running turn refused the message")
	}
	close(g.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := lastUser(tr.script.requests[1]); !strings.Contains(got, "use subagents to help you") || !strings.Contains(got, "while you were working") {
		t.Fatalf("second call's user message: %q", got)
	}
	var seen bool
	tr.eventsM.Lock()
	for _, ev := range tr.events {
		if ev.Type == "user.message" {
			ids, _ := ev.Data["ids"].([]string)
			seen = len(ids) == 1 && ids[0] == "m1"
		}
	}
	tr.eventsM.Unlock()
	if !seen {
		t.Fatal("no user.message event for m1")
	}
	if shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m2", Text: "late"}) {
		t.Fatal("a finished turn must refuse messages")
	}
}

// TestInboxKeepsTurnGoing: a message that arrives while the model writes
// its final answer is answered in the same turn.
func TestInboxKeepsTurnGoing(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	tr := newTestRun(t,
		textTurn("first answer", model.Usage{InputTokens: 10, OutputTokens: 2}),
		textTurn("second answer", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.Shells = shells
	tr.script.onCall = func(n int) {
		if n == 0 {
			shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m1", Text: "also check the docs"})
		}
	}
	res, err := tr.engine.Run(context.Background(), tr.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.script.requests) != 2 || !strings.Contains(lastUser(tr.script.requests[1]), "also check the docs") {
		t.Fatalf("requests: %d", len(tr.script.requests))
	}
	if res.Output != "second answer" {
		t.Fatalf("output %q", res.Output)
	}
}

// A message is taken back or read, never both, and one that no person typed
// stays.
func TestWithdrawUserMessages(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	shells.OpenInbox("ses_a", "tsk_1")
	for _, m := range []runtime.UserMessage{{ID: "one", Text: "1"}, {ID: "two", Text: "2"}, {ID: "agent", Text: "3", NotTyped: true}} {
		shells.PostUserMessage("ses_a", m)
	}
	if got := shells.WithdrawUserMessages("ses_b", []string{"one"}); len(got) != 0 {
		t.Errorf("another session took back %v", got)
	}
	if got := shells.WithdrawUserMessages("ses_a", []string{"one", "agent", "none"}); len(got) != 1 || got[0] != "one" {
		t.Errorf("took back %v", got)
	}
	if got := shells.TakeUserMessages("ses_a", "tsk_1"); len(got) != 2 || got[0].ID != "two" || got[1].ID != "agent" {
		t.Errorf("the turn reads %v", got)
	}
	if got := shells.WithdrawUserMessages("ses_a", []string{"two"}); len(got) != 0 {
		t.Errorf("took back %v after it was read", got)
	}
}

// TestInboxWaitsWhenDeclined: a message typed while a permission prompt was
// open is not read by the turn that the "no" ends. It goes back to who sent
// it, as the next turn; read here, nobody would ever answer it.
func TestInboxWaitsWhenDeclined(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "make deploy"})))
	tr.cfg.Shells, tr.cfg.Modes, tr.cfg.Execution.PermissionMode = shells, runtime.NewModes(), core.PermManual
	tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
		if !shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m1", Text: "only build it"}) {
			t.Error("the running turn refused the message")
		}
		return nil, runtime.ErrDeclined
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if n := len(tr.script.requests); n != 1 {
		t.Fatalf("%d requests: the no did not end the turn", n)
	}
	tr.eventsM.Lock()
	defer tr.eventsM.Unlock()
	for _, ev := range tr.events {
		if ev.Type == "user.message" {
			t.Fatalf("a turn that ended without an answer read the message: %v", ev.Data)
		}
	}
}

// A run that fails before its first step passes on what came for it.
func TestUnreadWhenTheRunDoesNotBegin(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	tr := newTestRun(t)
	var got []string
	tr.cfg.Shells, tr.cfg.Unread = shells, func(m *runtime.UserMessage) { got = append(got, m.ID) }
	tr.cfg.Workspace = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(tr.cfg.Workspace, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	shells.OpenInbox("ses_test", tr.cfg.Task.ID)
	shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "agent", Text: "1", NotTyped: true})
	shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "typed", Text: "2"})
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err == nil {
		t.Fatal("a run in a file")
	}
	if len(got) != 1 || got[0] != "agent" {
		t.Fatalf("passed on %q", got)
	}
}
