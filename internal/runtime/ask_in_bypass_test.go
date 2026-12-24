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
	"github.com/jymchng/onlybash/internal/model"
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

// An ask rule asks about a command that only reads too, in every mode that can
// ask. Without a rule for it such a command never asks.
func TestAskRuleForACommandThatReads(t *testing.T) {
	const again = -1 // the answer is "don't ask again"
	for name, c := range map[string]struct {
		rule  string
		cmds  []string
		asked int // with "Yes"
		once  int // with "don't ask again"
	}{
		"program":          {"Bash(cat *)", []string{"cat a", "cat b"}, 2, 1},
		"in a line":        {"Bash(cat *)", []string{"ls && cat a | sort", "cat b"}, 2, 1},
		"file":             {"Read(.env)", []string{"cat .env", "cat .env", "head .env"}, 3, 2},
		"file after cd":    {"Read(sub/.env)", []string{"cd sub && cat .env", "cd sub && cat .env"}, 2, 1},
		"program and file": {"Bash(cat *)|Read(.env)", []string{"cat a", "cat .env", "cat b"}, 3, 2},
		"every command":    {"Bash", []string{"ls", "ls -l"}, 2, 1},
		"another file":     {"Read(.env)", []string{"cat a", "ls"}, 0, 0},
		"another program":  {"Bash(git push *)", []string{"cat a"}, 0, 0},
		"beside a write":   {"Bash(cat *)", []string{"touch x && cat a", "touch x && cat a"}, 2, 1},
		"inside $()":       {"Bash(cat *)", []string{`echo "$(cat a)"`}, 1, 1},
	} {
		for _, mode := range []core.PermissionMode{core.PermAuto, core.PermManual, core.PermAcceptEdits, core.PermPlan, core.PermBypass, core.PermDontAsk} {
			if name == "beside a write" && (mode == core.PermDontAsk || mode == core.PermPlan) {
				continue
			}
			for _, option := range []int{0, again} {
				t.Run(name+" "+string(mode)+[]string{"", " always"}[-option], func(t *testing.T) {
					turns := []*model.Response{}
					for i, cmd := range c.cmds {
						turns = append(turns, toolTurn(call("c"+string(rune('1'+i)), "bash", map[string]any{"command": cmd})))
					}
					tr := newTestRun(t, append(turns, done())...)
					tr.cfg.Modes, tr.cfg.Execution.PermissionMode = runtime.NewModes(), mode
					tr.cfg.Rules = &runtime.PermissionRules{Allow: []string{"Bash"}, Ask: strings.Split(c.rule, "|")}
					asked := 0
					tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
						asked++
						label := "Yes"
						if o := qs[0].Options; option == again && strings.Contains(o[1].Label, "don't ask again") {
							label = o[1].Label
						}
						return map[string]string{qs[0].Question: label}, nil
					}
					if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
						t.Fatal(err)
					}
					want, runs := c.asked, len(c.cmds)
					if option == again {
						want = c.once
					}
					if mode == core.PermDontAsk && c.asked > 0 {
						want, runs = 0, 0
					}
					if asked != want || ran(tr) != runs {
						t.Errorf("asked %d, ran %d; want %d and %d", asked, ran(tr), want, runs)
					}
				})
			}
		}
	}
}

// Where nobody can answer, it is refused with the rule.
func TestAskRuleForACommandThatReadsNobody(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermAuto, core.PermManual, core.PermDontAsk, core.PermBypass} {
		res, tr := bashRun(t, "cat .env", &fakeHooks{}, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules = mode, &runtime.PermissionRules{Ask: []string{"Read(.env)"}}
		})
		if ran(tr) != 0 || !strings.Contains(res, "Read(.env)") {
			t.Errorf("%s: ran %d: %s", mode, ran(tr), res)
		}
	}
}
