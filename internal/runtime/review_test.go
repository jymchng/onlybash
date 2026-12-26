package runtime_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
)

type reviewRepo struct {
	t       *testing.T
	dir     string
	choices string // Config.ReviewChoices
	typed   bool   // by a person at a terminal
}

func (r reviewRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r reviewRepo) write(name, text string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r reviewRepo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
}

// newReviewRepo has main with a.go and sub/b.go, and the branch topic, checked
// out, with one commit that changes a.go.
func newReviewRepo(t *testing.T) reviewRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := reviewRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("a.go", "package a\n")
	r.write("sub/b.go", "package b\n")
	r.commit("first")
	r.git("checkout", "-q", "-b", "topic")
	r.write("a.go", "package a\n\nvar committed = 1\n")
	r.commit("second")
	return r
}

func (r reviewRepo) executor() *sandbox.Local {
	return sandbox.NewLocal(sandbox.Policy{Workspace: r.dir})
}

type reviewed struct {
	prompt string // what the model was sent; "" when it was not asked
	output string
	err    error
	scope  map[string]any
	effort string
}

func (r reviewRepo) review(prompt string, own ...skills.Skill) reviewed {
	r.t.Helper()
	tr := newTestRun(r.t, textTurn("no problem found", model.Usage{InputTokens: 1, OutputTokens: 1}))
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: r.dir})
	defer ex.Close()
	tr.cfg.Executor, tr.cfg.Workspace, tr.cfg.StateDir = ex, r.dir, r.t.TempDir()
	tr.cfg.Skills = skills.WithBundled(own, nil)
	tr.cfg.Prompt, tr.cfg.ReviewChoices = prompt, r.choices
	if r.typed {
		tr.cfg.Task.Metadata = map[string]string{"interactive": "true"}
	}
	res, err := tr.engine.Run(context.Background(), tr.cfg)
	out := reviewed{err: err}
	if res != nil {
		out.output = res.Output
	}
	if n := len(tr.script.requests); n > 0 {
		req := tr.script.requests[0]
		out.prompt, out.effort = req.Messages[len(req.Messages)-1].Content, req.Effort
	}
	for _, ev := range tr.events {
		if ev.Type == "review.scope" {
			out.scope = ev.Data
		}
	}
	if err == nil && tr.cfg.Task.State != core.TaskCompleted {
		r.t.Errorf("%s: the task is %s", prompt, tr.cfg.Task.State)
	}
	return out
}

func TestReviewTargets(t *testing.T) {
	r := newReviewRepo(t)
	r.write("sub/b.go", "package b\n\nvar uncommitted = 1\n")
	r.write("new.go", "package a\n")
	const committed, uncommitted, untracked = "+var committed", "+var uncommitted", "- new.go"
	for _, c := range []struct {
		cmd       string
		has, lack []string
	}{
		{"/code-review", []string{committed, uncommitted, untracked, "the changes since main, uncommitted ones included", "do not change, create or delete files", "`path:line`", "do not stop at its first bug"}, []string{"Then fix"}},
		{"/review", []string{committed, uncommitted}, nil},
		{"/security-review", []string{committed, uncommitted, "security holes", "do not change"}, nil},
		{"/code-review HEAD", []string{uncommitted, untracked}, []string{committed}},
		{"/code-review topic", []string{committed, uncommitted}, nil},
		{"/code-review main..topic", []string{committed, "git show COMMIT:PATH"}, []string{uncommitted, untracked}},
		{"/security-review HEAD~1...", []string{committed}, []string{uncommitted}},
		{"/code-review HEAD~0", []string{committed}, []string{uncommitted}},
		{"/code-review HEAD~1", []string{"+package a", "+package b"}, []string{committed}},
		{"/code-review sub", []string{uncommitted}, []string{committed, untracked}},
		{"/code-review -- sub/b.go", []string{uncommitted}, []string{committed}},
		{"/code-review main...topic a.go", []string{committed}, nil},
		{"/code-review look at the locking", []string{committed, "What the person asked for: look at the locking"}, nil},
		{"/code-review high --fix", []string{committed, "Then fix the findings"}, []string{"do not change"}},
		{"/code-review main...topic --fix", []string{committed, "Then fix the findings"}, nil},
		{"/code-review --max-findings 3 high main...topic", []string{committed, "at most 3 findings"}, []string{uncommitted}},
		{"/code-review main...topic --max-findings=all --fix", []string{committed, "Report every finding", "Then fix the findings"}, nil},
		{"/code-review --max-findings default", []string{committed}, []string{"Report every", "Report at most"}},
		{"/simplify", []string{committed, uncommitted, untracked, "four subagents", "without committing"}, []string{"`path:line`", "do not change, create"}},
		{"/simplify main..topic", []string{committed, "Fix only where the files on disk"}, []string{uncommitted}},
	} {
		got := r.review(c.cmd)
		if got.err != nil {
			t.Errorf("%s: %v", c.cmd, got.err)
			continue
		}
		for _, w := range c.has {
			if !strings.Contains(got.prompt, w) {
				t.Errorf("%s: the prompt lacks %q:\n%s", c.cmd, w, got.prompt)
			}
		}
		for _, w := range c.lack {
			if strings.Contains(got.prompt, w) {
				t.Errorf("%s: the prompt has %q:\n%s", c.cmd, w, got.prompt)
			}
		}
		if got.scope == nil || got.scope["left_out"] != 0 {
			t.Errorf("%s: scope %v", c.cmd, got.scope)
		}
	}
	if e := r.review("/code-review high").effort; e != "high" {
		t.Errorf("effort %q", e)
	}
	r.git("checkout", "-q", "-f", "main")
	if got := r.review("/code-review topic"); !strings.Contains(got.prompt, committed) || strings.Contains(got.prompt, untracked) {
		t.Errorf("another branch: %v\n%s", got.err, got.prompt)
	}
}

