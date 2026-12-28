package memory

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// loadedRules is what a run in dir loads, as "scope text" or "name: problem".
func loadedRules(t *testing.T, home, dir string) []string {
	t.Helper()
	_, dirs := Project(dir)
	var got []string
	for _, l := range Load(t.Context(), Files("", home, nil, dirs), Imports{Dir: dirs[len(dirs)-1]}) {
		if l.Why != "" {
			got = append(got, filepath.ToSlash(l.File.Name)+": "+l.Problem())
			continue
		}
		got = append(got, l.File.Scope+" "+strings.TrimSpace(l.Text))
	}
	return got
}

// Card #279: a rule without paths is loaded, the person's own before the
// project's; one with paths is in the index.
func TestRulesWithoutPathsAreLoaded(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	gitIn(t, root, "init", "-q")
	writeFiles(t, home, map[string]string{
		".claude/CLAUDE.md":        "my file",
		".claude/rules/me.md":      "---\ndescription: Mine\n---\nmy rule",
		".claude/rules/go/mine.md": "---\npaths: \"**/*.go\"\n---\n# My Go rule",
	})
	writeFiles(t, root, map[string]string{
		"CLAUDE.md":                    "project file",
		".claude/rules/a.md":           "rule a @more.md",
		".claude/rules/more.md":        "more",
		".claude/rules/paths.md":       "---\npaths: [\"api/**\"]\n---\n# API",
		".claude/rules/empty.md":       "---\npaths: []\n---\nempty paths",
		".claude/rules/broken.md":      "---\npaths: never closed",
		".claude/rules/blank.md":       "---\ndescription: x\n---\n",
		"app/.onlybash/rules/deep.md":  "app rule",
		"app/below/.claude/rules/x.md": "below the start folder",
	})
	check(t, loadedRules(t, home, filepath.Join(root, "app")),
		"User my file", "User my rule",
		"Project project file", "Project rule a @more.md", "Project ---\npaths: never closed",
		"Project empty paths", "Project more", "Project app rule")

	index := indexOf(t, filepath.Join(root, "app"))
	expect(t, index,
		filepath.ToSlash(home)+"/.claude/rules/go/mine.md | **/*.go | My Go rule",
		"../.claude/rules/paths.md | api/** | API")
	if text := index.Prompt(MaxIndexBytes, index.Dir); strings.Contains(text, "relative to") {
		t.Errorf("a full path needs no folder: %s", text)
	}
	// Started in the home folder, a rule is there once.
	check(t, loadedRules(t, home, home), "User my file", "User my rule")
	expect(t, indexOf(t, home), ".claude/rules/go/mine.md | **/*.go | My Go rule")
}

// What is there and cannot be loaded is reported.
func TestRulesLeftOutAreReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege")
	}
	home, root, other := homeDir(t), realDir(t), realDir(t)
	writeFiles(t, other, map[string]string{"r.md": "outside", "sub/s.md": "outside"})
	writeFiles(t, root, map[string]string{".claude/rules/ok.md": "ok", "shared/x.md": "x"})
	for link, target := range map[string]string{
		"out.md": filepath.Join(other, "r.md"), "folder": "../../shared", "gone.md": "nowhere.md", "same.md": "ok.md",
	} {
		if err := os.Symlink(target, filepath.Join(root, ".claude/rules", link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(root, ".onlybash")); err != nil {
		t.Fatal(err)
	}
	const out = ": not loaded: a link with a full path, or one that leads out of the folder"
	check(t, loadedRules(t, home, root),
		".claude/rules/folder: not loaded: "+importNotFile,
		".claude/rules/gone.md: not loaded: a link that leads nowhere",
		"Project ok",
		".claude/rules/out.md"+out)
}

func TestLongFileIsLoadedWhole(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	text := strings.Repeat("é line of rules\n", LargeFileChars/16)
	writeFiles(t, root, map[string]string{"CLAUDE.md": text})
	files := Load(t.Context(), []File{{Root: root, Name: "CLAUDE.md", Scope: "Project"}}, Imports{Dir: root})
	if len(files) != 1 || files[0].Text != text || files[0].Problem() != "" {
		t.Fatalf("%d characters came as %d bytes: %s", LargeFileChars, len(files[0].Text), files[0].Problem())
	}
	writeFiles(t, root, map[string]string{"CLAUDE.md": text + "more", "AGENTS.md": strings.Repeat("x", MaxPromptBytes+1)})
	files = Load(t.Context(), []File{{Root: root, Name: "CLAUDE.md", Scope: "Project"}, {Root: root, Name: "AGENTS.md", Scope: "Project"}}, Imports{Dir: root})
	if got := files[0].Problem(); !strings.HasPrefix(got, "large: 40004 characters") {
		t.Errorf("large file: %q", got)
	}
	if got := files[1].Problem(); got != "only the first 200 kB of 200 kB loaded" {
		t.Errorf("cut file: %q", got)
	}
	_ = home
}
