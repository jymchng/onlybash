package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func TestMessengerListsAndDelivers(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "got it"}})
	ctx := context.Background()
	agent, _ := seedAgentAndTask(t, srv, "x")
	now := core.Now()
	mkSession := func(id, title string) *core.Session {
		s := &core.Session{ID: id, AgentID: agent.ID, Title: title, MachineID: "machine-test", Status: core.SessionStatus("active"), CreatedAt: now, UpdatedAt: now, Version: 1}
		if err := srv.Store.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	mkTask := func(id, session, parent string, state core.TaskState, meta map[string]string) *core.Task {
		tk := &core.Task{ID: id, AgentID: agent.ID, SessionID: session, ParentTaskID: parent, State: state,
			Input: "in", Execution: agent.Execution, Metadata: meta, CreatedAt: now, Version: 1}
		if err := srv.Store.CreateTask(ctx, tk); err != nil {
			t.Fatal(err)
		}
		return tk
	}
	me := mkSession("ses_me", "main")
	mine := mkTask("tsk_me", me.ID, "", core.TaskRunning, nil)
	mkSession("ses_child", "")
	mkTask("tsk_child", "ses_child", mine.ID, core.TaskRunning, map[string]string{"description": "Count words"})
	mkSession("ses_other", "docs work")
	mkTask("tsk_other", "ses_other", "", core.TaskCompleted, nil)

	m := &messenger{exec: exec, task: mine, session: me}
	list, err := m.Recipients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range list {
		got[r.Name] = r.Kind + "/" + r.State
	}
	if got["Count words"] != "subagent/busy" || got["docs work"] != "session/idle" || len(list) != 2 {
		t.Fatalf("recipients: %+v", list)
	}

	// Busy subagent: queued as a notice for its next step.
	d, err := m.Send(ctx, "count words", "also count lines")
	if err != nil || d.Status != "queued" {
		t.Fatalf("send to subagent: %+v %v", d, err)
	}
	notes := srv.shells.TakeNotices("ses_child")
	// Its last answer comes back by itself: it is not told to send it, too.
	if len(notes) != 1 || !strings.Contains(notes[0], "also count lines") || !strings.Contains(notes[0], "which started you") || strings.Contains(notes[0], `to="ses_me"`) {
		t.Fatalf("notice: %v", notes)
	}

	// Idle session: a turn starts there.
	d, err = m.Send(ctx, "docs work", "please review")
	if err != nil || d.Status != "started" || d.TaskID == "" {
		t.Fatalf("send to session: %+v %v", d, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		tk, err := srv.Store.GetTask(ctx, d.TaskID)
		if err == nil && tk.State.Terminal() {
			if tk.SessionID != "ses_other" || !strings.Contains(tk.Input, "please review") || tk.Metadata["message_from"] != "ses_me" {
				t.Fatalf("task: %+v", tk)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("message turn did not finish")
		}
		time.Sleep(50 * time.Millisecond)
	}

	if _, err := m.Send(ctx, "nobody", "hi"); err == nil || !strings.Contains(err.Error(), "you can message") {
		t.Fatalf("unknown recipient: %v", err)
	}
}
