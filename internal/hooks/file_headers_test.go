package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /hooks and `onlybash hooks list` name the hooks of skill and agent files
// with the file, those that cannot be read too.
func TestFileHooksAreListed(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	write := func(text string, path ...string) {
		p := filepath.Join(path...)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const hook = "hooks:\n  Stop:\n    - hooks:\n        - {type: command, command: \"echo hi\", once: true}\n"
	write("---\ndescription: d\n"+hook+"---\nx", home, ".claude", "skills", "mine", "SKILL.md")
	write("---\ndescription: d\nhooks:\n  Stop: &x\n---\nx", project, ".claude", "commands", "bad.md")
	write("---\nname: rev\ndescription: d\n"+hook+"---\nx", project, ".claude", "agents", "rev.md")
	write("---\ndescription: d\n---\nx", project, ".claude", "skills", "none", "SKILL.md")
	set := LoadAll(project)
	var got []string
	for _, s := range set.Sources {
		got = append(got, s.Kind+" "+s.Name+" "+s.Scope+" "+s.Label()+" "+string(s.Status))
	}
	want := "skill bad project .claude/commands/bad.md unreadable\nskill mine user ~/.claude/skills/mine/SKILL.md not_approved\nagent rev project .claude/agents/rev.md not_approved"
	if strings.Join(got, "\n") != want {
		t.Fatalf("%s", strings.Join(got, "\n"))
	}
	mine := set.Find("~/.claude/skills/mine/SKILL.md", project)
	if mine == nil || set.Find(filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"), project) != mine || set.Find(".claude/agents/rev.md", project) != &set.Sources[2] || set.Find("SKILL.md", project) != nil {
		t.Fatal("Find")
	}
	text := strings.Join(Describe(*mine), "\n")
	for _, s := range []string{"In the skill mine: from its first use", "echo hi", "once: not again"} {
		if !strings.Contains(text, s) {
			t.Errorf("no %q in\n%s", s, text)
		}
	}
	if !strings.HasPrefix(ApproveCommand(*mine), "onlybash hooks approve --file ") || !strings.Contains(ApproveCommand(*mine), "SKILL.md") {
		t.Error(ApproveCommand(*mine))
	}
	// disableAllHooks counts for them as for the person's own.
	write(`{"disableAllHooks":true}`, home, ".onlybash", "settings.json")
	for _, s := range LoadAll(project).Sources {
		if s.Status != StatusDisabled && s.Status != StatusUnreadable {
			t.Errorf("%s: %s", s.Label(), s.Status)
		}
	}
}
