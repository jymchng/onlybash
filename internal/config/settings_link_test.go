package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Settings kept in another folder, as people do who share them between
// computers, stay there: the link is not replaced by a file.
func TestSettingsLinkStays(t *testing.T) {
	home, real := t.TempDir(), filepath.Join(t.TempDir(), "mine.json")
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, SettingsPath()); err != nil {
		t.Skip("no symbolic links here: ", err)
	}
	if err := SetSetting("theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(SettingsPath()); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v", err)
	}
	if b, err := os.ReadFile(real); err != nil || !strings.Contains(string(b), "dark") {
		t.Errorf("%s %v", b, err)
	}
}
