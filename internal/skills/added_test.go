package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #466: what folders of --add-dir bring comes after what is there, a
// skill of a taken name with its folder's name before it, a command not at all.
func TestWithAdded(t *testing.T) {
	top := t.TempDir()
	write := func(name string) {
		p := filepath.Join(top, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\ndescription: d\n---\nx"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"shop", "a/my cli", "b/my cli"} {
		write(f + "/.claude/skills/verify/SKILL.md")
		write(f + "/.claude/commands/build.md")
	}
	write("a/my cli/.onlybash/skills/lint/SKILL.md")
	write("a/my cli/.claude/commands/only.md")
	own, _ := Discover(Roots("", "", filepath.Join(top, "shop")))
	a, b := filepath.Join(top, "a", "my cli"), filepath.Join(top, "b", "my cli")
	got, problems := WithAdded(own, []string{a, b, filepath.Join(top, "shop")})
	want := map[string]string{"verify": "", "build": "", "lint": a, "only": a, "my-cli:verify": a, "b/my-cli:verify": b}
	if len(problems) != 0 || len(got) != len(want) {
		t.Errorf("%+v %v", got, problems)
	}
	for _, s := range ApplyOverrides(got, map[string]string{"verify": ModeOff}) {
		if s.Enabled() == strings.HasSuffix(s.Name, "verify") {
			t.Errorf("%s: %q", s.Name, s.Mode)
		}
	}
	for _, s := range got {
		if from, ok := want[s.Name]; !ok || s.Added != from || s.Scope != ScopeProject {
			t.Errorf("%s: %q %s", s.Name, s.Added, s.Scope)
		}
	}
}
