package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Skills of folders below count only in a trusted repository, and the person
// is told which wait.
func TestSkillsWaiting(t *testing.T) {
	r := newRepo(t)
	r.git("init", "-q")
	for _, f := range []string{
		".claude/skills/own/SKILL.md", // counts already
		"apps/web/.claude/skills/deploy/SKILL.md",
		"apps/web/.claude/skills/deploy/references/more.md",
		"apps/web/.claude/skills/notes/README.md",
		"apps/web/.claude/commands/x.md",
		"cli/.onlybash/skills/verify/SKILL.md",
		"vendor/x/.claude/skills/theirs/SKILL.md",
		"out/.claude/skills/ignored/SKILL.md",
	} {
		p := filepath.Join(r.project, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.project, ".gitignore"), []byte("out/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := SkillsWaiting(context.Background(), r.project)
	if err == nil || !strings.Contains(err.Error(), "repository: apps/web/.claude/skills/deploy, cli/.onlybash/skills/verify. To trust it: onlybash trust ") {
		t.Errorf("waiting: %v", err)
	}
	if err := SkillsWaiting(context.Background(), filepath.Join(r.project, "apps", "web")); err != nil {
		t.Errorf("started in the folder itself: %v", err)
	}
	r.trust()
	if err := SkillsWaiting(context.Background(), r.project); err != nil {
		t.Errorf("trusted: %v", err)
	}
}
