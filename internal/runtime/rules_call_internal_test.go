package runtime

import (
	"context"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lsp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// The forms of https://code.claude.com/docs/en/permissions.md and skills.md
// for one skill, one subagent and one parameter, read 2026-12-24.
func TestRulesAboutACall(t *testing.T) {
	for _, c := range []struct {
		rule, tool, args string
		want             bool
	}{
		{"Skill(deploy)", "skill", `{"name":"deploy"}`, true},
		{"Skill(deploy)", "skill", `{"NAME":"/Deploy "}`, true},
		{"Skill(deploy)", "skill", `{"name":"deploy","args":"prod"}`, true},
		{"Skill(deploy *)", "skill", `{"name":"deploy","args":"prod"}`, true},
		{"Skill(deploy:*)", "skill", `{"name":"deploy"}`, true},
		{"Skill(deploy)", "skill", `{"name":"plug:deploy"}`, true},
		{"Skill(plug:deploy)", "skill", `{"name":"plug:deploy"}`, true},
		{"Skill(plug:deploy)", "skill", `{"name":"other:deploy"}`, false},
		{"Skill(skill:deploy)", "skill", `{"name":"deploy"}`, true},
		{"Skill(deploy)", "skill", `{"name":"deployed"}`, false},
		{"Skill(dep*)", "skill", `{"name":"deployed"}`, true},
		{"Skill", "skill", `{"name":"x"}`, true},
		{"Skill(deploy)", "task", `{"agent_id":"deploy"}`, false},
		{"Agent(Explore)", "task", `{"agent_id":"explore"}`, true},
		{"Task(Explore)", "task", `{"agent_id":"Explore"}`, true},
		{"Agent(subagent_type:Explore)", "task", `{"agent_id":"Explore"}`, true},
		{"Agent(Explore)", "task", `{"agent_id":"explorer"}`, false},
		{"Agent(isolation:worktree)", "task", `{"agent_id":"a","isolation":"worktree"}`, true},
		{"Agent(isolation:worktree)", "task", `{"agent_id":"a"}`, false},
		{"Agent(model:opus)", "task", `{"agent_id":"a","model":"opus"}`, true},
		{"Agent(model:opus)", "task", `{"agent_id":"a","model":"Opus"}`, true}, // it means the same model
		{"Agent(model:GLM-5*)", "task", `{"agent_id":"a","model":"GLM-5.1"}`, true},
		{"Agent(model:*)", "task", `{"agent_id":"a","model":"haiku"}`, true},
		{"Agent(model:opus)", "task", `{"agent_id":"a","model":"claude-opus-5-5"}`, false}, // as documented
		{"Agent(model:opus)", "task", `{"agent_id":"a"}`, false},
		{"Agent(model:*)", "task", `{"agent_id":"a"}`, false},
		{"Agent(model:opus)", "task", `{"agent_id":"opus"}`, false},
		{"Bash(run_in_background:true)", "bash", `{"command":"ls","run_in_background":true}`, true},
		{"Bash(run_in_background: true)", "bash", `{"command":"ls","background":true}`, true},
		{"Bash(run_in_background:true)", "bash", `{"command":"ls","run_in_background":false}`, false},
		{"Bash(run_in_background:true)", "bash", `{"command":"ls"}`, false},
		{"Bash(timeout_seconds:6*)", "bash", `{"command":"ls","timeout_seconds":600}`, true},
		{"Bash(command:ls)", "bash", `{"command":"ls"}`, false},
		{"Bash(ls:*)", "bash", `{"command":"ls"}`, false}, // decide's
		{"Bash", "bash", `{"command":"ls"}`, false},       // decide's
	} {
		args := callArgs(model.ToolCall{Name: c.tool, Arguments: c.args})
		for list, r := range map[ruleDecision]*PermissionRules{ruleDeny: {Deny: []string{c.rule}}, ruleAsk: {Ask: []string{c.rule}}} {
			got, _ := r.decideCall(c.tool, calledName(c.tool, args), args)
			if (got == list) != c.want {
				t.Errorf("%v %s on %s %s: %v", list, c.rule, c.tool, c.args, got)
			}
		}
	}
}

// "Skill(review)" blocks the bundled /code-review through its alias:
// code.claude.com, skills, read 2026-12-28. A person's own skill has one name.
func TestRulesAboutABundledSkillsOtherName(t *testing.T) {
	own := []skills.Skill{{Name: skills.CodeReview, Scope: skills.ScopeUser}}
	for _, c := range []struct {
		rule, name string
		have       []skills.Skill
		want       bool
	}{
		{"Skill(review)", "code-review", nil, true},
		{"Skill(skill:review)", "code-review", nil, true},
		{"Skill(code-review)", "/Review", nil, true},
		{"Skill(review)", "code-review", own, false},
		{"Skill(security-review)", "code-review", nil, false},
		{"Skill(loop)", "proactive", nil, true},
		{"Skill(proactive)", "loop", nil, true},
		{"Skill(loop)", "proactive", []skills.Skill{{Name: skills.Proactive, Scope: skills.ScopeUser}}, false},
	} {
		args := map[string]any{"name": c.name}
		for list, r := range map[ruleDecision]*PermissionRules{ruleDeny: {Deny: []string{c.rule}}, ruleAsk: {Ask: []string{c.rule}}} {
			cfg := &Config{Rules: r, Skills: skills.WithBundled(c.have, nil)}
			if got, _ := cfg.decideCall("skill", calledName("skill", args), args); (got == list) != c.want {
				t.Errorf("%v %s on %s: %v", list, c.rule, c.name, got)
			}
		}
	}
	both := &Config{Rules: &PermissionRules{Deny: []string{"Skill(review)"}, Ask: []string{"Skill(code-review)"}}, Skills: skills.WithBundled(nil, nil)}
	if got, _ := both.decideCall("skill", "code-review", nil); got != ruleDeny {
		t.Errorf("deny goes before ask: %v", got)
	}
}

// Some providers refuse a request in which one tool's schema is incomplete.
func TestToolSchemasAreComplete(t *testing.T) {
	seen := map[string]bool{}
	check := func(cfg *Config, files bool) {
		e := NewEngine(Options{})
		e.fileTools = files
		e.SetDelegator(fakeDelegator{})
		for _, s := range e.buildTools(cfg, &Workspace{Workspace: t.TempDir(), Memory: t.TempDir()}, NewTranscript("")).schemas() {
			seen[s.Name] = true
			completeSchema(t, s.Name, s.Parameters)
		}
	}
	all := &Config{Languages: &Languages{Servers: []*lsp.Server{{Languages: map[string]string{".go": "go"}}}}, Shells: NewShells(), AutoMemory: &memory.Notes{}, Messenger: struct{ Messenger }{}, Spawner: noSpawner{}, Ask: noAsk, Worktrees: struct{ Worktrees }{},
		Session: &core.Session{}, Task: &core.Task{},
		MCP:    []*mcp.Live{{Name: "docs", Resources: []mcp.Resource{{URI: "doc://a"}}}},
		Skills: []skills.Skill{{Name: "s", Description: "d", ModelInvocable: true}}}
	all.Execution.Mode = "guided"
	check(all, false)
	check(all, true)
	all.Team, all.Remind = &Team{}, func(context.Context, *Reminder) (map[string]any, error) { return nil, nil }
	check(all, false)
	for name := range builtinNames {
		if !seen[name] && !slices.Contains([]string{structuredToolName, mcpToolName}, name) { // the caller's schema; a fixed object
			t.Errorf("the schema of %s was not looked at", name)
		}
	}
}

type noSpawner struct{ SessionSpawner }

func (noSpawner) Hosts(context.Context, bool) []HostInfo { return nil }

func noAsk(context.Context, []core.Question) (map[string]string, error) { return nil, nil }

func completeSchema(t *testing.T, at string, s map[string]any) {
	t.Helper()
	switch s["type"] {
	case nil:
		if s["anyOf"] == nil && s["oneOf"] == nil && s["enum"] == nil {
			t.Errorf("%s has no type", at)
		}
	case "array":
		items, ok := s["items"].(map[string]any)
		if !ok {
			t.Errorf("%s is an array without items", at)
			return
		}
		completeSchema(t, at+"[]", items)
	case "object":
		props, ok := s["properties"].(map[string]any)
		if !ok {
			if s["additionalProperties"] == nil {
				t.Errorf("%s is an object without properties", at)
			}
			return
		}
		for k, v := range props {
			p, ok := v.(map[string]any)
			if !ok {
				t.Errorf("%s.%s is %T", at, k, v)
				continue
			}
			completeSchema(t, at+"."+k, p)
		}
	}
}
