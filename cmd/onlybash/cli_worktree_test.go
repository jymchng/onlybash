package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
)

func TestJoinWorktreeValue(t *testing.T) {
	got := strings.Join(joinWorktreeValue([]string{"-p", "-w", "mywt", "fix it", "--worktree", "--model", "m"}), "|")
	if got != "-p|-w=mywt|fix it|--worktree|--model|m" {
		t.Fatalf("got %s", got)
	}
}

func TestCreateWorktree(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.email=a@b", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	ctx := context.Background()
	made, err := createWorktree(ctx, repo, "mywt", "", true)
	if err != nil || len(made.Notes) != 1 || !strings.Contains(made.Notes[0], "no remote") {
		t.Fatalf("%+v %v", made, err)
	}
	path := made.Path
	real, _ := filepath.EvalSymlinks(repo) // as git names it
	if want := filepath.Join(real, ".onlybash", "worktrees", "mywt"); path != want {
		t.Fatalf("path %s, want %s", path, want)
	}
	if b := branchOf(ctx, path); b != "worktree-mywt" {
		t.Fatalf("branch %q", b)
	}
	// The same name again continues in the same worktree.
	if again, err := createWorktree(ctx, repo, "mywt", "", true); err != nil || again.Path != path || len(again.Notes) != 0 {
		t.Fatalf("reuse: %+v %v", again, err)
	}
	if _, err := createWorktree(ctx, repo, "../escape", "", false); err == nil {
		t.Fatal("bad name accepted")
	}
	if _, err := createWorktree(ctx, t.TempDir(), "x", "", false); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Fatalf("outside a repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
}

// An approved WorktreeCreate hook makes the worktree of -w; one that waits
// for an approval is named and does nothing.
func TestHookedWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test hook is a shell script")
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	if err := os.MkdirAll(filepath.Join(home, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".onlybash", "settings.json"),
		[]byte(`{"hooks":{"WorktreeCreate":[{"hooks":[{"type":"command","command":"mkdir wt && echo wt"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if path, ok, warn, err := hookedWorktree(ctx, dir, "x", hooks.Load(dir, nil), nil); ok || err != nil || !strings.Contains(warn, "approve") {
		t.Fatalf("%q %v %q %v", path, ok, warn, err)
	}
	for _, src := range hooks.Load(dir, nil).Sources {
		if len(src.Handlers) > 0 {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				t.Fatal(err)
			}
		}
	}
	if path, ok, _, err := hookedWorktree(ctx, dir, "x", hooks.Load(dir, nil), nil); !ok || err != nil || filepath.Base(path) != "wt" {
		t.Fatalf("%q %v %v", path, ok, err)
	}
}
