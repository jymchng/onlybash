package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /init names /import when Codex or Gemini CLI has something new, and only then.
func TestInitOffersImport(t *testing.T) {
	home, own := t.TempDir(), t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "CODEX_HOME": "", "GEMINI_CLI_HOME": "", "CLAUDE_CONFIG_DIR": "", "ONLYBASH_HOME": own,
		"ONLYBASH_MANAGED_SETTINGS": filepath.Join(own, "none.json")} {
		t.Setenv(k, v)
	}
	o := plainOpts()
	o.Workspace = t.TempDir()
	said := func() string {
		m := newModel(o)
		m.width, m.height = 100, 40
		m.execCommandArgs("/init", "")
		return strings.Join(m.history, "")
	}
	if s := said(); !strings.Contains(s, "/init") || strings.Contains(s, "/import") {
		t.Errorf("with nothing to bring over:\n%s", s)
	}
	for _, f := range []string{".codex/prompts/a.md", ".codex/prompts/b.md", ".cursor/commands/c.md"} {
		p := filepath.Join(home, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := said()
	if !strings.Contains(s, "2 things set up for OpenAI Codex can come along: /import codex") || strings.Contains(s, "cursor") || strings.Contains(s, "gemini") {
		t.Errorf("two prompts of Codex:\n%s", s)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"editorMode":"vim"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s = said(); !strings.Contains(s, "1 thing set up for Claude Code can come along: /import claude") {
		t.Errorf("a setting of Claude Code:\n%s", s)
	}
	o.RemoteServer = true
	if s = said(); strings.Contains(s, "/import") {
		t.Errorf("another computer:\n%s", s)
	}
}
