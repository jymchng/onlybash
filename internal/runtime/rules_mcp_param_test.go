package runtime_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

const (
	paramRule = "mcp__gh__create(repo:acme*)"
	againMCP  = "Yes, and don't ask again for mcp__gh__create this session"
)

// An ask rule for one parameter asks about each call it names, whatever was
// answered about the tool before, and about no other call.
func TestAskRuleForAParameter(t *testing.T) {
	for name, c := range map[string]struct {
		mode     core.PermissionMode
		onDemand bool
		replies  []string
		asked    int
	}{
		"manual":           {core.PermManual, false, []string{againMCP, "Yes", "Yes"}, 3},
		"on demand":        {core.PermManual, true, []string{againMCP, "Yes", "Yes"}, 3},
		"in bypass":        {core.PermBypass, false, []string{"Yes", "Yes"}, 2},
		"on demand bypass": {core.PermBypass, true, []string{"Yes", "Yes"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			srv := &mcpServer{}
			a := &asker{replies: c.replies}
			made := func(id, repo string) (string, string, map[string]any) {
				args := map[string]any{"title": "t", "repo": repo}
				if c.onDemand {
					return id, "mcp", map[string]any{"server": "gh", "tool": "create", "arguments": args}
				}
				return id, "mcp__gh__create", args
			}
			schema := strings.Replace(issueSchema, `"n":`, `"repo":{"type":"string"},"n":`, 1)
			_, got := mcpRun(t, []runtime.ExternalTool{srv.tool("gh", "create", "Create", c.onDemand, schema)}, func(tr *testRun) {
				tr.cfg.Execution.PermissionMode = c.mode
				tr.cfg.Modes = runtime.NewModes()
				tr.cfg.Rules = &runtime.PermissionRules{Ask: []string{paramRule}}
				a.set(&tr.cfg)
			}, call(made("c1", "mine")), call(made("c2", "acme-one")), call(made("c3", "mine")), call(made("c4", "ACME-two")))
			if len(a.asked) != c.asked || len(srv.calls) != 4 {
				t.Fatalf("%d questions, calls %q, results %q", len(a.asked), srv.calls, got)
			}
			for _, q := range a.asked[len(a.asked)-2:] {
				if !strings.Contains(strings.ToLower(q.Question), "acme") || slices.ContainsFunc(q.Options, func(o core.QuestionOption) bool { return o.Label == againMCP }) {
					t.Errorf("asked %q with %+v", q.Question, q.Options)
				}
			}
		})
	}
}

// A deny rule for one parameter refuses those calls only, in every mode.
func TestDenyRuleForAParameter(t *testing.T) {
	srv := &mcpServer{}
	_, got := mcpRun(t, []runtime.ExternalTool{srv.tool("gh", "create", "Create", false, "")}, func(tr *testRun) {
		tr.cfg.Execution.PermissionMode = core.PermBypass
		tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{paramRule}}
	}, call("c1", "mcp__gh__create", map[string]any{"repo": "mine"}), call("c2", "mcp__gh__create", map[string]any{"Repo": "Acme-x"}))
	if len(srv.calls) != 1 || len(got) != 2 || !strings.Contains(got[1], "has been denied by the rule") {
		t.Fatalf("calls %q, results %q", srv.calls, got)
	}
}
