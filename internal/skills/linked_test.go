package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files of a linked skill are those behind the link (card #541): of
// ~/.claude/skills/x -> ../../.agents/skills/x the model was told only ".".
func TestFilesOfALinkedSkill(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	real := filepath.Join(home, ".agents", "skills", "x")
	for _, f := range []string{"SKILL.md", "references/a.md", "scripts/run.sh", ".git/config"} {
		put(t, filepath.Join(real, filepath.FromSlash(f)), "Do it.")
	}
	put(t, filepath.Join(home, "secret", "key.txt"), "no")
	link(t, filepath.Join(home, "secret"), filepath.Join(real, "out")) // named as a link, never walked
	link(t, ".", filepath.Join(real, "round"))
	_ = os.MkdirAll(filepath.Join(home, ".claude", "skills"), 0o755)
	link(t, filepath.Join("..", "..", ".agents", "skills", "x"), filepath.Join(home, ".claude", "skills", "x"))
	found, problems := Discover(Roots("", home))
	if len(found) != 1 || len(problems) != 0 {
		t.Fatalf("%+v %q", found, problems)
	}
	if got := strings.Join(found[0].Files(), " "); got != "out references/a.md round scripts/run.sh" {
		t.Errorf("files: %q", got)
	}
	if text, err := found[0].ReadFile("references/a.md"); err != nil || text != "Do it." {
		t.Errorf("%q %v", text, err)
	}
	if _, err := found[0].ReadFile("out/key.txt"); err == nil {
		t.Error("a link led out of the skill")
	}
}

// A project's link to a folder elsewhere does not list what is there.
func TestFilesOfAProjectsLinkOutOfIt(t *testing.T) {
	t.Parallel()
	top, other := t.TempDir(), t.TempDir()
	put(t, filepath.Join(other, FileName), "---\ndescription: d\n---\nDo it.")
	put(t, filepath.Join(other, "private.txt"), "x")
	put(t, filepath.Join(top, "shared", FileName), "---\ndescription: d\n---\nDo it.")
	put(t, filepath.Join(top, "shared", "more.md"), "x")
	_ = os.MkdirAll(filepath.Join(top, ".claude", "skills"), 0o755)
	link(t, other, filepath.Join(top, ".claude", "skills", "out"))
	link(t, filepath.Join("..", "..", "shared"), filepath.Join(top, ".claude", "skills", "in"))
	found, _ := Discover(Roots("", "", top))
	if len(found) != 2 {
		t.Fatalf("%+v", found)
	}
	for _, sk := range found {
		want := map[string]string{"in": "more.md", "out": ""}[sk.Name]
		if got := strings.Join(sk.Files(), " "); got != want {
			t.Errorf("%s: %q, want %q", sk.Name, got, want)
		}
	}
}
