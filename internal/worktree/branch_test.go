package worktree

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBranchAndList(t *testing.T) {
	dir := repo(t)
	commit(t, dir, "one")
	git(t, dir, "checkout", "-q", "-b", "feature/login")
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(t.TempDir(), "tree")
	git(t, dir, "worktree", "add", "-q", "-b", "other", tree)
	for at, want := range map[string]string{dir: "feature/login", sub: "feature/login", tree: "other", t.TempDir(): ""} {
		if got := Branch(at); got != want {
			t.Errorf("%s: %q, want %q", at, got, want)
		}
	}
	tops := List(context.Background(), sub)
	if len(tops) != 2 || !sameDir(tops[0], dir) || !sameDir(tops[1], tree) {
		t.Errorf("%q", tops)
	}
	git(t, dir, "checkout", "-q", "--detach")
	if got := Branch(dir); got != "" {
		t.Errorf("detached: %q", got)
	}
	if got := List(context.Background(), t.TempDir()); got != nil {
		t.Errorf("outside git: %q", got)
	}
}
