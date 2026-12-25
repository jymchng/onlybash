package runtime

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

// Only the conversation in a terminal is asked to sign in to an MCP server.
func TestWhoIsAskedToSignIn(t *testing.T) {
	task := func(parent string, set ...string) *Config {
		cfg := &Config{Task: &core.Task{ParentTaskID: parent, Metadata: map[string]string{}}}
		for _, k := range set {
			cfg.Task.Metadata[k] = "true"
		}
		return cfg
	}
	for name, c := range map[string]struct {
		cfg  *Config
		want bool
	}{
		"in a terminal":     {task("", "interactive"), true},
		"-p":                {task(""), false},
		"a subagent":        {task("tsk_1", "interactive"), false},
		"in the background": {task("", "interactive", UnattendedKey), false},
	} {
		if got := attended(c.cfg); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	shown := 0
	a := &serverAsker{server: "s", show: func(_ context.Context, qs []core.Question) (map[string]string, error) {
		if shown++; qs[0].Action != core.ActionMCPSignIn || qs[0].URL != "https://example.com/mcp" || qs[0].From != "s" {
			t.Errorf("%+v", qs)
		}
		return map[string]string{qs[0].Question: core.AnswerSignIn}, nil
	}}
	f := &mcp.Form{SignIn: "https://example.com/mcp"}
	if _, ok := a.ask(t.Context(), f); !ok || !f.Asked || a.said != "" {
		t.Error(ok, f.Asked, a.said)
	}
	a.away = true
	f.Asked = false
	if _, ok := a.ask(t.Context(), f); ok || f.Asked || a.said != "" || shown != 1 {
		t.Error("asked for a call in the background", a.said)
	}
}
