package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
)

// The folders above a project give instructions and nothing else, and a
// worktree inside its repository does not get them twice (card #466).
func TestProjectMemoryAbove(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	work := filepath.Join(home, "work")
	repo := filepath.Join(work, "repo")
	tree := filepath.Join(repo, ".onlybash", "worktrees", "x")
	for _, args := range [][]string{{"init", "-q", "-b", "main", repo}, {"-C", repo, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", "-b", "x", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	has := func(dir string) (folders string) {
		t.Helper()
		files, _, err := ProjectMemory(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.Name == "CLAUDE.md" && f.Scope == "Project" {
				rel, _ := filepath.Rel(home, f.Root)
				folders += filepath.ToSlash(rel) + " "
			}
		}
		_, folders, _ = strings.Cut(" "+folders, " . ") // what is above the home folder
		return folders
	}
	if got := has(repo); got != "work work/repo " {
		t.Errorf("a repository: %q", got)
	}
	if got := has(tree); got != "work work/repo/.onlybash/worktrees/x " {
		t.Errorf("a worktree in it: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(work, ".onlybash", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range ProjectFolders(repo) {
		if f != repo {
			t.Errorf("skills from %s", f)
		}
	}
	rules := func(dir string) (n int) {
		t.Helper()
		index, err := InstructionIndex(t.Context(), dir, memory.NewIndexer())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range index.Above {
			if strings.HasPrefix(e.File.Root, home) {
				n++
			}
		}
		return n
	}
	for _, dir := range []string{work, repo} {
		dir = filepath.Join(dir, ".claude", "rules")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "r.md"), []byte("---\npaths: \"*\"\n---\nr"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if a, b := rules(repo), rules(tree); a != 1 || b != 1 {
		t.Errorf("rules with paths above: %d, for a worktree %d", a, b)
	}
	if err := os.MkdirAll(filepath.Join(home, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(`{"claudeMdExcludes":["**/work/CLAUDE.md","**/work/.claude/rules/*.md"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := has(repo); got != "work/repo " {
		t.Errorf("with claudeMdExcludes: %q", got)
	}
	if n := rules(repo); n != 0 {
		t.Errorf("%d rules with claudeMdExcludes", n)
	}
}
