package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func commit(t *testing.T, dir, message string) {
	t.Helper()
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "--allow-empty", "-m", message)
}

func subject(t *testing.T, dir string) string {
	t.Helper()
	out, err := Git(context.Background(), dir, "log", "-1", "--format=%s")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A fresh worktree starts from the remote's default branch: fetched when that
// was not done for a day, else as it is known, else from the current commit.
func TestFreshBase(t *testing.T) {
	ctx := context.Background()
	origin, dir := t.TempDir(), repo(t)
	add := func(name, want, note string) {
		t.Helper()
		tree, err := Add(ctx, dir, name, Options{Branch: "worktree-" + name, Fresh: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := subject(t, tree.Path); got != want {
			t.Errorf("%s starts from %q, want %q", name, got, want)
		}
		if got := strings.Join(tree.Notes, " "); (note == "") != (got == "") || !strings.Contains(got, note) {
			t.Errorf("%s: note %q, want %q", name, got, note)
		}
	}
	commit(t, dir, "local")
	add("none", "local", "no remote")
	git(t, origin, "init", "-q", "-b", "trunk")
	commit(t, origin, "remote 1")
	git(t, dir, "remote", "add", "origin", origin)
	add("untrusted", "local", "onlybash trust")
	trust(t, dir)
	add("first", "remote 1", "")
	commit(t, origin, "remote 2")
	add("lately", "remote 1", "")
	stamp := filepath.Join(dir, ".git", fetchedAt)
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(stamp, old, old); err != nil {
		t.Fatal(err)
	}
	add("later", "remote 2", "")
	if err := os.Chtimes(stamp, old, old); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "remote", "set-url", "origin", filepath.Join(origin, "gone"))
	add("away", "remote 2", "last fetched")
	if tree, err := Add(ctx, dir, "head", Options{Branch: "worktree-head"}); err != nil || subject(t, tree.Path) != "local" {
		t.Errorf("without fresh: %+v %v", tree, err)
	}
}

// New worktrees get the ignored files that .worktreeinclude names, and no
// others.
func TestWorktreeInclude(t *testing.T) {
	dir := repo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", ".env*\nnode_modules/\nconfig/secrets.json\n.tools/\nout/\n")
	write(".worktreeinclude", "# mine\n.env\nconfig/secrets.json\nplain.txt\n**/.tools/*.md\nout/keep/*.txt\n!out/keep/no.txt\n../outside\n")
	want := map[string]bool{".env": true, "sub/.env": true, "config/secrets.json": true, ".tools/a.md": true, "out/keep/a.txt": true,
		"node_modules/p/.env": false, ".env.local": false, "plain.txt": false, "out/keep/no.txt": false, "out/b.txt": false, ".tools/a.sh": false}
	for name := range want {
		write(name, name)
	}
	git(t, dir, "add", ".gitignore")
	commit(t, dir, "x")
	tree, err := Add(context.Background(), dir, "a", Options{Branch: "worktree-a"})
	if err != nil || len(tree.Notes) != 0 {
		t.Fatalf("%+v %v", tree, err)
	}
	for name, there := range want {
		data, err := os.ReadFile(filepath.Join(tree.Path, name))
		if (err == nil) != there || there && string(data) != name {
			t.Errorf("%s: %q %v", name, data, err)
		}
	}
	base, _ := Git(context.Background(), tree.Path, "rev-parse", "HEAD")
	if work := Work(context.Background(), tree.Path, tree.Branch, base); work != "" {
		t.Errorf("the copies count as work: %s", work)
	}
}

// The repository's own filters do not run without trust; that is said once.
func TestFilterNote(t *testing.T) {
	dir := repo(t)
	commit(t, dir, "x")
	git(t, dir, "config", "filter.lfs.smudge", "false")
	for i, want := range []bool{true, false} {
		name := string(rune('a' + i))
		tree, err := Add(context.Background(), dir, name, Options{Branch: name})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(tree.Notes, " "); strings.Contains(got, "onlybash trust") != want {
			t.Errorf("worktree %d: %q", i+1, got)
		}
	}
}
