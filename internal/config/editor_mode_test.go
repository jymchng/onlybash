package config

import (
	"os"
	"path/filepath"
	"testing"
)

// PRD-079: editorMode counts in any file, vimInsertModeRemaps in the user's
// and the managed one only, as in Claude Code.
func TestEditorMode(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(project)
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := LoadSettings(); err != nil || st.EditorMode != "" {
		t.Fatalf("default %q %v", st.EditorMode, err)
	}
	write(SettingsPath(), `{"editorMode":"vim","askUserQuestionTimeout":"5m","vimInsertModeRemaps":{"jj":"<Esc>"},"statusLine":{"command":"x","hideVimModeIndicator":true}}`)
	write(filepath.Join(project, ".onlybash", "settings.json"), `{"editorMode":"normal","askUserQuestionTimeout":"60s","vimInsertModeRemaps":{"kk":"<Esc>"}}`)
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.EditorMode != "normal" || len(st.VimInsertModeRemaps) != 1 || st.VimInsertModeRemaps["jj"] != "<Esc>" || !st.StatusLine.HideVimModeIndicator {
		t.Fatalf("mode %q, remaps %v, status line %+v", st.EditorMode, st.VimInsertModeRemaps, st.StatusLine)
	}
	if st.AskUserQuestionTimeout != "5m" {
		t.Errorf("a repository sets how long questions wait: %q", st.AskUserQuestionTimeout)
	}
	if len(IgnoredKeys()) != 0 {
		t.Fatalf("ignored %v", IgnoredKeys())
	}
}
