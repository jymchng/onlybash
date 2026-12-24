package runtime_test

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #413: an ask rule asks in bypass mode too, as in Claude Code. Where
// nobody can answer, the call is refused with the rule. Deny goes before, and
// what no ask rule names runs as ever.
func TestAskRuleInBypass(t *testing.T) {
	const rule = "Bash(touch *)"
	for name, c := range map[string]struct {
		cmd    string
		rule   string                   // rule, if not another
		more   *runtime.PermissionRules // with these
		hook   hooks.Decision
		set    func(*runtime.Config)
		answer string // "": nobody can be asked
		asked  int
		ran    int
		says   string
	}{
		"yes":                          {cmd: "touch b.txt", answer: "Yes", asked: 1, ran: 1},
		"no":                           {cmd: "touch b.txt", answer: "No", asked: 1},
		"compound":                     {cmd: "cd . && touch b.txt", answer: "Yes", asked: 1, ran: 1},
		"substitution":                 {cmd: `echo "$(touch b.txt)"`, answer: "Yes", asked: 1, ran: 1},
		"nobody":                       {cmd: "touch b.txt", says: `The rule \"` + rule + `\" in the settings asks`},
		"an allow rule is no answer":   {cmd: "touch b.txt", more: &runtime.PermissionRules{Allow: []string{"Bash"}}, says: rule},
		"nor is a hook's allow":        {cmd: "touch b.txt", hook: hooks.Allow, says: rule},
		"deny goes before":             {cmd: "touch b.txt", more: &runtime.PermissionRules{Deny: []string{"Bash(touch b*)"}}, answer: "Yes", says: "denied by the rule"},
		"another command":              {cmd: "mkdir d", ran: 1},
		"every command":                {cmd: "ls", rule: "Bash", says: `The rule \"Bash\"`},
		"a hook's ask stays as it was": {cmd: "touch b.txt", rule: "Bash(mkdir *)", hook: hooks.Ask, ran: 1},
		"dangerous removals unasked": {cmd: "touch b.txt", says: rule, set: func(cfg *runtime.Config) {
			cfg.Task.Metadata = map[string]string{runtime.SkipCriticalRmKey: "true"}
		}},
		"a file that a command reads": {cmd: "cd . && cat .env", rule: "Read(./.env)", says: "Read(./.env)"},
		"refuse instead of asking":    {cmd: "touch b.txt", says: rule, set: func(cfg *runtime.Config) { cfg.NoPrompts = true }},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{Decision: c.hook})}}
			res, tr := bashRun(t, c.cmd, h, func(cfg *runtime.Config) {
				cfg.Execution.PermissionMode, cfg.Rules = core.PermBypass, c.more
				if cfg.Rules == nil {
					cfg.Rules = &runtime.PermissionRules{}
				}
				cfg.Rules.Ask = []string{cmp.Or(c.rule, rule)}
				if c.answer != "" {
					cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
						asked++
						return map[string]string{qs[0].Question: c.answer}, nil
					}
				}
				if c.set != nil {
					c.set(cfg)
				}
			})
			if ran(tr) != c.ran || asked != c.asked || !strings.Contains(res, c.says) {
				t.Errorf("ran %d, asked %d: %s", ran(tr), asked, res)
			}
		})
	}
}

// "Don't ask again" counts in bypass mode for what it names. A file that is
// read and a parameter of a call are asked about too.
func TestAskRuleInBypassAnswersAndReads(t *testing.T) {
	asked := 0
	tr := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "cat a"})),
		toolTurn(call("c2", "bash", map[string]any{"command": "cat b | sort"})),
		toolTurn(call("c3", "read", map[string]any{"path": "x.txt"})),
		toolTurn(call("c4", "bash", map[string]any{"command": "true", "timeout_seconds": 7})),
		done())
	if err := os.WriteFile(filepath.Join(tr.cfg.Workspace, "x.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr.cfg.Modes, tr.cfg.Execution.PermissionMode = runtime.NewModes(), core.PermBypass
	tr.cfg.Rules = &runtime.PermissionRules{Ask: []string{"Bash(cat *)", "Read(x.txt)", "Bash(timeout_seconds:7)"}}
	tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked++
		return map[string]string{qs[0].Question: qs[0].Options[1].Label}, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if ran(tr) != 3 || asked != 3 {
		t.Errorf("ran %d, asked %d", ran(tr), asked)
	}
}
