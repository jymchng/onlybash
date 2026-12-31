package server

import (
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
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
		"not its own":        {tasks: []*core.Task{begun, child, other}, deny: "Bash(touch *)", tools: "Bash,Read"},
		"opened since":       {tasks: []*core.Task{begun}, opened: &core.SessionOpened{At: at.Add(time.Hour), Metadata: md{"disallowed_tools": "Edit", "tools": "Read"}}, deny: "Bash(touch *)\nEdit", tools: "Read"},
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
