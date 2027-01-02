package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// withSubmodule is repositories with other as the submodule m of main, also in
// the worktree one.
func withSubmodule(t *testing.T) (home string) {
	t.Helper()
	home = repositories(t)
	git := func(dir string, args ...string) {
		t.Helper()
		gitIn(t, filepath.Join(home, dir), append([]string{"-c", "protocol.file.allow=always", "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
	}
	git("main", "submodule", "add", "-q", filepath.Join(home, "other"), "m")
	git("main", "commit", "-qm", "m")
	git("main", "worktree", "add", "-q", "--detach", filepath.Join(home, "three"))
	git("three", "submodule", "update", "--init", "-q")
	return home
}

// A repository in another one, as a submodule or only as a folder, is the
// same project in every checkout.
func TestRepositoriesInAProject(t *testing.T) {
	home := withSubmodule(t)
	writeFiles(t, home, map[string]string{
		"main/sub/.git/x": "", "main/sub/AGENTS.md": "sub", "three/sub/.git/x": "", "three/sub/AGENTS.md": "sub",
	})
	at := filepath.Join(home, ".claude/CLAUDE.md")
	for _, c := range []struct{ start, file string }{
		{"main", "main/m"}, {"three", "main/m"}, {"three/m", "main/m"}, {"main/m", "three/m"}, {"main/m", "main"}, {"three/m", "main"}, {"main", "three/m"},
		{"main/sub", "three"}, {"three", "main/sub"}, {"three/sub", "main/sub"}, {"main/sub", "one"},
	} {
		_ = os.Remove(at)
		link(t, filepath.Join(home, c.file, "AGENTS.md"), at)
		if got := whose(t, home, filepath.Join(home, c.start), ".claude/CLAUDE.md"); got != "project" {
			t.Errorf("run in %s, file in %s: the word of the %s", c.start, c.file, got)
		}
	}
	// What only lies beside it in one folder is another project, and so is the
	// repository that the submodule was made from.
	for _, start := range []string{"plain", "one", "main"} {
		_ = os.Remove(at)
		link(t, filepath.Join(home, "other/AGENTS.md"), at)
		if got := whose(t, home, filepath.Join(home, start), ".claude/CLAUDE.md"); got != "person" {
			t.Errorf("run in %s, file in another repository: the word of the %s", start, got)
		}
	}
}

// Two repositories in a folder that is one, too, are two projects; and a home
// folder in Git stays the person's for its submodules.
func TestRepositoriesSideBySide(t *testing.T) {
	home := repositories(t)
	gitIn(t, home, "init", "-q")
	at := filepath.Join(home, ".claude/CLAUDE.md")
	link(t, filepath.Join(home, "other/AGENTS.md"), at)
	if got := whose(t, home, filepath.Join(home, "main"), ".claude/CLAUDE.md"); got != "person" {
		t.Errorf("another repository in the home folder: the word of the %s", got)
	}
	_ = os.Remove(at)
	writeFiles(t, home, map[string]string{"AGENTS.md": "mine", ".git/modules/s/HEAD": "ref: refs/heads/main", "s/.git": "gitdir: ../.git/modules/s"})
	link(t, "../AGENTS.md", at)
	if got := whose(t, home, filepath.Join(home, "s"), ".claude/CLAUDE.md"); got != "person" {
		t.Errorf("in a submodule of the home folder: the word of the %s", got)
	}
}

// A project cannot make a folder of the person's its own by naming it in its
// list of worktrees.
func TestListedFolderThatDoesNotPointBack(t *testing.T) {
	home := repositories(t)
	writeFiles(t, home, map[string]string{"AGENTS.md": "at home @~/out.md", "notes/AGENTS.md": "notes @~/out.md"})
	for i, dir := range []string{"", "notes", "other"} {
		writeFiles(t, home, map[string]string{fmt.Sprintf("main/.git/worktrees/w%d/gitdir", i): filepath.Join(home, dir, ".git")})
	}
	at := filepath.Join(home, ".claude/CLAUDE.md")
	for _, dir := range []string{"", "notes", "other"} {
		_ = os.Remove(at)
		link(t, filepath.Join(home, dir, "AGENTS.md"), at)
		if got := whose(t, home, filepath.Join(home, "main"), ".claude/CLAUDE.md"); got != "person" {
			t.Errorf("~/%s: %s", dir, got)
		}
		if got := ownLoaded(t, home, filepath.Join(home, "main"), Imports{}); len(got) == 0 || !strings.HasPrefix(got[0], "User ") {
			t.Errorf("~/%s: %q", dir, got)
		}
	}
}

// A long list of worktrees is not read to its end. In the run's repository it
// does not matter; in that of a linked file the file is left out, and named.
func TestLongListOfWorktrees(t *testing.T) {
	home := repositories(t)
	files := map[string]string{"AGENTS.md": "mine"}
	for i := range gitWorktrees + 1 {
		files[fmt.Sprintf("main/.git/worktrees/w%d/gitdir", i)] = filepath.Join(home, "none", ".git")
	}
	writeFiles(t, home, files)
	at := filepath.Join(home, ".claude/CLAUDE.md")
	link(t, "../AGENTS.md", at)
	if got := whose(t, home, filepath.Join(home, "main"), ".claude/CLAUDE.md"); got != "person" {
		t.Errorf("run in it: %s", got)
	}
	_ = os.Remove(at)
	link(t, filepath.Join(home, "main/AGENTS.md"), at)
	if got := whose(t, home, filepath.Join(home, "one"), ".claude/CLAUDE.md"); got != "project" {
		t.Errorf("run in its worktree: %s", got)
	}
	want := ".claude/CLAUDE.md: not loaded: " + errLinkCrowded.Error()
	if got := ownLoaded(t, home, filepath.Join(home, "plain"), Imports{}); !slices.Contains(got, want) {
		t.Errorf("run elsewhere: %q", got)
	}
}

// The list is read once for a run, however many files are in the repository.
func TestWorktreesAreReadOnce(t *testing.T) {
	home := repositories(t)
	_, dirs := Project(filepath.Join(home, "plain"))
	p := newProject(home, dirs)
	path := filepath.Join(home, "main/AGENTS.md")
	if p.has(path) || len(p.listings) != 1 {
		t.Fatalf("%d lists", len(p.listings))
	}
	if err := os.RemoveAll(filepath.Join(home, "main/.git/worktrees")); err != nil {
		t.Fatal(err)
	}
	for _, l := range p.listings {
		if len(l.trees) != 2 {
			t.Errorf("%d worktrees", len(l.trees))
		}
	}
	p.has(path)
	for _, l := range p.listings {
		if len(l.trees) != 2 {
			t.Error("read a second time")
		}
	}
}
