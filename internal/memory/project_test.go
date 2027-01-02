package memory

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// repositories makes, in the home folder, the repository main with the
// worktrees one and two, another repository and a folder outside Git.
func repositories(t *testing.T) (home string) {
	t.Helper()
	home = homeDir(t)
	writeFiles(t, home, map[string]string{
		"main/AGENTS.md": "theirs @../out.md @docs/in.md", "main/docs/in.md": "in", "out.md": "OUT",
		"other/AGENTS.md": "other @~/out.md @in.md", "other/in.md": "in", "plain/x": "",
	})
	for _, name := range []string{"main", "other"} {
		dir := filepath.Join(home, name)
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-qm", "x")
	}
	for _, name := range []string{"one", "two"} {
		gitIn(t, filepath.Join(home, "main"), "worktree", "add", "-q", "--detach", filepath.Join(home, name))
	}
	return home
}

// whose reads the person's own file name for a run in dir.
func whose(t *testing.T, home, dir, name string) string {
	t.Helper()
	text, own, err := (Imports{Dir: dir}).ReadFile(File{Root: home, Name: filepath.FromSlash(name), Scope: "User"})
	switch {
	case err != nil:
		return err.Error()
	case text == "":
		return "empty"
	case own:
		return "person"
	}
	return "project"
}

// All checkouts of one repository are one project, whatever one of them says
// about itself.
func TestCheckoutsAreOneProject(t *testing.T) {
	for name, tc := range map[string]struct {
		start, target string
		change        func(t *testing.T, home string)
	}{
		"worktree to main":     {"one", "main", nil},
		"main to worktree":     {"main", "one", nil},
		"worktree to worktree": {"one", "two", nil},
		"from a folder in it":  {"one/docs", "main", nil},
		"the run's .git is gone": {"one", "main", func(t *testing.T, home string) {
			if err := os.Remove(filepath.Join(home, "one/.git")); err != nil {
				t.Fatal(err)
			}
		}},
		"the other's .git is gone": {"one", "two", func(t *testing.T, home string) {
			if err := os.Remove(filepath.Join(home, "two/.git")); err != nil {
				t.Fatal(err)
			}
		}},
		"the run names another repository": {"one", "main", func(t *testing.T, home string) {
			writeFiles(t, home, map[string]string{"one/.git": "gitdir: " + filepath.Join(home, "other/.git")})
		}},
		"the run names nothing": {"one", "main", func(t *testing.T, home string) {
			writeFiles(t, home, map[string]string{"one/.git": "gitdir: /nowhere"})
		}},
		"git does not list it": {"one", "main", func(t *testing.T, home string) {
			writeFiles(t, home, map[string]string{"main/.git/worktrees/one/gitdir": "/nowhere/.git"})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			home := repositories(t)
			link(t, filepath.Join(home, tc.target, "AGENTS.md"), filepath.Join(home, ".claude/CLAUDE.md"))
			if tc.change != nil {
				tc.change(t, home)
			}
			start := filepath.Join(home, tc.start)
			if got := whose(t, home, start, ".claude/CLAUDE.md"); got != "project" {
				t.Errorf("the word of the %s", got)
			}
			got := ownLoaded(t, home, start, Imports{})
			if !slices.Contains(got, "out.md: not loaded: "+ImportOutside) || slices.Contains(got, "User OUT") {
				t.Errorf("%q", got)
			}
		})
	}
}

// A folder of settings in Git is the person's own, but not for a run in a
// worktree of it.
func TestWorktreeOfTheSettings(t *testing.T) {
	home := homeDir(t)
	writeFiles(t, home, map[string]string{"out.md": "OUT", ".claude/real.md": "real @~/out.md", "plain/x": ""})
	link(t, "../out.md", filepath.Join(home, ".claude/rules/r.md"))
	link(t, "real.md", filepath.Join(home, ".claude/CLAUDE.md"))
	dir := filepath.Join(home, ".claude")
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-qm", "x")
	gitIn(t, dir, "worktree", "add", "-q", "--detach", filepath.Join(home, "tree"))
	_ = os.Remove(filepath.Join(home, ".claude/rules/r.md"))
	link(t, "../../out.md", filepath.Join(home, ".claude/rules/r.md"))

	check(t, ownLoaded(t, home, filepath.Join(home, "plain"), Imports{}), "User real @~/out.md", "User OUT")
	if got := whose(t, home, filepath.Join(home, "plain"), ".claude/CLAUDE.md"); got != "person" {
		t.Errorf("elsewhere: %s", got)
	}
	tree := filepath.Join(home, "tree")
	if got := whose(t, home, tree, ".claude/CLAUDE.md"); got != "project" {
		t.Errorf("in a worktree of it: %s", got)
	}
	got := strings.Join(ownLoaded(t, home, tree, Imports{}), "\n")
	if strings.Contains(got, "User OUT") || !strings.Contains(got, ".claude/rules/r.md: not loaded: "+errLinkLeaves.Error()) {
		t.Errorf("in a worktree of it:\n%s", got)
	}
}

