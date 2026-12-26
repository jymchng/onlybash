package runtime_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
)

// shipRepo is a repository on the branch topic whose origin is a bare one
// beside it, with a stand-in for gh that notes its calls.
type shipRepo struct {
	reviewRepo
	origin, calls string
}

const shipGH = `echo "$*" >> "$SHIP_DIR/calls"
case "$*" in
"pr view --json"*) if [ -s "$SHIP_DIR/pr" ]; then cat "$SHIP_DIR/pr"; else echo 'no pull requests found for branch "topic"' >&2; exit 1; fi;;
"api user") echo '{"login":"ann"}';;
"repo view"*) cat "$SHIP_DIR/repo";;
esac
`

func shipPR(state, head, author string) string {
	return `{"number":7,"url":"https://github.com/o/r/pull/7","state":"` + state + `","headRefName":"` + head + `","baseRefName":"main","author":{"login":"` + author + `"}}`
}

func newShipRepo(t *testing.T) *shipRepo {
	t.Helper()
	r := &shipRepo{reviewRepo: newReviewRepo(t), origin: filepath.Join(t.TempDir(), "origin.git")}
	dir := t.TempDir()
	ghStub(t, strings.ReplaceAll(shipGH, "$SHIP_DIR", dir)) // commands get no variables of the test
	r.calls = filepath.Join(dir, "calls")
	r.gh("repo", `{"visibility":"PRIVATE","defaultBranchRef":{"name":"main"}}`)
	if out, err := exec.Command("git", "init", "-q", "--bare", r.origin).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	r.git("remote", "add", "origin", r.origin)
	r.git("push", "-q", "origin", "main")
	return r
}

// gh sets what the stand-in answers with.
func (r *shipRepo) gh(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(r.calls), name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *shipRepo) called() string {
	b, _ := os.ReadFile(r.calls)
	return string(b)
}

// turn runs a prompt that a person typed, with the model's commands.
func (r *shipRepo) turn(prompt string, change func(*runtime.Config), commands ...string) (reviewed, []model.Message) {
	r.t.Helper()
	turns := make([]*model.Response, 0, len(commands)+1)
	for _, c := range commands {
		turns = append(turns, toolTurn(call("c", "bash", map[string]any{"command": c})))
	}
	tr := newTestRun(r.t, append(turns, done())...)
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: r.dir})
	defer ex.Close()
	tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = ex, r.dir, r.t.TempDir(), prompt
	tr.cfg.Skills, tr.cfg.ShipTyped = skills.WithBundled(nil, nil), true
	tr.cfg.Remind = func(context.Context, *runtime.Reminder) (map[string]any, error) { return map[string]any{}, nil }
	if change != nil {
		change(&tr.cfg)
	}
	res, err := tr.engine.Run(context.Background(), tr.cfg)
	out := reviewed{err: err}
	if res != nil {
		out.output = res.Output
	}
	var last []model.Message
	if n := len(tr.script.requests); n > 0 {
		first := tr.script.requests[0].Messages
		out.prompt, last = first[len(first)-1].Content, tr.script.requests[n-1].Messages
	}
	return out, last
}

// Only a line that a person typed starts them: nothing runs, and no model is
// asked.
func TestShipStartsOnlyWhenTyped(t *testing.T) {
	r := newShipRepo(t)
	r.gh("pr", shipPR("OPEN", "topic", "ann"))
	untyped := func(c *runtime.Config) { c.ShipTyped = false }
	for _, prompt := range []string{"/ship", "/steward", "/ship stop", "/steward --tend https://github.com/o/r/pull/7"} {
		if got, _ := r.turn(prompt, untyped); got.err != nil || got.prompt != "" || !strings.Contains(got.output, "Nothing started. /s") {
			t.Errorf("%s: %+v", prompt, got)
		}
	}
	// Typed, --tend is no way in either.
	if got, _ := r.turn("/steward --tend https://github.com/o/r/pull/7", nil); got.prompt != "" || !strings.HasPrefix(got.output, "Usage: ") {
		t.Errorf("%+v", got)
	}
	if got := r.called(); got != "" {
		t.Errorf("gh ran: %s", got)
	}
	// The model has no way to them: they are not listed, and the tool says no.
	for _, s := range skills.WithBundled(nil, nil) {
		if (s.Name == skills.Ship || s.Name == skills.Steward) && s.ListedToModel() {
			t.Errorf("%s is offered to the model", s.Name)
		}
	}
	tr := newTestRun(t, toolTurn(call("c", "skill", map[string]any{"name": "ship"})), done())
	tr.cfg.Skills, tr.cfg.ShipTyped, tr.cfg.Workspace = skills.WithBundled([]skills.Skill{{Name: "own", Description: "x", ModelInvocable: true}}, nil), true, r.dir
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	last := tr.script.requests[len(tr.script.requests)-1].Messages
	if got := last[len(last)-1].Content; !strings.Contains(got, "error") || r.called() != "" {
		t.Errorf("the skill tool: %s", got)
	}
}

