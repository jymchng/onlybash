package server

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// fakeHarness is executorHarness with the fake provider returned, so a test
// can read what each model call carried.
func fakeHarness(t *testing.T, script []model.FakeTurn) (*Server, *Executor, *model.Fake) {
	t.Helper()
	fake := model.NewFake(script)
	srv, err := New(context.Background(), &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(),
		Transport: "memory", LeaseTTL: 30 * time.Second, Executor: "local",
		Provider: "fake", Model: "fake-1",
	}, Options{Version: "test", Provider: fake})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.executor, fake
}

// A task's model calls carry its own session's id.
func TestExecutorSendsSessionID(t *testing.T) {
	srv, exec, fake := fakeHarness(t, []model.FakeTurn{{Text: "done"}})
	_, task := seedAgentAndTask(t, srv, "hi")
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	done := waitTask(t, srv, task.ID)
	ids := fake.SessionIDs()
	if len(ids) == 0 || done.SessionID == "" {
		t.Fatalf("calls %v, session %q", ids, done.SessionID)
	}
	for _, id := range ids {
		if id != done.SessionID {
			t.Fatalf("model call session id = %q, want the task's session %q", id, done.SessionID)
		}
	}
}

// A run started from inside a conversation (a teammate's message, a
// subagent) sends that conversation's id, not its own session's.
func TestRunsInsideAConversationSendItsID(t *testing.T) {
	t.Run("teammate", func(t *testing.T) {
		srv, exec, fake := fakeHarness(t, []model.FakeTurn{{Text: "done"}})
		_, task := seedAgentAndTask(t, srv, "hi")
		ctx := model.WithSessionID(context.Background(), "ses_main")
		if err := exec.Run(context.WithoutCancel(ctx), task.ID); err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, task.ID)
		for _, id := range fake.SessionIDs() {
			if id != "ses_main" {
				t.Fatalf("model call session id = %q, want ses_main", id)
			}
		}
	})
	t.Run("subagent", func(t *testing.T) {
		srv, exec, fake := fakeHarness(t, []model.FakeTurn{{Text: "child done"}})
		_, task := seedAgentAndTask(t, srv, "delegate please")
		d := &delegator{exec: exec, parent: task}
		ctx := model.WithSessionID(context.Background(), "ses_main")
		if _, err := d.Delegate(ctx, "helper", "do the thing"); err != nil {
			t.Fatalf("Delegate: %v", err)
		}
		ids := fake.SessionIDs()
		if len(ids) == 0 {
			t.Fatal("no model call")
		}
		for _, id := range ids {
			if id != "ses_main" {
				t.Fatalf("model call session id = %q, want ses_main", id)
			}
		}
	})
}
