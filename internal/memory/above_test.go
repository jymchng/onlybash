package memory

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestAbove(t *testing.T) {
	top := realDir(t)
	got := Above(top)
	if len(got) == 0 || got[len(got)-1] != filepath.Dir(top) || filepath.Dir(got[0]) == got[0] {
		t.Fatalf("%q", got)
	}
	if got := Above(filepath.VolumeName(top) + string(filepath.Separator)); len(got) != 0 {
		t.Fatalf("above the root: %q", got)
	}
}

// aboveIn loads what a start in dir gets, as "folder/name" or with why not.
func aboveIn(t *testing.T, home, dir string, im Imports) (out []string) {
	t.Helper()
	im.Dir = dir
	top, dirs := Project(dir)
	for _, l := range Load(t.Context(), Files(filepath.Join(home, ".onlybash"), home, Above(top), dirs), im) {
		name := filepath.ToSlash(l.File.Path())
		if rel, err := filepath.Rel(home, l.File.Path()); err == nil {
			name = filepath.ToSlash(rel)
		}
		if l.Why != "" {
			name += ": " + l.Why
		}
		out = append(out, l.File.Scope+" "+name)
	}
	return out
}

func TestInstructionsAbove(t *testing.T) {
	home := homeDir(t)
	put(t, home, map[string]string{
		"CLAUDE.md":                      "home",
		".claude/CLAUDE.md":              "the person's",
		".claude/rules/own.md":           "the person's rule",
		".onlybash/ONLYBASH.md":          "the person's, too",
		"work/AGENTS.md":                 "a",
		"work/CLAUDE.md":                 "w @more.md",
		"work/CLAUDE.local.md":           "l",
		"work/more.md":                   "more",
		"work/.claude/rules/r.md":        "a rule",
		"work/repo/.git/HEAD":            "ref: refs/heads/main",
		"work/repo/CLAUDE.md":            "r",
		"work/repo/apps/web/ONLYBASH.md": "s",
		"work/plain/CLAUDE.md":           "p",
	})
	own := []string{"User .claude/CLAUDE.md", "User .claude/rules/own.md", "User .onlybash/ONLYBASH.md", "Project CLAUDE.md", "Project work/AGENTS.md", "Project work/CLAUDE.md"}
	for dir, last := range map[string][]string{"work/repo/apps/web": {"Project work/repo/CLAUDE.md", "Project work/repo/apps/web/ONLYBASH.md"}, "work/plain": {"Project work/plain/CLAUDE.md"}} {
		dir := filepath.Join(home, filepath.FromSlash(dir))
		for _, tc := range []struct {
			im  Imports
			why string
		}{{Imports{}, ": " + ImportOutside}, {Imports{Declined: true}, ": " + ImportDeclined}, {Imports{Outside: true}, ""}} {
			want := slices.Concat(own, []string{"Project work/more.md" + tc.why, "Project work/.claude/rules/r.md" + tc.why, "Project work/CLAUDE.local.md"}, last)
			if got := aboveIn(t, home, dir, tc.im); !slices.Equal(got, want) {
				t.Errorf("%s (%s):\n%s\nwant\n%s", dir, tc.why, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
	}
}

// Above the home folder only what nobody else can write counts, and none of
// it is read otherwise.
func TestInstructionsAboveOfOthers(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	put(t, root, map[string]string{"CLAUDE.md": "all", "team/CLAUDE.md": "@../secret.md", "team/.claude/CLAUDE.md": "in", "secret.md": "s", "team/x/CLAUDE.md": "x"})
	load := func() string {
		return strings.ReplaceAll(strings.Join(aboveIn(t, home, filepath.Join(root, "team", "x"), Imports{Outside: true}), "\n"), aboveShared, "no")
	}
	list := func(names ...string) string {
		for i, n := range names {
			rel, _ := filepath.Rel(home, root)
			names[i] = "Project " + filepath.ToSlash(rel) + "/" + n
		}
		return strings.Join(names, "\n")
	}
	none := list("CLAUDE.md: no", "team/CLAUDE.md: no", "team/.claude/CLAUDE.md: no", "team/x/CLAUDE.md")
	if runtime.GOOS == "windows" {
		if got := load(); got != none {
			t.Errorf("%s", got)
		}
		return
	}
	mode := func(name string, m os.FileMode) {
		t.Helper()
		if err := os.Chmod(filepath.Join(root, name), m); err != nil {
			t.Fatal(err)
		}
	}
	mode("", 0o755)
	mode("team", 0o755)
	mode("team/.claude", 0o755)
	if got, want := load(), list("CLAUDE.md", "team/CLAUDE.md", "secret.md", "team/.claude/CLAUDE.md", "team/x/CLAUDE.md"); got != want {
		t.Errorf("the person's own:\n%s\nwant\n%s", got, want)
	}
	mode("CLAUDE.md", 0o666)    // the file
	mode("team/.claude", 0o777) // a folder in the folder
	if got, want := load(), list("CLAUDE.md: no", "team/CLAUDE.md", "secret.md", "team/.claude/CLAUDE.md: no", "team/x/CLAUDE.md"); got != want {
		t.Errorf("a file for all:\n%s\nwant\n%s", got, want)
	}
	mode("", 0o1777) // as /tmp
	mode("team", 0o777)
	if got := load(); got != none {
		t.Errorf("folders for all:\n%s\nwant\n%s", got, none)
	}
}
