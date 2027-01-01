package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// What another computer sent is in OnlyBash's own folder; one of that name
// below ~/.claude is somebody else's.
func TestReceivedIsInOneFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	cfg := &Config{Workspace: t.TempDir()}
	for dir, want := range map[string]bool{".onlybash": true, ".claude": false} {
		file := filepath.Join(home, dir, "received", "x", "plan.txt")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := cfg.mayReach(file, false); got != want {
			t.Errorf("reading %s: %v", dir, got)
		}
		if cfg.mayReach(file, true) {
			t.Errorf("writing below %s is allowed", dir)
		}
	}
}
