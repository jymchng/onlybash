package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #542: config check names an instruction file that is not loaded, and
// says nothing about a link of the person's own that is.
func TestConfigCheckNamesInstructionsNotLoaded(t *testing.T) {
	home, project := configHome(t)
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	for name, text := range map[string]string{filepath.Join(user, "mine.md"): "mine", filepath.Join(home, "settings.json"): "{}"} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(user, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	for at, target := range map[string]string{filepath.Join(user, ".claude", "CLAUDE.md"): "mine.md", filepath.Join(project, "AGENTS.md"): "mine.md"} {
		if err := os.Symlink(filepath.Join(user, target), at); err != nil {
			t.Skip(err)
		}
	}
	_, out, _ := run("config", "check")
	if strings.Contains(out, "CLAUDE.md") || strings.Count(out, "AGENTS.md: not loaded: a link") != 1 {
		t.Errorf("%s", out)
	}
}
