package server

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #427: kill_shell stops a subagent that the conversation started, with
// what that one started, and no other: not another conversation's, not the one
// that asks for it, not one of a subagent's, not the person's /subtask.
func TestAnAgentStopsOnlyItsOwn(t *testing.T) {
	h := newTeamHarness(t, bashTurn("touch began; sleep 60"))
	ctx, st, exec := context.Background(), h.srv.Store, h.srv.executor
	ended := make(chan error, 1)
	go func() {
		_, err := (&delegator{exec: exec, parent: h.sp.task}).Delegate(runtime.WithDelegationOptions(ctx,
			runtime.DelegationOptions{Description: "read the parser", Isolation: "none", Background: true}), "explorer", "begin")
		ended <- err
	}()
	h.began()
	tasks, err := st.ListTasks(ctx, store.TaskFilter{ParentTaskID: h.sp.task.ID})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("%v %v", tasks, err)
	}
	child := tasks[0]

	// Others that run, each with its place in the tree.
	stopped := map[string]bool{}
	add := func(id, session, parent string, meta map[string]string) *messenger {
		s := &core.Session{ID: session, AgentID: h.sp.task.AgentID, CreatedAt: core.Now(), Version: 1}
		task := &core.Task{ID: id, AgentID: h.sp.task.AgentID, SessionID: session, ParentTaskID: parent, State: core.TaskRunning,
			Metadata: meta, CreatedAt: core.Now(), Version: 1}
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		exec.mu.Lock()
		exec.children[id] = func() { stopped[id] = true }
		exec.mu.Unlock()
		return &messenger{exec: exec, task: task, session: s}
	}
	main := &messenger{exec: exec, task: h.sp.task, session: h.sp.session}
	inner := add("tsk_inner", "ses_inner", child.ID, map[string]string{"description": "inner"})
	other := add("tsk_other", "ses_other", "", nil)
	add("tsk_theirs", "ses_theirs", "tsk_other", map[string]string{"description": "theirs"})
	add("tsk_typed", "ses_typed", h.sp.task.ID, map[string]string{"description": "typed", forkKey: h.sp.session.ID})
	add("tsk_script", "ses_script", h.sp.task.ID, map[string]string{"description": "of a script", scriptKey: "sh_1"})

	for _, c := range []struct {
		who *messenger
		ref string
	}{
		{main, "tsk_theirs"}, {main, "theirs"}, {main, "ses_other"}, {main, "tsk_other"},
		{main, "tsk_inner"}, {main, "inner"}, {main, "typed"}, {main, "tsk_script"}, {main, ""}, {main, h.sp.task.ID},
		{other, child.ID}, {other, "read the parser"}, {inner, child.ID}, {inner, "tsk_inner"}, {inner, "tsk_typed"},
	} {
		if name, err := c.who.stopAgent(ctx, c.ref); err == nil {
			t.Errorf("%s stopped %q: %s", c.who.session.ID, c.ref, name)
		} else if strings.Contains(err.Error(), "tsk_theirs") != (c.who == other) || strings.Contains(err.Error(), "tsk_typed") {
			t.Errorf("%s hears of what is not its own: %v", c.who.session.ID, err)
		}
	}
	if len(stopped) != 0 || !exec.active(child.ID) {
		t.Fatalf("a refusal stopped %v", stopped)
	}

	if name, err := main.stopAgent(ctx, "Read the parser"); err != nil || !strings.Contains(name, "read the parser") {
		t.Fatalf("%q %v", name, err)
	}
	if err := <-ended; err == nil {
		t.Error("it ended well")
	}
	events, err := st.ListEvents(ctx, h.sp.task.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	told := ""
	for _, ev := range events {
		if ev.Type == "subagent.finished" {
			told, _ = ev.Data["state"].(string)
		}
	}
	if told != string(core.TaskCancelled) {
		t.Errorf("the conversation is told that it is %q", told)
	}
	if now, _ := st.GetTask(ctx, child.ID); now.State != core.TaskCancelled {
		t.Errorf("it is %s", now.State)
	}
	if !stopped["tsk_inner"] || len(stopped) != 1 {
		t.Errorf("with it ended %v", stopped)
	}
	if _, err := main.stopAgent(ctx, child.ID); err == nil {
		t.Error("stopped twice")
	}
	// Two of one name: it says which there are, and stops neither.
	add("tsk_a", "ses_a", h.sp.task.ID, map[string]string{"description": "twin"})
	add("tsk_b", "ses_b", h.sp.task.ID, map[string]string{"description": "twin"})
	if _, err := main.stopAgent(ctx, "twin"); err == nil || !strings.Contains(err.Error(), "tsk_a (twin), tsk_b (twin)") {
		t.Errorf("%v", err)
	}
}

// Card #P128: a print-mode run ends the wait for all that its conversation
// has at work, and touches no other conversation.
func TestStopWhatARunWaitsFor(t *testing.T) {
	h := newTeamHarness(t, bashTurn("touch began; sleep 60"))
	ctx, st, exec := context.Background(), h.srv.Store, h.srv.executor
	ended := make(chan error, 1)
	go func() {
		_, err := (&delegator{exec: exec, parent: h.sp.task}).Delegate(runtime.WithDelegationOptions(ctx,
			runtime.DelegationOptions{Description: "read the parser", Isolation: "none", Background: true}), "explorer", "begin")
		ended <- err
	}()
	h.began()
	stopped := false
	other := &core.Task{ID: "tsk_theirs", AgentID: h.sp.task.AgentID, SessionID: "ses_theirs", ParentTaskID: "tsk_other", State: core.TaskRunning, CreatedAt: core.Now(), Version: 1}
	if err := st.CreateSession(ctx, &core.Session{ID: "ses_theirs", AgentID: h.sp.task.AgentID, CreatedAt: core.Now(), Version: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(ctx, other); err != nil {
		t.Fatal(err)
	}
	exec.mu.Lock()
	exec.children["tsk_theirs"] = func() { stopped = true }
	exec.mu.Unlock()
	main := &messenger{exec: exec, task: h.sp.task, session: h.sp.session}
	if names := main.stopWaiting(ctx); len(names) != 1 || names[0] != "read the parser" {
		t.Errorf("stopped %q", names)
	}
	if err := <-ended; err == nil {
		t.Error("it ended well")
	}
	if stopped {
		t.Error("another conversation's subagent was stopped")
	}
	if names := main.stopWaiting(ctx); len(names) != 0 {
		t.Errorf("again: %q", names)
	}
}
