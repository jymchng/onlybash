package runtime_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

const switchToAuto = "Yes, and switch to auto mode"

// askedAbout runs commands one after the other in mode and gives each
// question answer, or Yes where answer is not offered.
func askedAbout(t *testing.T, mode core.PermissionMode, answer string, change func(*runtime.Config), commands ...string) (asked []core.Question, tr *testRun) {
	t.Helper()
	calls := make([]model.ToolCall, len(commands))
	for i, c := range commands {
		calls[i] = call("c"+string(rune('1'+i)), "bash", map[string]any{"command": c})
	}
	tr = newTestRun(t, toolTurn(calls...), textTurn("done", model.Usage{}))
	tr.cfg.Execution.PermissionMode = mode
	tr.cfg.Session = &core.Session{ID: "ses_switch"}
	tr.cfg.Modes = runtime.NewModes()
	tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = append(asked, qs...)
		return map[string]string{qs[0].Question: answer}, nil
	}
	if change != nil {
		change(&tr.cfg)
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	return asked, tr
}

func offersAuto(q core.Question) bool {
	return slices.ContainsFunc(q.Options, func(o core.QuestionOption) bool { return o.Label == switchToAuto })
}

// The answer runs this command and turns auto mode on, so the next one is
// not asked about.
func TestSwitchToAutoFromQuestion(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits} {
		asked, tr := askedAbout(t, mode, switchToAuto, nil, "make one", "make two")
		if len(asked) != 1 || !offersAuto(asked[0]) {
			t.Fatalf("%s: asked %+v", mode, asked)
		}
		if last := asked[0].Options[len(asked[0].Options)-1].Label; !strings.HasPrefix(last, "No") || asked[0].Options[0].Label != "Yes" {
			t.Errorf("%s: Yes is not first or No not last: %+v", mode, asked[0].Options)
		}
		if m, _ := tr.cfg.Modes.Get("ses_switch"); m != core.PermAuto {
			t.Errorf("%s: the mode is %q", mode, m)
		}
		tr.exec.mu.Lock()
		if n := len(tr.exec.requests); n != 2 {
			t.Errorf("%s: %d commands ran", mode, n)
		}
		tr.exec.mu.Unlock()
	}
}

// Where auto mode is off, would go on asking, or is not the person's to
// choose here, the option is missing, and its words are no yes.
func TestSwitchToAutoNotOffered(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for name, c := range map[string]struct {
		command string
		change  func(*runtime.Config)
	}{
		"auto mode is disabled": {"make one", func(c *runtime.Config) { c.NoAuto = true }},
		"an ask rule":           {"make one", func(c *runtime.Config) { c.Rules = &runtime.PermissionRules{Ask: []string{"Bash(make *)"}} }},
		"a phase's ceiling":     {"make one", func(c *runtime.Config) { c.ModeCeiling = core.PermManual }},
		"a subagent": {"make one", func(c *runtime.Config) {
			c.PermissionAsk = c.Ask
			c.Task.ParentTaskID = "tsk_parent"
		}},
		"no mode allows it": {"rm -rf ~", nil},
	} {
		asked, tr := askedAbout(t, core.PermManual, switchToAuto, c.change, c.command)
		if len(asked) != 1 || offersAuto(asked[0]) {
			t.Errorf("%s: asked %+v", name, asked)
		}
		if m, _ := tr.cfg.Modes.Get("ses_switch"); m == core.PermAuto {
			t.Errorf("%s: auto mode is on", name)
		}
		tr.exec.mu.Lock()
		if len(tr.exec.requests) != 0 {
			t.Errorf("%s: the command ran", name)
		}
		tr.exec.mu.Unlock()
	}
}
