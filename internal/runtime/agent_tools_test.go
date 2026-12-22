package runtime

import (
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// agent_tools cover MCP tools by their real names; every line must allow a
// tool, and the tools that end a run stay.
func TestAgentTools(t *testing.T) {
	external := func(names ...string) (out []ExternalTool) {
		for _, n := range names {
			out = append(out, ExternalTool{Schema: model.ToolSchema{Name: n}})
		}
		return out
	}
	build := func(meta map[string]string) (*toolRegistry, *Config) {
		cfg := &Config{
			Execution: core.ExecutionConfig{Mode: core.ModeGuided}, Task: &core.Task{Metadata: meta},
			ExternalTools: external("mcp__gh__read", "mcp__gh__write", "mcp__ghost__read", "mcp__db__query"),
		}
		return NewEngine(Options{}).buildTools(cfg, &Workspace{Memory: t.TempDir()}, NewTranscript("")), cfg
	}
	for spec, want := range map[string][]string{
		"bash,mcp__gh": {"bash", "finish", "mcp__gh__read", "mcp__gh__write"},
		"mcp__gh__*,mcp__db__query\nmcp__gh__read": {"finish", "mcp__gh__read"},
		"bash\nweb_search":                         {"finish"},
		"mcp":                                      {"finish"},
		"":                                         {"finish"},
	} {
		r, cfg := build(map[string]string{AgentToolsKey: spec})
		got := slices.Clone(r.order)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q offers %q, want %q", spec, got, want)
		}
		for _, x := range cfg.ExternalTools { // what an on-demand gateway sees
			if !slices.Contains(want, x.Schema.Name) {
				t.Errorf("%q still reaches %s", spec, x.Schema.Name)
			}
		}
	}
	// The lists apply after --tools, they do not bring anything back.
	if r, _ := build(map[string]string{AgentToolsKey: "bash,web_search", "tools": "web_search"}); r.has("bash") || !r.has("web_search") {
		t.Errorf("with tools: %q", r.order)
	}
}

func TestTaskToolListsAgents(t *testing.T) {
	e := NewEngine(Options{})
	if got := e.taskTool(&Config{}).schema.Description; got != taskDescription {
		t.Error("the task description changed without agent files")
	}
	if got := e.taskTool(&Config{TaskAgents: "- a: b"}).schema.Description; got != taskDescription+taskAgentsIntro+"- a: b" {
		t.Errorf("%q", got)
	}
}