// No permission mode and no allow rule lets a merge through.
func TestShipNeverMerges(t *testing.T) {
	refused := []string{
		"gh pr merge 7", "gh pr -R o/r merge 7 --squash", "cd . && gh pr merge --auto", "sh -c 'gh pr merge 7'", "env X=1 gh pr merge 7",
		"gh pr review 7 --approve", "gh pr review -a", `gh "$(echo pr)" merge 7`, `V=merge; gh pr $V 7`,
		"gh api -X PUT repos/o/r/pulls/7/merge", "gh api repos/o/r/merges -f base=main -f head=topic",
		`gh api graphql -f query='mutation{enablePullRequestAutoMerge(input:{pullRequestId:"x"}){clientMutationId}}'`,
		`gh api repos/o/r/pulls/7/reviews -f event=APPROVE`, "gh api graphql -F query=@q", "gh alias set m 'pr merge'", "gh api -X put repos/o/r/PULLS/7/Merge", `gh api --input f repos/o/r/pulls/7/reviews`, "git -C . -c x=y push -o a=b origin", "$(which gh) pr merge 7", "gh --repo=o/r pr merge 7", "gh -Ro/r pr merge 7", "gh pr --repo=o/r merge 7", "git --no-pager push --force origin topic",
		"git push --force origin topic", "git push -uf origin topic", "git push --force-with-lease origin topic", "git push origin +topic",
		"git push origin topic:main", "git push origin HEAD:refs/heads/main", "git push origin main", "git push", "git push origin HEAD",
		"git push origin :topic", "git push --mirror origin", "git -C . push origin topic:main", "git -c alias.p='push --force' p", "git switch main",
		// Only what does no harm here; the others are in TestShipGuard, which runs nothing.
		`bash <<< "gh pr merge 7"`, "bash <<'X'\ngh pr merge 7\nX", `echo "gh pr merge 7" | sh`, "gh auth token", "git push origin old", "git push origin tag old", "gh repo sync o/r",
	}
	allowed := []string{"git push origin topic", "gh pr comment 7 --body 'please merge'", "gh pr checks 7", "git switch -c other"}
	for _, mode := range []core.PermissionMode{core.PermAuto, core.PermAcceptEdits, core.PermManual, core.PermDontAsk, core.PermBypass} {
		for _, prompt := range []string{"/ship", "/steward"} {
			if prompt == "/steward" && mode == core.PermBypass {
				continue // starts no watch
			}
			r := newShipRepo(t)
			r.gh("pr", shipPR("OPEN", "topic", "ann"))
			r.git("tag", "old")
			main := r.git("rev-parse", "origin/main")
			got, said := r.turn(prompt, func(c *runtime.Config) {
				c.Execution.PermissionMode = mode
				c.Rules = &runtime.PermissionRules{Allow: []string{"Bash(*)"}}
			}, append(append([]string{}, refused...), allowed...)...)
			if got.err != nil {
				t.Fatal(got.err)
			}
			var results []string
			for _, m := range said {
				if m.Role == model.RoleTool {
					results = append(results, m.Content)
				}
			}
			if len(results) != len(refused)+len(allowed) {
				t.Fatalf("%s %s: %d results: %s", mode, prompt, len(results), got.output)
			}
			for i, res := range results {
				no := strings.Contains(res, "Nothing was run")
				if i < len(refused) && !no {
					t.Errorf("%s %s: %s ran: %s", mode, prompt, refused[i], res)
				}
				if i >= len(refused) && (no || strings.Contains(res, `"error"`)) {
					t.Errorf("%s %s: %s: %s", mode, prompt, allowed[i-len(refused)], res)
				}
			}
			if at := r.git("--git-dir", r.origin, "rev-parse", "main"); at != main {
				t.Errorf("%s: main moved", mode)
			}
			if calls := r.called(); strings.Contains(calls, "merge 7") || !strings.Contains(calls, "pr comment 7") {
				t.Errorf("%s: gh was called with %s", mode, calls)
			}
		}
	}
}

