package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// treeHooks has a WorktreeCreate hook and nothing else.
type treeHooks struct{}

func (treeHooks) Matches(string, string, json.RawMessage) bool { return false }
func (treeHooks) Run(context.Context, hooks.Request, hooks.Emit) hooks.Outcome {
	return hooks.Outcome{}
}
func (treeHooks) Has(event string) bool { return event == hooks.WorktreeCreate }

// /batch says what is in its way before the model is asked: no text, no git,
// no commit. What is not committed is named to the model.
func TestBatchNeedsWorktrees(t *testing.T) {
	r := newReviewRepo(t)
	got := r.review("/batch rename a to b")
	if got.err != nil || !strings.Contains(got.prompt, "rename a to b") || !strings.Contains(got.prompt, "5 to 30") || strings.Contains(got.prompt, "<uncommitted>") {
		t.Errorf("a clean repository: %v\n%s", got.err, got.prompt)
	}
	r.write("new file.go", "package a\n")
	r.write("a.go", "package a\n")
	if got = r.review("/batch rename a to b"); !strings.Contains(got.prompt, "<uncommitted>\n M a.go\n?? \"new file.go\"\n</uncommitted>") {
		t.Errorf("with uncommitted files: %v\n%s", got.err, got.prompt)
	}
	empty := reviewRepo{t: t, dir: t.TempDir()}
	for _, c := range []struct {
		r    reviewRepo
		cmd  string
		want string
	}{{r, "/batch", "/batch migrate"}, {empty, "/batch x", "WorktreeCreate"}} {
		if got := c.r.review(c.cmd); got.err == nil || got.prompt != "" || !strings.Contains(got.err.Error(), c.want) {
			t.Errorf("%s in %s: %v\n%s", c.cmd, c.r.dir, got.err, got.prompt)
		}
	}
	if got := empty.ask(func(c *runtime.Config) { c.Hooks = treeHooks{} }, "/batch x", nil); got.err != nil || !strings.Contains(got.prompt, "5 to 30") {
		t.Errorf("with a hook: %v\n%s", got.err, got.prompt)
	}
	if out, err := exec.Command("git", "-C", empty.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := empty.review("/batch x"); got.err == nil || !strings.Contains(got.err.Error(), "commit") {
		t.Errorf("without a commit: %v", got.err)
	}
}

const planText = "The plan:\n\n1. a\n2. b\n3. c\n4. d\n**5. e**\n"

// saying is a turn that shows text before its calls.
func saying(text string, turn *model.Response) *model.Response {
	turn.Message.Content = text
	return turn
}

// The person is not asked to start a plan that they have not been shown.
func TestBatchShowsThePlanFirst(t *testing.T) {
	r := newReviewRepo(t)
	ask := func(id, label string) *model.Response {
		return toolTurn(call(id, "ask_user_question", map[string]any{"questions": []any{map[string]any{"question": "Go?", "header": "Plan", "multiSelect": false,
			"options": []map[string]any{{"label": label, "description": "x"}, {"label": "Cancel", "description": "x"}}}}}))
	}
	tr := newTestRun(t, saying("Five parts, in 5 files.", ask("1", "Start")), ask("2", "Which tests?"), saying(planText, ask("3", "Start")), saying("Changed.", ask("4", "Start")), done())
	ex := r.executor()
	defer ex.Close()
	tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = ex, r.dir, t.TempDir(), "/batch x"
	tr.cfg.Skills = skills.WithBundled(nil, nil)
	var asked []string
	tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = append(asked, qs[0].Options[0].Label)
		return map[string]string{"Go?": "Change the plan"}, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, ","); got != "Which tests?,Start" || !strings.Contains(newest(tr), "numbered list") {
		t.Errorf("asked %q, first result %s", got, newest(tr))
	}
}

// newest is the result of the run's first tool call.
func newest(tr *testRun) string {
	res := toolResults(tr.script.requests[1])
	return res[len(res)-1]
}