// Without changes the model is not asked; a target that names nothing is an
// error that says what is possible.
func TestReviewWithoutAModel(t *testing.T) {
	r := newReviewRepo(t)
	bare := reviewRepo{t: t, dir: t.TempDir()}
	fresh := reviewRepo{t: t, dir: t.TempDir()}
	fresh.git("init", "-q")
	for _, c := range []struct {
		r         reviewRepo
		cmd, want string
		fails     bool
	}{
		{r, "/code-review HEAD", "No changes to review: nothing is uncommitted.", false},
		{r, "/code-review topic..topic", "No changes to review", false},
		{r, "/security-review main", "main has nothing that main does not have", false},
		{r, "/code-review sub", "No changes to review in sub since main.", false},
		{fresh, "/code-review", "No changes to review: there is no commit and no file yet.", false},
		{bare, "/code-review", "this folder is in none", true},
		{r, "/code-review nosuch", "nosuch is no branch, commit, range or path here", true},
		{r, "/code-review main..nosuch", "nosuch in main..nosuch is no branch or commit", true},
		{r, "/code-review HEAD --comment", "--comment needs a pull request", true},
		{r, "/code-review --max-findings 0", "--max-findings takes a number", true},
		{r, "/code-review topic --max-findings many", "--max-findings takes a number", true},
		{r, "/simplify --fix", "no option --fix", true},
		{r, "/simplify HEAD", "nothing is uncommitted", false},
		{r, "/code-review --fixx", "no option --fixx", true},
		{r, "/code-review ultra", "no ultra review", true},
		{r, "/security-review --fix", "no option --fix", true},
	} {
		got := c.r.review(c.cmd)
		said := got.output
		if got.err != nil {
			said = got.err.Error()
		}
		if got.prompt != "" || (got.err != nil) != c.fails || !strings.Contains(said, c.want) {
			t.Errorf("%s: asked %v, error %v, said %q; want %q", c.cmd, got.prompt != "", got.err, said, c.want)
		}
	}
	r.git("checkout", "-q", "main")
	if got := r.review("/code-review"); got.prompt != "" || !strings.Contains(got.output, "no commit that main does not have") {
		t.Errorf("clean main: %q", got.output)
	}
}

// Files that do not fit are left out whole, by name, and said to both sides.
func TestReviewCutsALargeDiffAloud(t *testing.T) {
	r := newReviewRepo(t)
	r.write("a.go", "package a\n"+strings.Repeat("var big = 1\n", 20_000))
	r.write("sub/b.go", "package b\n\nvar small = 1\n")
	got := r.review("/code-review")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if len(got.prompt) > 130_000 || strings.Contains(got.prompt, "var big") || !strings.Contains(got.prompt, "+var small") {
		t.Errorf("prompt of %d bytes", len(got.prompt))
	}
	for _, w := range []string{"The diff was cut", "- a.go (+20000 -0)", "PATH shows the part of one", "Name in your answer those you did not look at"} {
		if !strings.Contains(got.prompt, w) {
			t.Errorf("the prompt lacks %q", w)
		}
	}
	if got.scope["left_out"] != 1 || fmt.Sprint(got.scope["left_out_names"]) != "[a.go]" {
		t.Errorf("scope %v", got.scope)
	}
}

func TestOwnSkillReplacesTheReview(t *testing.T) {
	r := newReviewRepo(t)
	dir := filepath.Join(t.TempDir(), "code-review")
	reviewRepo{t: t, dir: dir}.write("SKILL.md", "---\nname: code-review\ndescription: Mine\n---\nMy own way.\n")
	own, err := skills.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.review("/code-review", *own); !strings.Contains(got.prompt, "My own way.") || strings.Contains(got.prompt, "<diff>") {
		t.Errorf("own skill: %s", got.prompt)
	}
	if got := r.review("/review", *own); !strings.Contains(got.prompt, "<diff>") {
		t.Errorf("the alias still runs the bundled one: %s", got.prompt)
	}
	list := skills.WithBundled(nil, map[string]string{"code-review": skills.ModeOff})
	for _, s := range list {
		if s.Enabled() == (s.Name == skills.CodeReview || s.Name == skills.Review) || s.ListedToModel() {
			t.Errorf("%s: enabled %v, listed %v", s.Name, s.Enabled(), s.ListedToModel())
		}
	}
}

// Programs that the repository's configuration names for diffs are not run.
func TestReviewRunsNoDiffPrograms(t *testing.T) {
	r := newReviewRepo(t)
	mark := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	r.git("config", "diff.external", "touch '"+mark+"'; true")
	r.git("config", "diff.evil.textconv", "touch '"+mark+"'; cat")
	r.git("config", "core.fsmonitor", "touch '"+mark+"'; true")
	r.write(".gitattributes", "*.go diff=evil\n")
	if got := r.review("/code-review"); got.err != nil || !strings.Contains(got.prompt, "+var committed") {
		t.Errorf("%v\n%s", got.err, got.prompt)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a program of the repository's configuration ran")
	}
}
