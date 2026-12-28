package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// planning is judgedRun in plan mode with a person who answers.
func planning(t *testing.T, reply, answer string, set func(*runtime.Config), commands ...string) (out []string, tr *testRun, judge, asked int, last *judging) {
	t.Helper()
	results, tr, j := judgedRun(t, reply, func(c *runtime.Config) {
		c.Execution.PermissionMode = core.PermPlan
		c.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked++
			return map[string]string{qs[0].Question: answer}, nil
		}
		if set != nil {
			set(c)
		}
	}, commands...)
	return results, tr, len(j.seen), asked, j
}

// Card #487: what is not known to only read is judged in plan mode; what is
// known to change files is refused without a request.
func TestPlanModeJudgesACommand(t *testing.T) {
	out, tr, judge, asked, j := planning(t, judgeAllow, "No", nil, "go test ./...")
	if !ranCommand(tr, "go test ./...") || judge != 1 || asked != 0 {
		t.Fatalf("judged %d, asked %d: %s", judge, asked, out)
	}
	if !strings.Contains(j.seen[0].System, "Plan mode is on") {
		t.Fatal("the judge is not told of the plan")
	}
	out, tr, _, _, _ = planning(t, `{"decision":"block","rule":"Plan Mode","reason":"It formats files."}`, "No", nil, "make tidy")
	if ranCommand(tr, "make tidy") || !strings.Contains(out[0], "It formats files.") {
		t.Fatalf("%s", out)
	}
	if b := tr.cfg.Modes.AutoBlocks("ses_b"); len(b) != 1 || !b[0].Approvable {
		t.Fatalf("nothing to allow: %+v", b)
	}
	for _, cmd := range []string{"echo x > main.go", "sed -i s/a/b/ main.go", "git commit -m x", "rm main.go", "go test ./... && git commit -am x",
		"go test ./... | tee out.txt", "bash -c 'rm main.go'"} {
		out, tr, judge, asked, _ := planning(t, judgeAllow, "Yes", nil, cmd)
		if ranCommand(tr, cmd) || judge+asked != 0 || !strings.Contains(out[0], "Plan mode is on") {
			t.Errorf("%s: judged %d, asked %d: %s", cmd, judge, asked, out)
		}
	}
	if _, tr, judge, asked, _ := planning(t, judgeAllow, "No", nil, "ls"); !ranCommand(tr, "ls") || judge+asked != 0 {
		t.Error("ls was judged")
	}
}

func TestPlanModeAsksWithoutTheJudge(t *testing.T) {
	const cmd = "go test ./..."
	allow := func(rules ...string) func(*runtime.Config) {
		return func(c *runtime.Config) {
			c.NoAutoInPlan, c.Rules = true, &runtime.PermissionRules{Allow: rules}
		}
	}
	for name, c := range map[string]struct {
		set          func(*runtime.Config)
		answer, cmd  string
		ran          bool
		judge, asked int
	}{
		"the setting is off, yes":    {func(c *runtime.Config) { c.NoAutoInPlan = true }, "Yes", cmd, true, 0, 1},
		"the setting is off, no":     {func(c *runtime.Config) { c.NoAutoInPlan = true }, "No", cmd, false, 0, 1},
		"auto mode is off":           {func(c *runtime.Config) { c.NoAuto = true }, "Yes", cmd, true, 0, 1},
		"every action needs a yes":   {func(c *runtime.Config) { c.Execution.ApprovalPolicy = core.ApprovalAlways }, "No", cmd, false, 0, 1},
		"a rule":                     {allow("Bash(go test *)"), "No", cmd, true, 0, 0},
		"a rule for any code":        {allow("Bash(python *)"), "No", "python x.py", false, 0, 1},
		"a rule for an edit":         {allow("Bash(touch *)"), "Yes", "touch a", false, 0, 0},
		"nobody to ask":              {func(c *runtime.Config) { c.Ask = nil }, "", cmd, false, 0, 0},
		"in the background":          {func(c *runtime.Config) { c.Task.Metadata = map[string]string{runtime.UnattendedKey: "true"} }, "Yes", cmd, false, 0, 0},
		"an agent made to only read": {func(c *runtime.Config) { c.OnlyReads = true }, "Yes", cmd, false, 0, 0},
		"a phase that only reads":    {func(c *runtime.Config) { c.Execution.PermissionMode, c.ModeCeiling = core.PermAuto, core.PermPlan }, "Yes", cmd, false, 0, 0},
		"dontAsk before":             {func(c *runtime.Config) { _ = c.Modes.Set("ses_b", core.PermDontAsk) }, "Yes", cmd, false, 0, 0},
		"dontAsk before, in the terminal": {func(c *runtime.Config) {
			c.Task.Metadata = map[string]string{runtime.DontAskPlanKey: "true"}
		}, "Yes", cmd, false, 0, 0},
		"dontAsk before, a rule": {func(c *runtime.Config) { _ = c.Modes.Set("ses_b", core.PermDontAsk); allow("Bash(go test *)")(c) }, "Yes", cmd, true, 0, 0},
		"a subagent of a planner": {func(c *runtime.Config) {
			c.Task.ParentTaskID, c.Judge.Conversation = "tsk_p", "ses_p"
			_ = c.Modes.Set("ses_p", core.PermPlan)
		}, "No", cmd, true, 1, 0},
		"a subagent of a conversation started in plan mode": {func(c *runtime.Config) {
			c.Task.ParentTaskID, c.Judge.Conversation, c.ConversationPlans = "tsk_p", "ses_p", func() bool { return true }
		}, "No", cmd, true, 1, 0},
		"a subagent of one that left plan mode": {func(c *runtime.Config) {
			c.Task.ParentTaskID, c.Judge.Conversation, c.ConversationPlans = "tsk_p", "ses_p", func() bool { return true }
			_ = c.Modes.Set("ses_p", core.PermAuto)
		}, "Yes", cmd, false, 0, 0},
		"a subagent, nobody is planning": {func(c *runtime.Config) {
			c.Task.ParentTaskID, c.Judge.Conversation = "tsk_p", "ses_p"
			_ = c.Modes.Set("ses_p", core.PermAuto)
		}, "Yes", cmd, false, 0, 0},
	} {
		out, tr, judge, asked, _ := planning(t, judgeAllow, c.answer, c.set, c.cmd)
		if ranCommand(tr, c.cmd) != c.ran || judge != c.judge || asked != c.asked {
			t.Errorf("%s: ran %v, judged %d, asked %d: %s", name, ranCommand(tr, c.cmd), judge, asked, out)
		}
	}
}
