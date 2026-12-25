package worktree

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinkedFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there")
	}
	ctx := context.Background()
	dir, outside := repo(t), t.TempDir()
	write(t, filepath.Join(dir, ".gitignore"), "node_modules/\n.cache/\naway\n")
	write(t, filepath.Join(dir, "web", "a.txt"), "a\n")
	git(t, dir, "add", ".")
	commit(t, dir, "x")
	for _, f := range []string{"node_modules/lib/x.js", "web/node_modules/y.js", ".cache/c", "loose/l"} {
		write(t, filepath.Join(dir, filepath.FromSlash(f)), "kept")
	}
	write(t, filepath.Join(outside, "secret"), "s")
	if err := os.Symlink(outside, filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	names := []string{"node_modules", "web/node_modules/", ".cache", "missing", "web", "loose", "away", "../x", "/etc", ".git/hooks", ".onlybash"}
	tree, err := Add(ctx, dir, "one", Options{Branch: "one", Link: names})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"node_modules/lib/x.js", "web/node_modules/y.js", ".cache/c"} {
		if b, err := os.ReadFile(filepath.Join(tree.Path, filepath.FromSlash(f))); err != nil || string(b) != "kept" {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	all := strings.Join(tree.Notes, "\n")
	for _, bad := range []string{"web (", "loose", "away", "../x", "/etc", ".git/hooks", ".onlybash"} {
		if !strings.Contains(all, "worktree: "+bad) {
			t.Errorf("nothing about %s in:\n%s", bad, all)
		}
	}
	if len(tree.Notes) != 7 {
		t.Errorf("%d notes:\n%s", len(tree.Notes), all)
	}
	if _, err := os.Lstat(filepath.Join(tree.Path, "away")); err == nil {
		t.Error("a link that leads out was made")
	}
	// The links are no work, and go without what they lead to.
	if w := Work(ctx, tree.Path, "one", tree.Base); w != "" {
		t.Errorf("work: %s", w)
	}
	if _, err := Add(ctx, dir, "two", Options{Branch: "two", Link: names[:1]}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); strings.Count(string(b), "/node_modules\n") != 2 {
		t.Errorf("exclude: %s", b) // node_modules and web/node_modules, once each
	}
	if err := Remove(ctx, dir, tree.Path, "one"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"node_modules/lib/x.js", "web/node_modules/y.js", ".cache/c"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("removing the worktree removed %s", f)
		}
	}
}

func TestSparseWorktree(t *testing.T) {
	ctx := context.Background()
	dir := repo(t)
	for _, f := range []string{"top.txt", "packages/api/a.go", "packages/web/w.ts", "shared/s.go"} {
		write(t, filepath.Join(dir, filepath.FromSlash(f)), f)
	}
	git(t, dir, "add", ".")
	commit(t, dir, "x")
	tree, err := Add(ctx, dir, "one", Options{Branch: "one", Sparse: []string{"packages/api", "../out"}})
	if err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]bool{"top.txt": true, "packages/api/a.go": true, "packages/web/w.ts": false, "shared/s.go": false} {
		if _, err := os.Stat(filepath.Join(tree.Path, filepath.FromSlash(f))); (err == nil) != want {
			t.Errorf("%s: %v, want it there: %v", f, err, want)
		}
	}
	if len(tree.Notes) != 1 || !strings.Contains(tree.Notes[0], "../out") {
		t.Errorf("%q", tree.Notes)
	}
	if w := Work(ctx, tree.Path, "one", tree.Base); w != "" {
		t.Errorf("work: %s", w)
	}
	if _, err := os.Stat(filepath.Join(dir, "shared", "s.go")); err != nil {
		t.Error("the main checkout lost a file")
	}
	// Nothing that can be used: all of it.
	if tree, err = Add(ctx, dir, "two", Options{Branch: "two", Sparse: []string{"/"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tree.Path, "shared", "s.go")); err != nil {
		t.Error(err)
	}
}