// No agent of /batch starts before the person chose Start, whatever the model
// does and the mode allows, and each one gets a worktree.
func TestBatchAsksBeforeAgents(t *testing.T) {
	r := newReviewRepo(t)
	end := make(chan struct{}) // an agent that finished would add to a run
	defer close(end)
	part := func(id string) map[string]any {
		return map[string]any{"agent_id": id, "input": "do " + id, "description": id, "isolation": "none"}
	}
	plan := func() map[string]any {
		opts := []map[string]any{{"label": "Start", "description": "x"}, {"label": "Change the plan", "description": "x"}}
		return map[string]any{"questions": []map[string]any{{"question": "Start?", "header": "Plan", "multiSelect": false, "options": opts}}}
	}
	for _, c := range []struct {
		answers []map[string]string
		want    string
	}{
		{nil, ""}, // nobody to ask, as with -p
		{[]map[string]string{{"Start?": "Change the plan"}, {"Start?": "Do not Start"}}, ""},
		{[]map[string]string{{"Start?": "Start", core.AwayAnswer: "1"}, {"Start?": "No"}}, ""},
		{[]map[string]string{{"Start?": "Change the plan"}, {"Start?": "Start"}}, "third worktree"},
	} {
		tr := newTestRun(t, toolTurn(call("1", "task", part("first"))), saying(planText, toolTurn(call("2", "ask_user_question", plan()))), toolTurn(call("3", "task", part("second"))),
			saying(planText, toolTurn(call("4", "ask_user_question", plan()))), toolTurn(call("5", "task", part("third"))), done())
		tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = r.dir, t.TempDir(), "/batch x"
		ex := r.executor()
		defer ex.Close()
		tr.cfg.Executor = ex
		tr.cfg.Skills = skills.WithBundled(nil, nil)
		tr.cfg.Execution.PermissionMode = core.PermBypass
		tr.cfg.Shells = runtime.NewShells()
		asked := 0
		if c.answers != nil {
			tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
				asked++
				return c.answers[asked-1], nil
			}
		}
		started := make(chan string, 3)
		tr.engine.SetDelegator(delegatorFunc(func(ctx context.Context, id, _ string) (string, error) {
			started <- fmt.Sprint(id, " ", runtime.DelegationOptionsFrom(ctx).Isolation)
			<-end
			return "", nil
		}))
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		var got string
		wait := 50 * time.Millisecond
		if c.want != "" {
			wait = 10 * time.Second
		}
		select {
		case got = <-started:
		case <-time.After(wait):
		}
		if got != c.want || len(started) > 0 {
			t.Errorf("%v: started %q, want %q", c.answers, got, c.want)
		}
		// In a later turn the plan still waits for its answer; Cancel ends it.
		later := newTestRun(t, toolTurn(call("6", "task", part("later"))), saying(planText, toolTurn(call("7", "ask_user_question", plan()))), done())
		later.cfg = tr.cfg
		later.cfg.Provider, later.cfg.Prompt = later.script, "I committed it, go on"
		later.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
			return map[string]string{"Start?": "Cancel"}, nil
		}
		later.engine.SetDelegator(delegatorFunc(func(context.Context, string, string) (string, error) { <-end; return "", nil }))
		if _, err := later.engine.Run(context.Background(), later.cfg); err != nil {
			t.Fatal(err)
		}
		if refused := strings.Contains(newest(later), "has not agreed to the plan"); refused != (c.want == "") {
			t.Errorf("%v, a later turn: refused %v", c.answers, refused)
		}
		last := newTestRun(t, toolTurn(call("8", "task", part("last"))), done())
		later.cfg.Provider, later.cfg.Prompt = last.script, "something else"
		last.engine.SetDelegator(delegatorFunc(func(context.Context, string, string) (string, error) { <-end; return "", nil }))
		if _, err := last.engine.Run(context.Background(), later.cfg); err != nil {
			t.Fatal(err)
		}
		if res := newest(last); !strings.Contains(res, "dispatched") {
			t.Errorf("%v, after Cancel: %s", c.answers, res)
		}
		if res := strings.Join(toolResults(tr.script.requests[1]), "\n"); !strings.Contains(res, "has not agreed to the plan") {
			t.Errorf("the refusal: %s", res)
		}
	}
}

