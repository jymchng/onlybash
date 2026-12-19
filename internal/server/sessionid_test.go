package server

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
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

// A turn sent to a subagent's session from the agents hub (a new task in
// that session, nothing on the context) sends the main conversation's id,
// and so does compacting that session.
func TestHubTurnToSubagentSendsMainID(t *testing.T) {
	srv, exec, fake := fakeHarness(t, []model.FakeTurn{{Text: "main done"}, {Text: "child done"}, {Text: "again"}})
	_, task := seedAgentAndTask(t, srv, "hi")
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	parent := waitTask(t, srv, task.ID)
	mainID := parent.SessionID
	if mainID == "" {
		t.Fatal("main task has no session")
	}

	// The subagent, delegated without an id on the context.
	d := &delegator{exec: exec, parent: parent}
	if _, err := d.Delegate(context.Background(), "helper", "do the thing"); err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	ctx := context.Background()
	kids, err := srv.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: parent.ID})
	if err != nil || len(kids) != 1 || kids[0].SessionID == "" || kids[0].SessionID == mainID {
		t.Fatalf("child tasks %v (err %v)", kids, err)
	}
	childSession := kids[0].SessionID

	// The hub's turn: a new top-level task in the subagent's session.
	now := core.Now()
	hub := &core.Task{
		ID: core.NewID(core.PrefixTask), AgentID: kids[0].AgentID, SessionID: childSession,
		State: core.TaskAccepted, Input: "and now?", Execution: kids[0].Execution,
		CreatedAt: now, Version: 1,
	}
	if err := srv.Store.CreateTask(ctx, hub); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(context.Background(), hub.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, hub.ID)

	ids := fake.SessionIDs()
	if len(ids) != 3 {
		t.Fatalf("model calls = %v, want 3", ids)
	}
	for i, id := range ids {
		if id != mainID {
			t.Fatalf("call %d session id = %q, want the main conversation's %q", i, id, mainID)
		}
	}
	if got := conversationID(ctx, srv.Store, childSession, nil); got != mainID {
		t.Fatalf("conversationID(subagent session) = %q, want %q", got, mainID)
	}
	if got := conversationID(ctx, srv.Store, mainID, nil); got != mainID {
		t.Fatalf("conversationID(main) = %q", got)
	}
}
