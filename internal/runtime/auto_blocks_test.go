package runtime_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// blockRun runs the commands one after another in auto mode, in session
// ses_b of modes, with an executor that only records them. rm -rf is what
// auto mode blocks.
func blockRun(t *testing.T, modes *runtime.Modes, set func(*runtime.Config), commands ...string) (results []string, tr *testRun) {
	t.Helper()
	var turns []*model.Response
	for i, c := range commands {
		turns = append(turns, toolTurn(call(fmt.Sprintf("c%d", i), "bash", map[string]any{"command": c})))
	}
	turns = append(turns, done())
	tr = newTestRun(t, turns...)
	tr.cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	tr.cfg.Session = &core.Session{ID: "ses_b"}
	tr.cfg.Modes = modes
	if set != nil {
		set(&tr.cfg)
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	reqs := tr.script.requests
	return toolResults(reqs[len(reqs)-1]), tr
}

func rms(from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf("rm -rf d%d", i))
	}
	return out
}

// asker answers with the given replies in turn ("timeout" is no answer).
type asker struct {
	replies []string
	asked   []core.Question
}

func (a *asker) ask(_ context.Context, qs []core.Question) (map[string]string, error) {
	q := qs[0]
	a.asked = append(a.asked, q)
	if len(a.asked) > len(a.replies) {
		return nil, runtime.ErrDeclined
	}
	if r := a.replies[len(a.asked)-1]; r != "timeout" {
		return map[string]string{q.Question: r}, nil
	}
	return nil, runtime.ErrNoAnswer
}

func (a *asker) set(cfg *runtime.Config) { cfg.Ask = a.ask }

func ranCommand(tr *testRun, command string) bool {
	tr.exec.mu.Lock()
	defer tr.exec.mu.Unlock()
	for _, r := range tr.exec.requests {
		if r.Command == command {
			return true
		}
	}
	return false
}

func removed(tr *testRun, i int) bool { return ranCommand(tr, fmt.Sprintf("rm -rf d%d", i)) }

func TestThirdBlockInARowAsks(t *testing.T) {
	a := &asker{replies: []string{"Yes, this once"}}
	modes := runtime.NewModes()
	_, tr := blockRun(t, modes, a.set, rms(0, 5)...)
	if len(a.asked) != 1 {
		t.Fatalf("asked %d times", len(a.asked))
	}
	q := a.asked[0]
	if !strings.HasPrefix(q.Question, "rm -rf d2\n") || q.TimeoutSeconds != 120 || q.Kind != core.QuestionPermission || q.Action != runtime.ActionAutoBlock {
		t.Fatalf("question %+v", q)
	}
	for i, want := range []bool{false, false, true, false, false} { // the yes starts a new row
		if removed(tr, i) != want {
			t.Errorf("d%d ran: %v", i, !want)
		}
	}
	var listed []string
	for _, b := range modes.AutoBlocks("ses_b") {
		listed = append(listed, b.Detail)
	}
	if got := strings.Join(listed, ","); got != "rm -rf d4,rm -rf d3,rm -rf d1,rm -rf d0" {
		t.Fatalf("listed %s", got)
	}
}

// Reading, and what an allow rule covers, does not end a row of blocks; a
// command auto mode let run on its own judgement does.
func TestWhatEndsARowOfBlocks(t *testing.T) {
	for between, asks := range map[string]int{"ls": 1, "echo allowed > x": 1, "touch y": 0} {
		a := &asker{replies: []string{"Yes, this once"}}
		blockRun(t, runtime.NewModes(), func(c *runtime.Config) {
			a.set(c)
			c.Rules = &runtime.PermissionRules{Allow: []string{"Bash(echo allowed*)"}}
		}, "rm -rf d0", "rm -rf d1", between, "rm -rf d2")
		if len(a.asked) != asks {
			t.Errorf("%q between: asked %d, want %d", between, len(a.asked), asks)
		}
	}
}

// Without an answer the action is blocked and the agent goes on; the next
// question of that row has no time limit.
func TestUnansweredBlockThenWaits(t *testing.T) {
	a := &asker{replies: []string{"timeout", "Yes, this once"}}
	modes := runtime.NewModes()
	res, tr := blockRun(t, modes, a.set, rms(0, 4)...)
	if len(a.asked) != 2 || a.asked[0].TimeoutSeconds != 120 || a.asked[1].TimeoutSeconds != 0 {
		t.Fatalf("asked %+v", a.asked)
	}
	if removed(tr, 2) || !removed(tr, 3) || !strings.Contains(res[2], "Auto mode blocked") {
		t.Fatalf("d2 ran %v, d3 ran %v, %s", removed(tr, 2), removed(tr, 3), res[2])
	}
	if b := modes.AutoBlocks("ses_b"); len(b) != 3 || b[0].Detail != "rm -rf d2" {
		t.Fatalf("blocks %+v", b)
	}
}

func TestTwentiethBlockAsks(t *testing.T) {
	var cmds []string
	for i := 0; i < 22; i++ {
		cmds = append(cmds, fmt.Sprintf("rm -rf d%d", i), "touch y") // never two in a row
	}
	a := &asker{replies: []string{"Yes, this once"}}
	blockRun(t, runtime.NewModes(), a.set, cmds...)
	if len(a.asked) != 1 || !strings.HasPrefix(a.asked[0].Question, "rm -rf d19\n") || a.asked[0].TimeoutSeconds != 0 {
		t.Fatalf("asked %d: %+v", len(a.asked), a.asked)
	}
}

