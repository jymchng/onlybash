package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// answering is a person who gives one answer after the other, by the start of
// its label, and what was offered each time.
func answering(answers ...string) (ask func(context.Context, []core.Question) (map[string]string, error), offered *[][]string) {
	offered = &[][]string{}
	return func(_ context.Context, qs []core.Question) (map[string]string, error) {
		var labels []string
		for _, o := range qs[0].Options {
			labels = append(labels, o.Label+"|"+o.Description)
		}
		answer := "No"
		if n := len(*offered); n < len(answers) {
			answer = answers[n]
		}
		*offered = append(*offered, labels)
		for _, o := range qs[0].Options {
			if strings.HasPrefix(o.Label, answer) {
				answer = o.Label
				break
			}
		}
		return map[string]string{qs[0].Question: answer}, nil
	}, offered
}

const again = "Yes, and don't ask again"

// An earlier "don't ask again" for a program that runs any code counts in plan
// mode as little as a saved rule for it.
func TestPlanModeAsksAgainAboutAnyCode(t *testing.T) {
	modes := runtime.NewModes()
	run := func(mode core.PermissionMode, ask func(context.Context, []core.Question) (map[string]string, error), commands ...string) *testRun {
		_, tr := blockRun(t, modes, func(c *runtime.Config) {
			c.Execution.PermissionMode, c.NoAutoInPlan, c.Ask = mode, true, ask
		}, commands...)
		return tr
	}
	for _, c := range []struct{ first, then string }{
		{"python3 a.py", "python3 b.py"},
		{"npm run lint", "npm run fix"},
		{"make check", "make fmt"},
		{"go run ./a", "go run ./b"},
	} {
		ask, offered := answering(again)
		if tr := run(core.PermManual, ask, c.first, c.then); !ranCommand(tr, c.first) {
			t.Fatalf("%s did not run", c.first)
		} else if len(*offered) != 1 && c.first != "make check" {
			t.Errorf("manual mode asked %d times about %s", len(*offered), c.then)
		}
		ask, offered = answering("No")
		if tr := run(core.PermPlan, ask, c.then); ranCommand(tr, c.then) || len(*offered) != 1 {
			t.Errorf("%s ran in plan mode after an answer about %s: asked %d times", c.then, c.first, len(*offered))
		} else if len((*offered)[0]) > 1 && !strings.Contains((*offered)[0][1], "exactly this command") {
			t.Errorf("%s: plan mode offers what does not count: %q", c.then, (*offered)[0])
		}
	}
	// An answer about one command line, or about a program that does one thing.
	ask, offered := answering(again)
	if tr := run(core.PermPlan, ask, "python3 c.py", "python3 c.py"); !ranCommand(tr, "python3 c.py") || len(*offered) != 1 {
		t.Errorf("asked %d times: %q", len(*offered), *offered)
	}
	ask, offered = answering(again)
	if tr := run(core.PermPlan, ask, "go test ./x", "go test ./y"); !ranCommand(tr, "go test ./y") || len(*offered) != 1 {
		t.Errorf("asked %d times about go test: %q", len(*offered), *offered)
	}
}

// What plan mode offers to save is a rule that counts there.
func TestPlanModeSavesARuleThatCounts(t *testing.T) {
	for _, cmd := range []string{"npm run lint", "python3 a.py"} {
		ask, offered := answering("No")
		blockRun(t, runtime.NewModes(), func(c *runtime.Config) {
			c.Execution.PermissionMode, c.NoAutoInPlan, c.Ask = core.PermPlan, true, ask
			c.Rules, c.RuleStore = &runtime.PermissionRules{}, savedIn("/p/.onlybash/settings.local.json")
		}, cmd)
		if len(*offered) != 1 || !strings.Contains(strings.Join((*offered)[0], "\n"), "saves Bash("+cmd+") in") {
			t.Errorf("%s: %q", cmd, *offered)
		}
	}
}