// A file in another repository imports as a project does, whether a link or
// an import of the person's own leads to it. Anywhere else, as in
// ~/AGENTS.md, it is the person's own.
func TestOwnFileInAnotherRepository(t *testing.T) {
	home := repositories(t)
	plain, own := filepath.Join(home, "plain"), filepath.Join(home, ".claude/CLAUDE.md")
	link(t, filepath.Join(home, "other/AGENTS.md"), own)
	outside := "out.md: not loaded: " + ImportOutside
	check(t, ownLoaded(t, home, plain, Imports{}), "User other @~/out.md @in.md", outside, "User in")
	check(t, ownLoaded(t, home, plain, Imports{Outside: true}), "User other @~/out.md @in.md", "User OUT", "User in")
	if got := whose(t, home, plain, ".claude/CLAUDE.md"); got != "person" {
		t.Errorf("the word of the %s", got)
	}

	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, home, map[string]string{".claude/CLAUDE.md": "mine @~/other/AGENTS.md @~/notes/a.md", "notes/a.md": "notes @../notes2.md", "notes2.md": "more"})
	check(t, ownLoaded(t, home, plain, Imports{}), "User mine @~/other/AGENTS.md @~/notes/a.md",
		"User other @~/out.md @in.md", outside, "User in", "User notes @../notes2.md", "User more")

	// As on the machine of the report.
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, home, map[string]string{"AGENTS.md": "at home @~/out.md"})
	link(t, filepath.Join(home, "AGENTS.md"), own)
	for _, start := range []string{"plain", "main", "one", "other"} {
		dir := filepath.Join(home, start)
		if got := whose(t, home, dir, ".claude/CLAUDE.md"); got != "person" {
			t.Errorf("in %s, ~/AGENTS.md is the word of the %s", start, got)
		}
		if got := ownLoaded(t, home, dir, Imports{}); len(got) < 2 || got[0] != "User at home @~/out.md" || got[1] != "User OUT" {
			t.Errorf("in %s: %q", start, got)
		}
	}
}

// The whole home folder, or all of ~/.claude, in a repository of the person's.
func TestOwnRepositoryKeepsItsRights(t *testing.T) {
	home := homeDir(t)
	writeFiles(t, home, map[string]string{"out.md": "OUT", "dotfiles/claude/CLAUDE.md": "mine @~/out.md", "plain/x": ""})
	gitIn(t, filepath.Join(home, "dotfiles"), "init", "-q")
	link(t, "dotfiles/claude", filepath.Join(home, ".claude"))
	plain := filepath.Join(home, "plain")
	check(t, ownLoaded(t, home, plain, Imports{}), "User mine @~/out.md", "User OUT")
	if got := whose(t, home, filepath.Join(home, "dotfiles"), ".claude/CLAUDE.md"); got != "project" {
		t.Errorf("for a run in it: the word of the %s", got)
	}

	home = homeDir(t)
	writeFiles(t, home, map[string]string{"AGENTS.md": "mine @~/out.md", "out.md": "OUT", "work/.git/HEAD": "ref: refs/heads/main"})
	gitIn(t, home, "init", "-q")
	link(t, "../AGENTS.md", filepath.Join(home, ".claude/CLAUDE.md"))
	check(t, ownLoaded(t, home, filepath.Join(home, "work"), Imports{}), "User mine @~/out.md", "User OUT")
}

// An unpacked folder without Git has no top: what a link leads to in a folder
// above the run is that project's word.
func TestOwnLinkToAFolderAboveTheRun(t *testing.T) {
	home := homeDir(t)
	writeFiles(t, home, map[string]string{
		"src/p/notes.md": "x @~/out.md", "src/p/.claude/CLAUDE.md": "x", "src/p/sub/x": "", "out.md": "OUT", "AGENTS.md": "mine",
	})
	link(t, filepath.Join(home, "out.md"), filepath.Join(home, "src/p/way.md"))
	sub := filepath.Join(home, "src/p/sub")
	for target, want := range map[string]string{"src/p/notes.md": "project", "src/p/.claude/CLAUDE.md": "project", "src/p/way.md": "project", "AGENTS.md": "person"} {
		at := filepath.Join(home, ".claude/CLAUDE.md")
		_ = os.Remove(at)
		link(t, filepath.Join(home, target), at)
		if got := whose(t, home, sub, ".claude/CLAUDE.md"); got != want {
			t.Errorf("%s: the word of the %s", target, got)
		}
		if target == "src/p/notes.md" {
			check(t, ownLoaded(t, home, sub, Imports{}), "User x @~/out.md", "out.md: not loaded: "+ImportOutside)
		}
	}
}

func TestFilesOfTheSystemAreNotInstructions(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("no /proc")
	}
	home, root := homeDir(t), realDir(t)
	writeFiles(t, root, map[string]string{"CLAUDE.md": "project"})
	t.Chdir(root)
	for _, target := range []string{"/proc/self/environ", "/proc/self/cwd/CLAUDE.md", "/proc/version", "/sys/kernel/uevent_seqnum", "/dev/null", "/dev/fd/0"} {
		at := filepath.Join(home, ".claude/CLAUDE.md")
		_ = os.Remove(at)
		link(t, target, at)
		if got := ownLoaded(t, home, root, Imports{}); len(got) == 0 || got[0] != ".claude/CLAUDE.md: not loaded: "+importNotFile {
			t.Errorf("%s: %.200q", target, got)
		}
		if got := whose(t, home, root, ".claude/CLAUDE.md"); !strings.Contains(got, importNotFile) {
			t.Errorf("%s: read as the word of the %s", target, got)
		}
	}
	_ = os.Remove(filepath.Join(home, ".claude/CLAUDE.md"))
	writeFiles(t, home, map[string]string{".claude/CLAUDE.md": "@/proc/version"})
	check(t, ownLoaded(t, home, root, Imports{})[:2], "User @/proc/version", "version: not loaded: "+importNotFile)
}
