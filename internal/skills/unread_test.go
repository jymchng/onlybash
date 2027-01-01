package skills

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// link makes a symbolic link, or skips where the system does not let a test.
func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Skip("no symbolic links here:", err)
	}
}

func put(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A folder that gives no skill, or one without instructions, is named with
// the reason and what to do (card #541).
func TestAFolderWithoutASkillSaysWhy(t *testing.T) {
	t.Parallel()
	const fine = "---\ndescription: d\n---\nDo it.\n"
	for name, c := range map[string]struct {
		make  func(t *testing.T, dir string) // dir is skills/x, which is not there yet
		says  []string
		found bool // it is a skill all the same
	}{
		"a link to nothing": {func(t *testing.T, dir string) { link(t, filepath.Join("..", "nowhere"), dir) },
			[]string{"link to " + filepath.Join("..", "nowhere"), "not there", "remove the link"}, false},
		"a link in a circle": {func(t *testing.T, dir string) { link(t, "x", dir) },
			[]string{"link"}, false},
		"SKILL.md is a link to nothing": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "a.txt"), "")
			link(t, "gone.md", filepath.Join(dir, FileName))
		}, []string{"SKILL.md: a link to gone.md", "not there"}, false},
		"no SKILL.md": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, "README.md"), "x") },
			[]string{"no SKILL.md in this folder"}, false},
		"an empty folder": {func(t *testing.T, dir string) { _ = os.MkdirAll(dir, 0o755) },
			[]string{"no SKILL.md in this folder"}, false},
		"too long": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, FileName), strings.Repeat("x\n", maxDocument))
		},
			[]string{"2048 KiB", "at most 1024 KiB", "files beside it"}, false},
		"SKILL.md is a folder": {func(t *testing.T, dir string) { _ = os.MkdirAll(filepath.Join(dir, FileName), 0o755) },
			[]string{"not a file"}, false},
		"a header without an end": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, FileName), "---\ndescription: d\nDo it.\n") },
			[]string{"unterminated YAML frontmatter", "a line --- below"}, false},
		"an empty file": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, FileName), "\n") },
			[]string{"nothing in it", "Write"}, false},
		"only a header": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, FileName), "---\ndescription: d\n---\n\n") },
			[]string{"no instructions below the header"}, true},
		"a header after an empty line": {func(t *testing.T, dir string) { put(t, filepath.Join(dir, FileName), "\n"+fine) },
			[]string{"the header is not read", "first line"}, true},
		"a header without a field": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, FileName), "---\ndescription = d\n---\nDo it.\n")
		},
			[]string{"no field in the header can be read", "name: value"}, true},
		"longer than what is loaded": {func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, FileName), fine+strings.Repeat("x\n", MaxBodyBytes))
		},
			[]string{"longer than 256 KiB", "left out"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			writeSkill(t, filepath.Join(home, "skills"), "good", fine)
			dir := filepath.Join(home, "skills", "x")
			c.make(t, dir)
			found, problems := Discover(Roots(home, ""))
			if _, ok := Find(found, "x"); ok != c.found || len(problems) != 1 {
				t.Fatalf("a skill: %v; problems %q", ok, problems)
			}
			for _, want := range append(c.says, dir) {
				if !strings.Contains(problems[0].Error(), want) {
					t.Errorf("%q is not in %q", want, problems[0])
				}
			}
			if _, ok := Find(found, "good"); !ok {
				t.Error("it hides the good one")
			}
		})
	}
}

// Claude Code 2.1.355 does not load skill.md on Linux either, and says nothing.
func TestTheFileNameInOtherLetters(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, "skills", "x")
	put(t, filepath.Join(dir, "skill.md"), "Do it.")
	if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
		t.Skip("this disk takes skill.md for SKILL.md")
	}
	found, problems := Discover(Roots(home, ""))
	if len(found) != 0 || len(problems) != 1 || !strings.Contains(problems[0].Error(), "skill.md must be called SKILL.md") {
		t.Errorf("%+v %q", found, problems)
	}
}

func TestASkillThatMayNotBeRead(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("everything can be read here")
	}
	for _, folder := range []bool{false, true} {
		home := t.TempDir()
		dir := writeSkill(t, filepath.Join(home, "skills"), "x", "Do it.")
		shut := filepath.Join(dir, FileName)
		if folder {
			shut = dir
		}
		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		_, problems := Discover(Roots(home, ""))
		_ = os.Chmod(shut, 0o700)
		if len(problems) != 1 || !errors.Is(problems[0], os.ErrPermission) || !strings.Contains(problems[0].Error(), dir) || !strings.Contains(problems[0].Error(), "the right to read") {
			t.Errorf("folder %v: %q", folder, problems)
		}
	}
}

// What is no skill by design is not named: the layout of a real
// ~/.claude/skills, where Claude Code keeps those of an account in synced.
func TestFoldersThatAreNoSkillsByDesign(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := filepath.Join(home, "skills")
	for _, f := range []string{
		"README.md", ".DS_Store", ".git/config", "_shared/words.md",
		"synced/1_2/pdf/SKILL.md", "synced/1_2/manifest.json",
		"group/one/SKILL.md", "group/README.md", // folders of skills
		"clone/README.md", "clone/skills/one/SKILL.md",
		"parts/scripts/run.sh", // only folders in it
	} {
		put(t, filepath.Join(root, filepath.FromSlash(f)), "x")
	}
	put(t, filepath.Join(home, "elsewhere", "linked", FileName), "Linked.\n\nDo it.")
	link(t, filepath.Join("..", "elsewhere", "linked"), filepath.Join(root, "linked"))
	found, problems := Discover(Roots(home, ""))
	if len(problems) != 0 || len(found) != 1 || found[0].Name != "linked" {
		t.Errorf("%+v %q", found, problems)
	}
	empty := filepath.Join(home, "other")
	for _, name := range []string{"synced", "Synced"} {
		_ = os.MkdirAll(filepath.Join(empty, "skills", name), 0o755)
	}
	if _, problems := Discover(Roots(empty, "")); len(problems) != 0 {
		t.Errorf("synced: %q", problems)
	}
}

// A command's file that is a link to nothing is named in the same words.
func TestACommandThatIsALinkToNothing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	put(t, filepath.Join(home, "commands", "fine.md"), "Do it.")
	link(t, "gone.md", filepath.Join(home, "commands", "x.md"))
	found, problems := Discover(Roots(home, ""))
	if len(found) != 1 || len(problems) != 1 || !slices.ContainsFunc(problems, func(err error) bool { return strings.Contains(err.Error(), "a link to gone.md") }) {
		t.Errorf("%+v %q", found, problems)
	}
}
