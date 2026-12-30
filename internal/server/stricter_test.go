package server

import (
	"context"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestStricter(t *testing.T) {
	type md = map[string]string
	for name, c := range map[string]struct{ own, now, want md }{
		"nothing":         {md{"tools": "Bash", "x": "y"}, md{"allowed_tools": "Bash"}, md{"tools": "Bash", "x": "y"}},
		"the same":        {md{"disallowed_tools": "a\nb", "settings": `{"webTools":true}`}, md{"disallowed_tools": "a\nb", "settings": `{"webTools":true}`}, md{"disallowed_tools": "a\nb", "settings": `{"webTools":true}`}},
		"rules":           {md{"disallowed_tools": "a"}, md{"disallowed_tools": "b\na"}, md{"disallowed_tools": "a\nb"}},
		"tools":           {md{"tools": "Bash,Read"}, md{"tools": "bash,Edit"}, md{"tools": "bash"}},
		"new tools":       {md{}, md{"tools": "none"}, md{"tools": "none"}},
		"no common tools": {md{"tools": "Bash"}, md{"tools": "Read"}, md{"tools": "none"}},
		"lists of agents": {md{runtime.AgentToolsKey: "bash"}, md{runtime.AgentToolsKey: "read"}, md{runtime.AgentToolsKey: "bash\nread"}},
		"sources":         {md{"setting_sources": "user,project"}, md{"setting_sources": "project,local"}, md{"setting_sources": "project"}},
		"no sources":      {md{"setting_sources": "user"}, md{"setting_sources": ","}, md{"setting_sources": "none"}},
		"switches":        {md{"bare": "true"}, md{runtime.RestrictedKey: "true", promptsKey: "none"}, md{"bare": "true", runtime.RestrictedKey: "true", promptsKey: "none"}},
		"no more skips":   {md{runtime.SkipCriticalRmKey: "true"}, md{}, md{}},
		"servers":         {md{"mcp_config": `{"a":{}}`}, md{"strict_mcp_config": "true"}, md{"strict_mcp_config": "true"}},
		"common servers": {md{"strict_mcp_config": "true", "mcp_config": `{"a":{"command":"x"},"b":{"command":"y"}}`}, md{"strict_mcp_config": "true", "mcp_config": `{"b":{"command":"y"},"c":{"command":"z"}}`},
			md{"strict_mcp_config": "true", "mcp_config": `{"b":{"command":"y"}}`}},
	} {
		got := maps.Clone(c.own)
		if err := stricter(got, c.now); err != nil || !maps.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}

// Who goes on with a conversation under stricter flags has them hold for the
// subagents that it made before.
func TestAnOlderSubagentObeysTheConversation(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}})
	ctx := context.Background()
	_, seed := seedAgentAndTask(t, srv, "first")
	first := &core.Task{ID: "tsk_first", AgentID: seed.AgentID, SessionID: "ses_main", State: core.TaskCompleted, Input: "x", Metadata: map[string]string{InteractiveKey: "true"}, CreatedAt: core.Now(), Version: 1}
	child := &core.Task{ID: "tsk_child", AgentID: first.AgentID, SessionID: "ses_child", ParentTaskID: first.ID, State: core.TaskCompleted, Input: "x", Metadata: map[string]string{"delegated": "true", "tools": "Bash,Read"}, CreatedAt: core.Now(), Version: 1}
	next := &core.Task{ID: "tsk_next", AgentID: first.AgentID, SessionID: first.SessionID, State: core.TaskCompleted, Input: "y", Metadata: map[string]string{"disallowed_tools": "Bash(rm *)", "tools": "Bash", InteractiveKey: "true"}, CreatedAt: core.Now(), Version: 1}
	for _, k := range []*core.Task{first, child, next} {
		if err := srv.Store.CreateTask(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	r := &recipient{agentID: child.AgentID, last: child, Recipient: runtime.Recipient{Name: "x", SessionID: child.SessionID, Kind: "subagent"}}
	id, err := exec.startMessageTurn(ctx, r, "hello", first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, id)
	got, err := srv.Store.GetTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Metadata["disallowed_tools"] != "Bash(rm *)" || got.Metadata["tools"] != "bash" {
		t.Errorf("%v", got.Metadata)
	}
}

// A terminal that opened a conversation with stricter flags has them hold for
// what starts there before its first prompt, and only until then.
func TestTheFlagsOfAnOpenTerminalHold(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}, {Text: "ok"}, {Text: "ok"}, {Text: "ok"}})
	ctx := context.Background()
	_, seed := seedAgentAndTask(t, srv, "first")
	start := core.Now().Add(-time.Minute)
	if err := srv.Store.CreateSession(ctx, &core.Session{ID: "ses_open", AgentID: seed.AgentID, Status: core.SessionIdle, CreatedAt: start, Version: 1}); err != nil {
		t.Fatal(err)
	}
	prompt := func(id string, at time.Time) *core.Task {
		k := &core.Task{ID: id, AgentID: seed.AgentID, SessionID: "ses_open", State: core.TaskCompleted, Input: "x", Metadata: map[string]string{InteractiveKey: "true", "tools": "Bash,Edit"}, CreatedAt: at, Version: 1}
		if err := srv.Store.CreateTask(ctx, k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	last := prompt("tsk_p1", start)
	x := &extensions{exec: exec}
	for _, flags := range []map[string]string{{"disallowed_tools": "Bash(rm *)", "allowed_tools": "Edit"}, {"tools": "Bash"}, {"effort": "low"}} {
		if err := x.Opened(ctx, "ses_open", flags); err != nil {
			t.Fatal(err)
		}
	}
	message := func(extra map[string]string) map[string]string {
		t.Helper()
		r := &recipient{agentID: seed.AgentID, last: last, Recipient: runtime.Recipient{Name: "x", SessionID: "ses_open"}}
		id, err := exec.startMessageTurnMeta(ctx, r, "hello", "ses_other", extra)
		if err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, id)
		got, err := srv.Store.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return got.Metadata
	}
	for _, extra := range []map[string]string{nil, {core.MetaSchedule: "sch_1"}} {
		if m := message(extra); m["disallowed_tools"] != "Bash(rm *)" || m["tools"] != "bash" || m["allowed_tools"] != "" {
			t.Errorf("%v: %v", extra, m)
		}
	}
	if m, err := exec.presentFlags(ctx, "ses_open"); err != nil || m["disallowed_tools"] != "Bash(rm *)" { // what a subagent obeys
		t.Errorf("%v %v", m, err)
	}
	last = prompt("tsk_p2", core.Now())
	if m := message(nil); m["disallowed_tools"] != "" || m["tools"] != "Bash,Edit" {
		t.Errorf("after a prompt: %v", m)
	}
}

