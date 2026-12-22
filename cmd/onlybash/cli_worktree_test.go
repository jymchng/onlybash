package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	path, err := createWorktree(ctx, repo, "mywt")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(repo) // as git names it
	if want := filepath.Join(real, ".onlybash", "worktrees", "mywt"); path != want {
		t.Fatalf("path %s, want %s", path, want)
	}
	if b, _ := gitOut(ctx, path, "branch", "--show-current"); b != "worktree-mywt" {
		t.Fatalf("branch %q", b)
	}
	// The same name again continues in the same worktree.
	if again, err := createWorktree(ctx, repo, "mywt"); err != nil || again != path {
		t.Fatalf("reuse: %s %v", again, err)
	}
	if _, err := createWorktree(ctx, repo, "../escape"); err == nil {
		t.Fatal("bad name accepted")
	}
	if _, err := createWorktree(ctx, t.TempDir(), "x"); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Fatalf("outside a repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
}