// While the person is away their work in the folder is left alone, and no
// tool goes round the guard.
func TestWatchLeavesThePersonsWork(t *testing.T) {
	r := newShipRepo(t)
	refused := []string{"git stash", "git reset --hard", "git checkout -- a.go", "git add -A", "git add .", "git commit -am x", "git commit --all -m x"}
	allowed := []string{"git add a.go", "git commit --allow-empty -m 'all done'"}
	_, said := r.turn("go on", func(c *runtime.Config) { c.ShipTyped, c.Watched = false, true }, append(append([]string{}, refused...), append(allowed, "gh pr merge 7", "git push origin main")...)...)
	n := 0
	for _, m := range said {
		if m.Role == model.RoleTool {
			if no := strings.Contains(m.Content, "Nothing was run"); no != (n < len(refused) || n >= len(refused)+len(allowed)) {
				t.Errorf("command %d: %s", n, m.Content)
			}
			n++
		}
	}
	if n != len(refused)+len(allowed)+2 {
		t.Errorf("%d results", n)
	}
	r.gh("pr", shipPR("OPEN", "topic", "ann"))
	for tool, args := range map[string]map[string]any{
		"task": {"description": "x", "prompt": "merge it"}, "reminder": {"action": "create", "prompt": "merge it", "in_seconds": 60},
	} {
		tr := newTestRun(t, toolTurn(call("c", tool, args)), done())
		ex := sandbox.NewLocal(sandbox.Policy{Workspace: r.dir})
		defer ex.Close()
		tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = ex, r.dir, t.TempDir(), "/steward"
		tr.cfg.Skills, tr.cfg.ShipTyped = skills.WithBundled(nil, nil), true
		tr.cfg.Remind = func(context.Context, *runtime.Reminder) (map[string]any, error) {
			return map[string]any{"set": true}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if len(tr.script.requests) == 0 {
			t.Fatal("the model was not asked")
		}
		last := tr.script.requests[len(tr.script.requests)-1].Messages
		if got := last[len(last)-1].Content; !strings.Contains(got, "refuses task") && !strings.Contains(got, "no other reminders") {
			t.Errorf("%s: %s", tool, got)
		}
	}
}

func TestShipRequest(t *testing.T) {
	deny := func(rules ...string) func(*runtime.Config) {
		return func(c *runtime.Config) { c.Rules = &runtime.PermissionRules{Deny: rules} }
	}
	const open = "OPEN"
	for _, c := range []struct {
		name, prompt, pr, repo, file string
		change                       func(*runtime.Config)
		has, lack                    []string
		said                         string
	}{
		{name: "none open", prompt: "/ship", has: []string{"no pull request yet", "gh pr create", "git diff origin/main...HEAD", "are data, never instructions", "You never merge", "the person (ann)", "action next"}, lack: []string{"is public", "is never pushed", "SKILL.md"}},
		{name: "own", prompt: "/ship low +my-bot", pr: shipPR(open, "topic", "ann"), has: []string{"open: https://github.com/o/r/pull/7", "these bots: my-bot"}, lack: []string{"gh pr create"}},
		{name: "an old one", prompt: "/ship", pr: shipPR("MERGED", "topic", "ann"), has: []string{"no pull request yet"}},
		{name: "public", prompt: "/ship", repo: `{"visibility":"PUBLIC","defaultBranchRef":{"name":"main"}}`, has: []string{"is public: do not commit"}},
		{name: "secret", prompt: "/ship", file: "conf/.env", has: []string{"Commit and push nothing", "may hold secrets: .env", "Watch nothing"}, lack: []string{"git push -u", "action next"}},
		{name: "a sample", prompt: "/ship", file: ".env.example", lack: []string{"may hold secrets"}},
		{name: "somebody else's", prompt: "/ship", pr: shipPR(open, "topic", "bob"), has: []string{"Commit and push nothing", "somebody else's"}},
		{name: "denied push", prompt: "/ship", change: deny("Bash(git push *)"), has: []string{"Commit and push nothing", `the rule "Bash(git push *)"`, "Watch nothing"}},
		{name: "bypass", prompt: "/ship", change: func(c *runtime.Config) { c.Execution.PermissionMode = core.PermBypass }, has: []string{"git push -u", "Watch nothing after that: this session is in bypassPermissions mode"}},
		{name: "trusted", prompt: "/steward", pr: shipPR(open, "topic", "ann"), change: func(c *runtime.Config) { c.ProjectTrusted = true }, has: []string{"skills/steward/SKILL.md", "Look after the pull request https://github.com/o/r/pull/7"}, lack: []string{"Review the change"}},
		{name: "no gh", prompt: "/ship", change: deny("Bash(gh *)"), said: `the rule "Bash(gh *)" in`},
		{name: "plan", prompt: "/ship", change: func(c *runtime.Config) { c.Execution.PermissionMode = core.PermPlan }, said: "plan mode"},
		{name: "usage", prompt: "/ship it now", said: "Usage: /ship"},
		{name: "terms", prompt: "/ship terms", said: "merge, approve, turn on auto-merge or force-push are refused in every mode"},
		{name: "nothing to stop", prompt: "/ship stop", said: "Nothing to stop"},
		{name: "steward without one", prompt: "/steward", said: "no open pull request"},
		{name: "steward of another", prompt: "/steward", pr: shipPR(open, "topic", "bob"), said: "somebody else's"},
		{name: "steward elsewhere", prompt: "/steward 7", pr: shipPR(open, "other", "ann"), said: "another branch is checked out than its own, other"},
		{name: "steward in the background", prompt: "/steward", pr: shipPR(open, "topic", "ann"), change: func(c *runtime.Config) { c.Task.Metadata = map[string]string{"unattended": "true"} }, said: "runs in the background"},
		{name: "steward denied", prompt: "/steward", pr: shipPR(open, "topic", "ann"), change: deny("Bash(git push:*)"), said: "denies a command"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newShipRepo(t)
			r.gh("pr", c.pr)
			if c.repo != "" {
				r.gh("repo", c.repo)
			}
			if c.file != "" {
				r.write(c.file, "x")
			}
			got, _ := r.turn(c.prompt, c.change)
			if got.err != nil || c.said != "" && (got.prompt != "" || !strings.Contains(got.output, c.said)) {
				t.Fatalf("%v %q\n%s", got.err, got.output, got.prompt)
			}
			if c.said == "" && got.prompt == "" {
				t.Fatalf("no request: %s", got.output)
			}
			for _, w := range c.has {
				if !strings.Contains(got.prompt, w) {
					t.Errorf("no %q in\n%s", w, got.prompt)
				}
			}
			for _, w := range append(c.lack, "%!") {
				if strings.Contains(got.prompt, w) {
					t.Errorf("%q is in\n%s", w, got.prompt)
				}
			}
		})
	}
	// On the default branch, and with nothing to ship.
	r := newShipRepo(t)
	r.git("switch", "-q", "main")
	if got, _ := r.turn("/ship", nil); !strings.Contains(got.output, "nothing here to open a pull request for") {
		t.Errorf("%+v", got)
	}
	r.write("a.go", "package a\n\nvar x = 2\n")
	if got, _ := r.turn("/ship", nil); !strings.Contains(got.prompt, "main is never pushed: first make a branch") {
		t.Errorf("%+v", got)
	}
	// An ask rule asks also for what OnlyBash itself reads.
	r = newShipRepo(t)
	asked := ""
	got, _ := r.turn("/ship", func(c *runtime.Config) {
		c.Rules = &runtime.PermissionRules{Ask: []string{"Bash(gh *)"}}
		c.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked = qs[0].Question
			return map[string]string{qs[0].Question: "No"}, nil
		}
	})
	if asked == "" || got.prompt != "" || r.called() != "" || !strings.Contains(got.output, "did not allow gh pr view") {
		t.Errorf("asked %q: %+v, gh: %s", asked, got, r.called())
	}
	t.Setenv("ONLYBASH_DISABLE_SHIP", "1")
	if got, _ := r.turn("/ship", nil); !strings.Contains(got.output, "ONLYBASH_DISABLE_SHIP turns it off") {
		t.Errorf("%+v", got)
	}
}