// What runs outside a turn, as the hooks of /compact and of the end, obeys the
// flags of the terminal that has the conversation open.
func TestHooksOutsideATurnObeyTheOpenTerminal(t *testing.T) {
	for name, flags := range map[string]map[string]string{
		"": nil, "bare": {"bare": "true"}, "restricted": {runtime.RestrictedKey: "true"}, "sources": {"setting_sources": "none"},
		"settings": {flagKey: `{"disableAllHooks":true}`},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHookHarness(t, repeatTurns(2, "echo hi"))
			h.settings(h.shared(), "echo x >> "+h.mark, "")
			h.approve()
			task := h.run(h.project, map[string]string{InteractiveKey: "true"})
			ctx := context.Background()
			if err := os.Remove(h.mark); err != nil {
				t.Fatal(err) // the hooks of the turn itself ran
			}
			if err := (&extensions{exec: h.srv.executor}).Opened(ctx, task.SessionID, flags); err != nil {
				t.Fatal(err)
			}
			h.between(task.SessionID)
			if ran := fileExists(h.mark); ran != (flags == nil) {
				t.Errorf("a hook ran: %v", ran)
			}
		})
	}
}

// A side question from a browser is answered in a copy, which no terminal has
// open: the flags of the terminal that has the conversation open count there.
func TestAsideFromABrowserObeysTheOpenTerminal(t *testing.T) {
	for name, flags := range map[string]map[string]string{
		"": nil, "bare": {"bare": "true"}, "restricted": {runtime.RestrictedKey: "true"}, "sources": {"setting_sources": "none"},
		"settings": {flagKey: `{"disableAllHooks":true}`}, "safe": {safeModeKey: "true"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHookHarness(t, repeatTurns(2, "echo hi"))
			h.settings(h.shared(), "echo x >> "+h.mark, "")
			h.approve()
			task := h.run(h.project, map[string]string{InteractiveKey: "true"})
			if err := os.Remove(h.mark); err != nil {
				t.Fatal(err) // the hooks of the turn itself ran
			}
			if err := (&extensions{exec: h.srv.executor}).Opened(context.Background(), task.SessionID, flags); err != nil {
				t.Fatal(err)
			}
			h.run(h.project, map[string]string{InteractiveKey: "true", core.MetaBrowser: "true", core.MetaAsideOf: task.SessionID, "no_session_persistence": "true"})
			if ran := fileExists(h.mark); ran != (flags == nil) {
				t.Errorf("a hook ran: %v", ran)
			}
		})
	}
}
