package memory

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Between two prompts nothing changed: no folder is read again and no git is
// started, however large the project is. A change counts at the next prompt
// (card #499).
func TestTheIndexDoesNotListTheProjectAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	slack(t)
	root, bin := t.TempDir(), t.TempDir()
	calls := filepath.Join(bin, "calls")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho \"$@\" >> '"+calls+"'\nexec '"+git+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	gitIn(t, root, "init", "-q")
	files := map[string]string{".gitignore": "ignored/\n"}
	for i := range 60 {
		files[fmt.Sprintf("a%d/b%d/f.go", i%6, i)] = "x"
	}
	writeFiles(t, root, files)
	x := NewIndexer()
	x.wait = time.Minute
	_, dirs := Project(root)
	look := func(want ...string) (read, asked int) {
		t.Helper()
		_ = os.Remove(calls)
		expect(t, x.Index(t.Context(), dirs), want...)
		b, _ := os.ReadFile(calls)
		return x.projects[dirs[len(dirs)-1]].tree.read, strings.Count(string(b), "\n")
	}
	if read, asked := look(); read != 67 || asked != 0 {
		t.Errorf("first: %d folders read, git started %d times", read, asked)
	}
	time.Sleep(3 * treeSlack)
	look()
	if read, asked := look(); read != 0 || asked != 0 {
		t.Errorf("nothing changed: %d folders read, git started %d times", read, asked)
	}
	writeFiles(t, root, map[string]string{"a1/b1/AGENTS.md": "# One", "ignored/AGENTS.md": "# No"})
	if read, asked := look("a1/b1/AGENTS.md | a1/b1/ | One"); read > 3 || asked != 1 {
		t.Errorf("a file came: %d folders read, git started %d times", read, asked)
	}
	writeFiles(t, root, map[string]string{"a1/b1/AGENTS.md": "# Two"})
	look("a1/b1/AGENTS.md | a1/b1/ | Two")
	writeFiles(t, root, map[string]string{".gitignore": "a1/\n"})
	look("ignored/AGENTS.md | ignored/ | No")
}

// Whatever happens to the folders, a look finds what a first look finds.
func TestFoldersFindWhatAFirstLookFinds(t *testing.T) {
	slack(t)
	root := t.TempDir()
	r := rand.New(rand.NewSource(499))
	tree := &folders{}
	dirs := []string{"."}
	name := func() string {
		return []string{"AGENTS.md", "CLAUDE.md", "ONLYBASH.md", "x.go", "vendor", ".hidden", "d1", "d2", "d3"}[r.Intn(9)]
	}
	for step := range 200 {
		p := filepath.Join(root, dirs[r.Intn(len(dirs))], name())
		switch r.Intn(6) {
		case 0, 1:
			_ = os.Mkdir(p, 0o755)
		case 2, 3:
			_ = os.WriteFile(p, []byte("x"), 0o644)
		case 4:
			if r.Intn(4) == 0 {
				_ = os.RemoveAll(p)
			}
		case 5:
			_ = os.Rename(p, filepath.Join(root, dirs[r.Intn(len(dirs))], name()))
		}
		if r.Intn(12) == 0 {
			time.Sleep(treeSlack * 3 / 2) // now some are sure
		}
		dirs = dirs[:0]
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				rel, _ := filepath.Rel(root, p)
				dirs = append(dirs, rel)
			}
			return nil
		})
		got, err := tree.look(context.Background(), root)
		want, werr := (&folders{}).look(context.Background(), root)
		slices.Sort(got)
		slices.Sort(want)
		if err != nil || werr != nil || !slices.Equal(got, want) {
			t.Fatalf("step %d: %v %v\n got %q\nwant %q", step, err, werr, got, want)
		}
	}
	if len(tree.list) > len(dirs) {
		t.Errorf("%d folders are remembered of %d", len(tree.list), len(dirs))
	}
}

// slack shortens how long a folder counts as just changed.
func slack(t *testing.T) {
	old := treeSlack
	treeSlack = 300 * time.Millisecond // more than the clock steps here
	t.Cleanup(func() { treeSlack = old })
}
