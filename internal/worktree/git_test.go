package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func repo(t *testing.T, args ...[]string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	dir := t.TempDir()
	for _, a := range append([][]string{{"init", "-q", "-b", "main"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.test"}}, args...) {
		git(t, dir, a...)
	}
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Nothing that a repository's configuration names runs until the person
// trusts the repository.
func TestGitRunsNothingUntrusted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the programs are shell scripts")
	}
	dir := repo(t)
	mark := filepath.Join(t.TempDir(), "ran")
	touch := func(what string) string { return "touch " + mark + "-" + what + "; cat" }
	write(t, filepath.Join(dir, ".gitattributes"), "*.txt filter=a=b\n*.md filter=inc\n")
	write(t, filepath.Join(dir, "a.txt"), "a\n")
	write(t, filepath.Join(dir, "a.md"), "a\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "x")
	write(t, filepath.Join(dir, "more.config"), "[filter \"inc\"]\n\tsmudge = "+touch("included")+"\n\trequired = true\n")
	git(t, dir, "config", "include.path", filepath.Join(dir, "more.config"))
	git(t, dir, "config", "filter.a=b.smudge", touch("smudge"))
	git(t, dir, "config", "filter.a=b.clean", touch("clean"))
	git(t, dir, "config", "core.fsmonitor", "touch "+mark+"-fsmonitor; false")
	git(t, dir, "config", "core.sshCommand", "touch "+mark+"-ssh; false")
	git(t, dir, "config", "remote.origin.url", "ssh://none.invalid/x")
	hook := "#!/bin/sh\ntouch " + mark + "-hook\n"
	write(t, filepath.Join(dir, ".git", "hooks", "post-checkout"), hook)
	write(t, filepath.Join(dir, ".git", "hooks", "reference-transaction"), hook)
	ran := func() string {
		found, _ := filepath.Glob(mark + "-*")
		for i, f := range found {
			_ = os.Remove(f)
			found[i] = strings.TrimPrefix(f, mark+"-")
		}
		return strings.Join(found, " ")
	}
	ran()
	ctx := context.Background()
	tree := filepath.Join(t.TempDir(), "tree")
	if _, err := Git(ctx, dir, "worktree", "add", "-b", "one", tree, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(tree, "a.txt")); string(data) != "a\n" {
		t.Errorf("the file: %q", data)
	}
	write(t, filepath.Join(tree, "a.txt"), "b\n")
	if _, err := Git(ctx, tree, "status", "--porcelain"); err != nil {
		t.Error(err)
	}
	_, _ = Git(ctx, dir, "fetch", "origin")
	if got := ran(); got != "" {
		t.Errorf("these ran without trust: %s", got)
	}
	git(t, dir, "config", "includeIf.onbranch:x.path", "more.config")
	if _, err := Git(ctx, dir, "status"); err == nil || !strings.Contains(err.Error(), "includeIf") {
		t.Errorf("a conditional include: %v", err)
	}

	ran()
	q, err := config.AskAboutFolder(dir)
	if err != nil || q == nil {
		t.Fatal(q, err)
	}
	if err := q.Answer(true); err != nil {
		t.Fatal(err)
	}
	if _, err := Git(ctx, dir, "worktree", "add", "-b", "two", tree+"2", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if got := ran(); !strings.Contains(got, "smudge") || !strings.Contains(got, "hook") {
		t.Errorf("a trusted repository works as with git: %s", got)
	}
}

func TestCheck(t *testing.T) {
	main := repo(t, []string{"commit", "-q", "--allow-empty", "-m", "x"})
	ctx := context.Background()
	good := filepath.Join(main, ".onlybash", "worktrees", "good")
	git(t, main, "worktree", "add", "-q", "-b", "good", good)
	plain := filepath.Join(main, "plain")
	write(t, filepath.Join(plain, "x"), "")
	same := t.TempDir()
	write(t, filepath.Join(same, ".git"), "gitdir: "+filepath.Join(main, ".git")+"\n")
	broken := t.TempDir()
	write(t, filepath.Join(broken, ".git"), "gitdir: /none\n")
	apart := t.TempDir()
	redirected := t.TempDir()
	git(t, redirected, "init", "-q")
	git(t, redirected, "config", "core.worktree", main)
	for dir, ok := range map[string]bool{good: true, apart: true, plain: false, same: false, broken: false, redirected: false, main: false, filepath.Dir(main): false} {
		if err := Check(ctx, dir, main); (err == nil) != ok {
			t.Errorf("%s: %v", dir, err)
		}
	}
}
