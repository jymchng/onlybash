package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestKeptFlags(t *testing.T) {
	type md = map[string]string
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	turn := func(minute int, meta md) *core.Task {
		return &core.Task{SessionID: "ses_a", Metadata: meta, CreatedAt: at.Add(time.Duration(minute) * time.Minute)}
	}
	begun := turn(1, md{InteractiveKey: "true", "disallowed_tools": "Bash(touch *)", "tools": "Bash,Read", "skip_critical_rm": "true", "named_files": "/x"})
	child := turn(9, md{InteractiveKey: "true"})
	child.ParentTaskID = "tsk_x"
	other := turn(9, md{InteractiveKey: "true"})
	other.SessionID = "ses_b"
	for name, c := range map[string]struct {
		tasks  []*core.Task
		opened *core.SessionOpened
		deny   string
		tools  string
	}{
		"none":               {},
		"its newest":         {tasks: []*core.Task{turn(2, md{InteractiveKey: "true", "disallowed_tools": "Edit"}), begun}, deny: "Edit"},
		"a -p run beside it": {tasks: []*core.Task{begun, turn(2, md{"await_background_agents": "true"})}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"only a -p run":      {tasks: []*core.Task{turn(2, md{"await_background_agents": "true", "tools": "Read"})}, tools: "Read"},
		"a message":          {tasks: []*core.Task{begun, turn(2, md{InteractiveKey: "true", "message_from": "x"})}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"a schedule":         {tasks: []*core.Task{begun, turn(2, md{core.MetaSchedule: "x"})}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"a program":          {tasks: []*core.Task{begun, turn(2, md{InteractiveKey: "true", core.MetaFromProgram: "true"})}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"of a visitor":       {tasks: []*core.Task{begun, turn(2, md{InteractiveKey: "true", "disallowed_tools": "Edit", core.MetaNarrowed: "true"})}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"only of a visitor":  {tasks: []*core.Task{turn(2, md{InteractiveKey: "true", "disallowed_tools": "Edit", core.MetaNarrowed: "true"})}, deny: "Edit"},
		"not its own":        {tasks: []*core.Task{begun, child, other}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"opened since":       {tasks: []*core.Task{begun}, opened: &core.SessionOpened{At: at.Add(time.Hour), Metadata: md{"disallowed_tools": "Edit", "tools": "Read"}}, deny: "Bash(touch *)\nEdit", tools: "read,view_image"},
		"opened before":      {tasks: []*core.Task{begun}, opened: &core.SessionOpened{At: at, Metadata: md{"tools": "Read"}}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"opened, no prompt":  {opened: &core.SessionOpened{At: at, Metadata: md{"tools": "Read"}}, tools: "Read"},
		"opened, a message":  {tasks: []*core.Task{turn(5, md{InteractiveKey: "true", "message_from": "x"})}, opened: &core.SessionOpened{At: at, Metadata: md{"tools": "Read"}}, tools: "Read"},
	} {
		got, err := KeptFlags(&core.Session{ID: "ses_a", Opened: c.opened}, c.tasks)
		if err != nil || got["disallowed_tools"] != c.deny || got["tools"] != c.tools || got["skip_critical_rm"] != "" || got["named_files"] != "" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if begun.Metadata["skip_critical_rm"] != "true" {
		t.Error("the turn itself was changed")
	}
	if _, err := KeptFlags(&core.Session{ID: "ses_a", Opened: &core.SessionOpened{At: at.Add(time.Hour), Metadata: md{"settings": "{"}}}, []*core.Task{begun}); err == nil {
		t.Error("settings that cannot be read are taken for none")
	}
}

// A message to a conversation in the background obeys the flags it keeps, also
// after a run of -p that had none.
func TestAMessageObeysTheKeptFlags(t *testing.T) {
	for _, background := range []bool{true, false} {
		srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}})
		ctx := context.Background()
		_, seed := seedAgentAndTask(t, srv, "first")
		if err := srv.Store.CreateSession(ctx, &core.Session{ID: "ses_bg", AgentID: seed.AgentID, Background: background, CreatedAt: core.Now()}); err != nil {
			t.Fatal(err)
		}
		first := &core.Task{ID: "tsk_first", AgentID: seed.AgentID, SessionID: "ses_bg", State: core.TaskCompleted, Input: "x", Metadata: map[string]string{InteractiveKey: "true", "disallowed_tools": "Bash(touch *)"}, CreatedAt: core.Now(), Version: 1}
		printed := &core.Task{ID: "tsk_print", AgentID: seed.AgentID, SessionID: "ses_bg", State: core.TaskCompleted, Input: "y", Metadata: map[string]string{"await_background_agents": "true"}, CreatedAt: core.Now().Add(time.Millisecond), Version: 1}
		for _, k := range []*core.Task{first, printed} {
			if err := srv.Store.CreateTask(ctx, k); err != nil {
				t.Fatal(err)
			}
		}
		id, err := exec.startMessageTurn(ctx, &recipient{agentID: seed.AgentID, last: printed, Recipient: runtime.Recipient{Name: "x", SessionID: "ses_bg"}}, "hello", "ses_other")
		if err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, id)
		task, err := srv.Store.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		session, err := srv.Store.GetSession(ctx, "ses_bg")
		if err != nil {
			t.Fatal(err)
		}
		if err := exec.limitsOf(ctx, task, session); err != nil {
			t.Fatal(err)
		}
		want := ""
		if background {
			want = "Bash(touch *)"
		}
		if got := task.Metadata["disallowed_tools"]; got != want {
			t.Errorf("in the background %v: %q", background, got)
		}
	}
}

// What another terminal, a schedule or the browser sends to a session does not
// go by the flags of a terminal that opened it and sent the last prompt there.
func TestAVisitorsFlagsHoldForItsPromptsOnly(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("done") })
	sid := w.session(map[string]string{InteractiveKey: "true", "disallowed_tools": "Bash(mkdir *)"})
	w.quiet(sid)
	w.mustSubmit(sid, "of the visitor", map[string]string{InteractiveKey: "true", "disallowed_tools": "Bash(mkdir *)\nBash(touch *)", core.MetaNarrowed: "true"})
	w.quiet(sid)
	r := &recipient{Recipient: runtime.Recipient{Name: "x", SessionID: sid}}
	r.saw(w.tasks(sid))
	if _, err := w.srv.executor.startTurnWith(context.Background(), r, "hello from elsewhere", "other:ses_x", turnStart{}); err != nil {
		t.Fatal(err)
	}
	w.quiet(sid)
	tasks := w.tasks(sid)
	last := tasks[len(tasks)-1]
	if got := last.Metadata["disallowed_tools"]; !strings.Contains(last.Input, "hello from elsewhere") || got != "Bash(mkdir *)" {
		t.Errorf("%q runs without %q", last.Input, got)
	}
	if _, _, meta, ok := BrowserTurn(tasks); !ok || meta["disallowed_tools"] != "Bash(mkdir *)" {
		t.Errorf("the browser sends with %v", meta)
	}
}
