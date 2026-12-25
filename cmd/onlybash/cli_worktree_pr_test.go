package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/pin"
)

// --worktree "#7" has the pull request's files, and none of the trust that
// the person gave to the main checkout.
func TestWorktreeOfPullRequest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const hook = `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`
	const servers = `{"mcpServers":{"s":{"command":"true"}}}`
	origin := t.TempDir()
	git(origin, "init", "-q", "-b", "main")
	write(filepath.Join(origin, ".onlybash", "settings.json"), hook)
	write(filepath.Join(origin, ".mcp.json"), servers)
	git(origin, "add", ".")
	git(origin, "commit", "-qm", "main")
	git(origin, "checkout", "-q", "-b", "theirs")
	write(filepath.Join(origin, "theirs.txt"), "x")
	git(origin, "add", ".")
	git(origin, "commit", "-qm", "theirs")
	theirs := git(origin, "rev-parse", "HEAD")
	git(origin, "update-ref", "refs/pull/7/head", "HEAD")
	git(origin, "update-ref", "refs/merge-requests/8/head", "HEAD")
	git(origin, "update-ref", "refs/pull/9/head", "HEAD")
	git(origin, "update-ref", "refs/merge-requests/9/head", "main")
	git(origin, "checkout", "-q", "main")
	repo := filepath.Join(t.TempDir(), "repo")
	git(home, "clone", "-q", origin, repo)

	ctx := context.Background()
	if _, _, ok, err := pullRequestBase(ctx, repo, "#7"); !ok || err == nil || !strings.Contains(err.Error(), "onlybash trust") {
		t.Fatalf("fetched into a repository that nobody trusts: %v", err)
	}
	q, err := config.AskAboutFolder(repo)
	if err != nil || q == nil || q.Answer(true) != nil {
		t.Fatal(q, err)
	}
	for arg, want := range map[string]string{
		"#7": "pr-7", "https://github.com/else/where/pull/7": "pr-7", "https://gitlab.com/g/r/-/merge_requests/8": "pr-8", "#8": "pr-8",
		"https://github.com/o/r/pull/9": "pr-9",
	} {
		if name, base, ok, err := pullRequestBase(ctx, repo, arg); name != want || base != theirs || !ok || err != nil {
			t.Errorf("%s: %q %q %v %v", arg, name, base, ok, err)
		}
	}
	for _, arg := range []string{"", "7", "feature", "pr-7"} {
		if _, _, ok, err := pullRequestBase(ctx, repo, arg); ok || err != nil {
			t.Errorf("%q is a name: %v %v", arg, ok, err)
		}
	}
	for arg, want := range map[string]string{"#9": "cannot use PR/MR #9", "#10": "failed to fetch PR/MR #10"} {
		if _, _, ok, err := pullRequestBase(ctx, repo, arg); !ok || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", arg, err)
		}
	}

	name, base, _, _ := pullRequestBase(ctx, repo, "#7")
	path, err := createWorktree(ctx, repo, name, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "theirs.txt")); err != nil {
		t.Error(err)
	}
	git(path, "commit", "-q", "--allow-empty", "-m", "mine")
	mine := git(path, "rev-parse", "HEAD")
	if name, base, ok, err := pullRequestBase(ctx, repo, "#7"); name != "pr-7" || base != "" || !ok || err != nil {
		t.Errorf("one that is there is fetched again: %q %v", base, err)
	}
	if again, err := createWorktree(ctx, repo, name, ""); err != nil || again != path || git(path, "rev-parse", "HEAD") != mine {
		t.Errorf("not opened as it is: %v", err)
	}

	plain, err := createWorktree(ctx, repo, "mine", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range hooks.Load(repo, nil).Sources {
		if err := hooks.Decide(src, hooks.Approved); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]bool{repo: true, plain: true, path: false, filepath.Join(path, "sub"): false} {
		if config.TrustedRepository(dir) != want {
			t.Errorf("%s: trusted %v", dir, !want)
		}
	}
	for dir, want := range map[string]bool{plain: true, path: false} {
		if got := pin.MainCheckout(pin.Resolved(dir)) == pin.Resolved(repo); got != want {
			t.Errorf("%s shares the approvals of the main checkout: %v", dir, got)
		}
		for _, src := range hooks.Load(dir, nil).Sources {
			if got := src.Status == hooks.StatusApproved; got != want {
				t.Errorf("%s: the hook is %s", dir, src.Status)
			}
		}
	}
}
