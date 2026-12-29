package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A subagent's own subagent leaves its changes in a worktree. That was inside
// the first one's, which went with all that was in it.
func TestNestedWorktreeOutlivesItsParents(t *testing.T) {
	ctx := context.Background()
	repo := gitRepo(t)
	outer, err := addWorktree(ctx, repo, "agent-outer", ownBranch("agent-outer"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := git(ctx, outer.Path, "-c", "user.email=t@example.test", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "of the outer one"); err != nil {
		t.Fatal(err)
	}
	inner, err := addWorktree(ctx, filepath.Join(outer.Path, "sub"), "agent-inner", ownBranch("agent-inner"))
	if err != nil {
		t.Fatal(err)
	}
	if said, _ := git(ctx, inner.Path, "log", "-1", "--format=%s"); said != "of the outer one" {
		t.Errorf("it starts from %q", said)
	}
	if filepath.Base(inner.Dir) != "sub" || strings.Contains(inner.Path, "agent-outer") {
		t.Errorf("made at %s", inner.Dir)
	}
	work := filepath.Join(inner.Dir, "work.txt")
	if err := os.WriteFile(work, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	outer.Base = "HEAD" // as if it had changed nothing
	if note := outer.finish(ctx); note != "" {
		t.Errorf("the outer one stays: %s", note)
	}
	if note := inner.finish(ctx); !strings.Contains(note, "1 changed file(s)") {
		t.Errorf("note %q", note)
	}
	if _, err := os.Stat(work); err != nil {
		t.Error(err)
	}

	// Those of another kind are made inside, and keep it.
	outer, err = addWorktree(ctx, repo, "agent-third", ownBranch("agent-third"))
	if err != nil {
		t.Fatal(err)
	}
	own := ownBranch("mine")
	own.Reuse = true
	if _, err := addWorktree(ctx, outer.Path, "mine", own); err != nil {
		t.Fatal(err)
	}
	if note := outer.finish(ctx); !strings.Contains(note, "worktrees inside it") {
		t.Errorf("note %q", note)
	}
}

// A subagent that changed nothing is written to again: it works in its
// worktree, not in the session's folder, where nobody finds its files. Two that
// work in one worktree keep it for each other.
func TestWorktreeComesBackWithItsSubagent(t *testing.T) {
	ctx := context.Background()
	repo := gitRepo(t)
	_, e := executorHarness(t, nil)
	w, err := addWorktree(ctx, filepath.Join(repo, "sub"), "agent-again", ownBranch("agent-again"))
	if err != nil {
		t.Fatal(err)
	}
	e.trees.enter(w.Path)
	if note := e.leaveTree(ctx, w); note != "" {
		t.Fatalf("note %q", note)
	}
	meta := map[string]string{ProjectDirKey: w.Dir, SettingsDirKey: repo}
	there := func() bool { _, err := os.Stat(filepath.Join(w.Dir, "a.txt")); return err == nil }
	first, err := e.enterTree(ctx, meta, true)
	if err != nil || !there() {
		t.Fatalf("not made again: %v", err)
	}
	second, err := e.enterTree(ctx, meta, true)
	if err != nil {
		t.Fatal(err)
	}
	if first(); !there() {
		t.Fatal("removed below another turn")
	}
	if second(); there() {
		t.Fatal("left behind without a change")
	}
	leave, err := e.enterTree(ctx, meta, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "new.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if note := leave(); !there() || !strings.Contains(note, w.Path) {
		t.Errorf("note %q", note)
	}
	if leave, err := e.enterTree(ctx, map[string]string{ProjectDirKey: repo}, true); err != nil || leave() != "" {
		t.Error("another folder is no subagent's worktree")
	}
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := e.enterTree(ctx, meta, true); err == nil {
		t.Error("a turn without its worktree starts")
	}
}

// Twenty agents on a full disk give one warning, not twenty with a path each.
func TestLastReason(t *testing.T) {
	for in, want := range map[string]string{
		"git worktree add -b onlybash/agent-1 /r/agent-1 d5ca: exit status 128: Preparing worktree (new branch 'onlybash/agent-1')\nfatal: could not create leading directories of '/r/agent-1/.git': No space left on device\n": "No space left on device",
		"no commit": "no commit",
	} {
		if got := lastReason(errors.New(in)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
