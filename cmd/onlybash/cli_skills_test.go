package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The list has commands and skills of the repository's top folder, and one
// file that cannot be used is named without hiding the rest.
func TestSkillsListsCommands(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	top := t.TempDir()
	for file, text := range map[string]string{
		".git/HEAD":                             "ref: refs/heads/main\n",
		".claude/commands/fixit.md":             "Fix $ARGUMENTS\n",
		".claude/commands/frontend/part.md":     "---\ndescription: Make a part\n---\nx\n",
		".claude/commands/broken.md":            "---\ndescription: no end\n",
		".claude/skills/plain/SKILL.md":         "No header here\n",
		"pkg/a/.onlybash/commands/near.md":      "The near one\n",
		"pkg/a/deeper/.claude/commands/down.md": "Not from here\n",
	} {
		p := filepath.Join(top, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(top, "pkg", "a"))
	var out, errOut bytes.Buffer
	if code := runSkills(nil, &out, &errOut); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	var got []string
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		got = append(got, strings.Join(strings.Fields(l), " "))
	}
	want := "/fixit project Fix $ARGUMENTS\n/frontend:part project Make a part\n/near project The near one\n/plain project No header here"
	if g := strings.Join(got, "\n"); g != want {
		t.Errorf("got:\n%s\nwant:\n%s", g, want)
	}
	if e := errOut.String(); strings.Count(e, "warning:") != 1 || !strings.Contains(e, "broken.md: unterminated") {
		t.Errorf("warnings: %s", e)
	}
}