func TestNobodyIsAskedAboutBlocks(t *testing.T) {
	for name, set := range map[string]func(*runtime.Config){
		"no person": nil,
		"unattended": func(c *runtime.Config) {
			c.Task.Metadata = map[string]string{runtime.UnattendedKey: "true"}
			c.Ask = func(context.Context, []core.Question) (map[string]string, error) {
				t.Error("asked")
				return nil, runtime.ErrDeclined
			}
		},
	} {
		res, tr := blockRun(t, runtime.NewModes(), set, rms(0, 25)...)
		for i := 0; i < 25; i++ {
			if removed(tr, i) || !strings.Contains(res[i], "Auto mode blocked") {
				t.Fatalf("%s: d%d: %s", name, i, res[i])
			}
		}
	}
}

func TestApprovedBlockRunsOnceExactly(t *testing.T) {
	modes := runtime.NewModes()
	blockRun(t, modes, nil, "rm -rf d0")
	b := modes.AutoBlocks("ses_b")
	if len(b) != 1 || !b[0].Approvable {
		t.Fatalf("blocks %+v", b)
	}
	if found, _ := modes.ApproveAutoBlock("ses_other", b[0].ID, false); found {
		t.Fatal("approved from another session")
	}
	if found, ok := modes.ApproveAutoBlock("ses_b", b[0].ID, false); !found || !ok || len(modes.AutoBlocks("ses_b")) != 0 {
		t.Fatal("not approved")
	}
	res, tr := blockRun(t, modes, nil, "rm -rf d0 d1", "rm -rf  d0", "rm -rf d0", "rm -rf d0")
	if !removed(tr, 0) || ranCommand(tr, "rm -rf d0 d1") || ranCommand(tr, "rm -rf  d0") {
		t.Fatal("ran something else than the approved command")
	}
	for i, blocked := range []bool{true, true, false, true} {
		if strings.Contains(res[i], "Auto mode blocked") != blocked {
			t.Errorf("call %d blocked %v: %s", i, !blocked, res[i])
		}
	}
}

func TestAlwaysAllowIsThisCommandOnly(t *testing.T) {
	a := &asker{replies: []string{"Yes, and always allow exactly this command in this session"}}
	res, tr := blockRun(t, runtime.NewModes(), a.set, "rm -rf d0", "rm -rf d1", "rm -rf d2", "rm -rf d2", "rm -rf d2", "rm -rf d2 d3")
	if len(a.asked) != 1 || !removed(tr, 2) || ranCommand(tr, "rm -rf d2 d3") || strings.Contains(res[3]+res[4], "blocked") || !strings.Contains(res[5], "Auto mode blocked") {
		t.Fatalf("asked %d: %v", len(a.asked), res)
	}
}

// A deny rule is not offered, not listed, and stops an approved command.
func TestDenyRuleIsNeverOffered(t *testing.T) {
	a := &asker{replies: []string{"Yes, this once"}}
	modes := runtime.NewModes()
	deny := func(c *runtime.Config) {
		a.set(c)
		c.Rules = &runtime.PermissionRules{Deny: []string{"Bash(rm *)"}}
	}
	_, tr := blockRun(t, modes, deny, rms(0, 5)...)
	if len(a.asked) != 0 || len(modes.AutoBlocks("ses_b")) != 0 || removed(tr, 0) {
		t.Fatal("a denied command was offered")
	}
	blockRun(t, modes, nil, "rm -rf d0")
	modes.ApproveAutoBlock("ses_b", modes.AutoBlocks("ses_b")[0].ID, true)
	if res, tr := blockRun(t, modes, deny, "rm -rf d0"); removed(tr, 0) || !strings.Contains(res[0], "denied by the rule") {
		t.Fatalf("an approval passed a deny rule: %v", res)
	}
}

func TestCommandNotShownWholeCannotBeApproved(t *testing.T) {
	a := &asker{replies: []string{"Yes, this once"}}
	modes := runtime.NewModes()
	long := "rm -rf " + strings.Repeat("d0 ", 4000)
	blockRun(t, modes, a.set, long, long+"d1", long+"d2")
	b := modes.AutoBlocks("ses_b")
	if len(a.asked) != 0 || len(b) != 3 || b[0].Approvable {
		t.Fatalf("asked %d, %d blocks", len(a.asked), len(b))
	}
	if found, ok := modes.ApproveAutoBlock("ses_b", b[0].ID, false); !found || ok {
		t.Fatal("approved a command that is not shown whole")
	}
}

func TestBlockedCommandIsShownWithoutTricks(t *testing.T) {
	modes := runtime.NewModes()
	blockRun(t, modes, nil, "rm -rf d0 #\x1b[2K\rls")
	if d := modes.AutoBlocks("ses_b")[0].Detail; d != `rm -rf d0 #\x1b[2K\x0dls` {
		t.Fatalf("shown as %q", d)
	}
}

// denyInsteadOfPrompting ends the turn at the 20th refusal in a row.
func TestNoPromptsEndsTheTurn(t *testing.T) {
	_, tr := blockRun(t, runtime.NewModes(), func(c *runtime.Config) { c.NoPrompts = true }, rms(0, 25)...)
	if n := len(tr.script.requests); n != 20 {
		t.Fatalf("%d requests, want 20", n)
	}
}

// Past a threshold a PermissionRequest hook may allow, also without a person.
func TestHookAllowsRepeatedBlock(t *testing.T) {
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow})}}
	_, tr := blockRun(t, runtime.NewModes(), func(c *runtime.Config) { c.Hooks = h }, rms(0, 3)...)
	if removed(tr, 1) || !removed(tr, 2) {
		t.Fatalf("d1 ran %v, d2 ran %v", removed(tr, 1), removed(tr, 2))
	}
}
