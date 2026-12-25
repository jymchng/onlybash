package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoopPrompt(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	write := func(dir, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".claude", "loop.md"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{}
	if got := loopPrompt(cfg, project, "5m check CI"); !strings.HasSuffix(got, "\n5m check CI") || !strings.Contains(got, "the prompt without the interval") {
		t.Errorf("%s", got)
	}
	if got := loopPrompt(cfg, project, ""); !strings.HasSuffix(got, loopDefault) {
		t.Errorf("%s", got)
	}
	write(project, "FROM THE PROJECT")
	if got := loopPrompt(cfg, project, "now"); got != loopDefault {
		t.Errorf("an untrusted project's loop.md: %s", got)
	}
	write(home, "MY OWN"+strings.Repeat("x", 30_000))
	if got := loopPrompt(cfg, project, "15m"); !strings.Contains(got, `"/loop now"`) || !strings.Contains(got, "\n15m\nMY OWN") || len(got) > maxLoopFile+2_000 {
		t.Errorf("%d bytes: %.900s", len(got), got)
	}
	cfg.ProjectTrusted = true
	if got := loopPrompt(cfg, project, "now"); got != "FROM THE PROJECT" {
		t.Errorf("%s", got)
	}
}
