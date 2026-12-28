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
