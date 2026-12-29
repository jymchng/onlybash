package skills

import (
	"path/filepath"
	"strings"
	"testing"
)

// A skill made for Claude Code keeps its name, and all of the description that
// Claude Code lists.
func TestNamesAndDescriptionsOfClaudeCode(t *testing.T) {
	t.Parallel()
	user := t.TempDir()
	dir := filepath.Join(user, ".claude", "skills")
	for _, name := range []string{"Code_Review", "node.js", "my--skill"} {
		writeSkill(t, dir, name, "---\ndescription: "+strings.Repeat("d", 2000)+"\n---\nDo it.\n")
	}
	for _, name := range []string{"a b", "x..y", "-x", "a__b"} {
		writeSkill(t, dir, name, "---\ndescription: x\n---\nDo it.\n")
	}
	got, problems := Discover(Roots("", user, ""))
	if len(got) != 3 || len(problems) != 4 {
		t.Fatalf("%d skills, problems %v", len(got), problems)
	}
	for _, sk := range got {
		if len(sk.Description) != MaxListed {
			t.Errorf("%s: %d characters", sk.Name, len(sk.Description))
		}
		if _, _, ok := Invoked(got, "/"+sk.Name+" now"); !ok {
			t.Errorf("/%s runs nothing", sk.Name)
		}
	}
}

// A name in any alphabet, typed as one character where the file's name has two.
func TestNamesInOtherAlphabets(t *testing.T) {
	t.Parallel()
	user := t.TempDir()
	dir := filepath.Join(user, ".claude", "skills")
	want := map[string]string{"pru\u0308fen": "pr\u00fcfen", "\u62a5\u544a": "\u62a5\u544a", "\u043e\u0442\u0447\u0451\u0442-2": "\u043e\u0442\u0447\u0451\u0442-2"}
	for folder := range want {
		writeSkill(t, dir, folder, "---\ndescription: x\n---\nDo it.\n")
	}
	for _, name := range []string{"zero\u200bwidth", "icon\ue0b0", "\u202eturned", "no\u00a0break", "\u0308mark"} {
		writeSkill(t, dir, name, "---\ndescription: x\n---\nDo it.\n")
	}
	got, problems := Discover(Roots("", user, ""))
	if len(got) != len(want) || len(problems) != 5 {
		t.Fatalf("%d skills, problems %q", len(got), problems)
	}
	for folder, name := range want {
		for _, typed := range []string{folder, name} {
			if sk, args, ok := Invoked(got, "/"+typed+" now"); !ok || sk.Name != name || args != "now" {
				t.Errorf("/%s: %q, %q, %v", typed, sk.Name, args, ok)
			}
		}
	}
}
