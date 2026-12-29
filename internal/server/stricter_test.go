package server

import (
	"context"
	"maps"
	"testing"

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