// In auto mode the judge of an agent's start is told what Start stands for, and
// that it is no leave for what the agents do. Another answer tells it nothing.
func TestBatchStartIsKnownToTheJudge(t *testing.T) {
	r := newReviewRepo(t)
	for answer, want := range map[string]bool{"Start": true, "Change the plan": false} {
		ask := map[string]any{"question": "Start?", "header": "Plan", "multiSelect": false, "options": []map[string]any{{"label": "Start", "description": "x"}, {"label": "Cancel", "description": "x"}}}
		tr := newTestRun(t, saying(planText, toolTurn(call("1", "ask_user_question", map[string]any{"questions": []any{ask}}))), toolTurn(call("2", "bash", map[string]any{"command": "./x.sh"})), done())
		j := &judging{reply: func(context.Context, model.Request) (string, error) { return judgeBlock, nil }}
		j.Provider, tr.cfg.Provider = tr.cfg.Provider, j
		ex := r.executor()
		defer ex.Close()
		tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = ex, r.dir, t.TempDir(), "/batch x"
		tr.cfg.Skills, tr.cfg.Modes = skills.WithBundled(nil, nil), runtime.NewModes()
		tr.cfg.Execution.PermissionMode = core.PermAuto
		tr.cfg.Judge = &runtime.Judge{Conversation: "ses_test", Typed: true, Prompt: "/batch x"}
		tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
			return map[string]string{"Start?": answer}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if len(j.seen) == 0 {
			t.Fatal("the judge was not asked")
		}
		said := strings.Join(factsOf(t, j.seen[0]).Said, "\n")
		if strings.Contains(said, "one subagent in a worktree for each part") != want || strings.Contains(said, "no leave") != want {
			t.Errorf("%s: %s", answer, said)
		}
	}
}

// After the person stopped an agent no other part starts, neither in the same
// turn nor when the stop wakes the conversation, until they choose Start again
// or write what to do.
func TestBatchStoppedStaysStopped(t *testing.T) {
	r := newReviewRepo(t)
	part := func(id string) *model.Response {
		return toolTurn(call(id, "task", map[string]any{"agent_id": id, "input": "do " + id, "description": id}))
	}
	ask := func(id string) *model.Response {
		return toolTurn(call(id, "ask_user_question", map[string]any{"questions": []any{map[string]any{"question": "Start?", "header": "Plan", "multiSelect": false,
			"options": []map[string]any{{"label": "Start", "description": "x"}, {"label": "Cancel", "description": "x"}}}}}))
	}
	run := func(cfg runtime.Config, prompt string, turns ...*model.Response) (runtime.Config, string) {
		t.Helper()
		tr := newTestRun(t, append(turns, done(), done(), done())...)
		if cfg.Workspace == "" {
			cfg = tr.cfg
			ex := r.executor()
			t.Cleanup(func() { ex.Close() })
			cfg.Executor, cfg.Workspace, cfg.StateDir = ex, r.dir, t.TempDir()
			cfg.Skills, cfg.Shells = skills.WithBundled(nil, nil), runtime.NewShells()
			cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
				return map[string]string{"Start?": "Start"}, nil
			}
		}
		cfg.Provider, cfg.Prompt = tr.script, prompt
		tr.engine.SetDelegator(delegatorFunc(func(_ context.Context, id, _ string) (string, error) {
			if id == "one" {
				return "", context.Canceled // the person stopped it
			}
			select {}
		}))
		if _, err := tr.engine.Run(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		reqs := tr.script.requests
		res := toolResults(reqs[min(len(reqs)-1, len(turns))])
		return cfg, res[len(res)-1]
	}
	const stopped = "The person stopped"
	slow := toolTurn(call("s", "bash", map[string]any{"command": "sleep 1"}))
	cfg, got := run(runtime.Config{}, "/batch x", saying(planText, ask("a")), part("one"), slow, part("two"))
	if !strings.Contains(got, stopped) {
		t.Errorf("in the same turn: %s", got)
	}
	if _, got = run(cfg, core.WakeAgentInput, part("three")); !strings.Contains(got, stopped) {
		t.Errorf("when woken: %s", got)
	}
	if _, got = run(cfg, core.WakeAgentInput, ask("b"), part("four")); !strings.Contains(got, "dispatched") {
		t.Errorf("after another Start: %s", got)
	}
	cfg, got = run(runtime.Config{}, "/batch x", saying(planText, ask("a")), part("one"), slow, part("two"))
	if _, got = run(cfg, "go on with the rest", part("five")); !strings.Contains(got, "dispatched") {
		t.Errorf("after the person's word: %s", got)
	}
}
