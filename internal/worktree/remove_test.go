package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Work in a submodule counts, also when the repository tells git status to
// leave submodules out.
func TestWorkInASubmodule(t *testing.T) {
	root := t.TempDir()
	do := func(dir string, args ...string) {
		t.Helper()
		args = append([]string{"-C", dir, "-c", "protocol.file.allow=always", "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	sub, main, tree := filepath.Join(root, "sub"), filepath.Join(root, "main"), filepath.Join(root, "tree")
	for _, d := range []string{sub, main} {
		do(root, "init", "-q", d)
		if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte("a\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		do(d, "add", ".")
		do(d, "commit", "-qm", "x")
	}
	do(main, "submodule", "--quiet", "add", filepath.ToSlash(sub), "lib")
	do(main, "config", "-f", ".gitmodules", "submodule.lib.ignore", "all")
	do(main, "add", "-f", ".")
	do(main, "commit", "-qm", "lib")
	do(main, "worktree", "add", "-qb", "wt", tree)
	do(tree, "submodule", "--quiet", "update", "--init")
	ctx := context.Background()
	base, err := Git(ctx, tree, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got := Work(ctx, tree, "wt", base); got != "" {
		t.Fatalf("clean: %q", got)
	}
	if err := os.WriteFile(filepath.Join(tree, "lib", "a.txt"), []byte("work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Work(ctx, tree, "wt", base); !strings.Contains(got, "not committed") {
		t.Errorf("work in the submodule is not seen: %q", got)
	}
}
