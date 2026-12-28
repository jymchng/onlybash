package config

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzSettingsFile (card #480): a settings file is read or refused, never a
// crash, and one that was read can be changed and read again.
func FuzzSettingsFile(f *testing.F) {
	f.Add([]byte(`{"model":"m","permissions":{"allow":["Bash(git *)"],"defaultMode":"plan"},"env":{"A":"b"}}`))
	f.Add([]byte(`{"providers":{"x":{"api":"openai","baseUrl":"http://127.0.0.1:1/v1","headers":{"A":"b"}}},"hooks":{"Stop":[{"matcher":"","hooks":[{"type":"command","command":"x"}]}]}}`))
	f.Add([]byte(`{"theme":3}`))
	f.Add([]byte("\xef\xbb\xbf{}"))
	f.Add([]byte(`{"model":"a","MODEL":"b","model":null}`))
	home := f.TempDir()
	f.Setenv("HOME", home)
	f.Setenv("ONLYBASH_HOME", home)
	path := filepath.Join(home, "settings.json")
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSettings(); err != nil {
			return
		}
		if err := setSettingAt(path, "theme", "light"); err != nil {
			return // it says why
		}
		s, err := LoadSettings()
		if err != nil {
			t.Fatalf("could be read, and no more after a change: %v", err)
		}
		if s.Theme != "light" {
			t.Fatalf("theme %q", s.Theme)
		}
	})
}
