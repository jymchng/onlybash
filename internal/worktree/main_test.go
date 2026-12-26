package worktree

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMainCheckout(t *testing.T) {
	ctx := context.Background()
	top := repo(t)
	write(t, filepath.Join(top, "sub", "a.txt"), "a")
	git(t, top, "add", ".")
	git(t, top, "commit", "-qm", "sub")
	tree := filepath.Join(t.TempDir(), "tree")
	git(t, top, "worktree", "add", "-q", "-b", "other", tree)
	bare := filepath.Join(t.TempDir(), ".git")
	git(t, top, "clone", "-q", "--bare", top, bare)
	ofBare := filepath.Join(filepath.Dir(bare), "tree")
	git(t, bare, "worktree", "add", "-q", "-b", "third", ofBare)
	if err := os.Mkdir(filepath.Join(tree, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]struct {
		main   string
		linked bool
	}{
		top:                        {"", false},
		filepath.Join(top, "sub"):  {"", false},
		tree:                       {top, true},
		filepath.Join(tree, "sub"): {filepath.Join(top, "sub"), true},
		filepath.Join(tree, "new"): {top, true},
		ofBare:                     {"", true},
		t.TempDir():                {"", false},
	} {
		main, linked := Main(ctx, dir)
		if linked != want.linked || main != want.main && !sameDir(main, want.main) {
			t.Errorf("%s: %q %v, want %+v", dir, main, linked, want)
		}
	}
}
