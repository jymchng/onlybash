//go:build !windows

package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #479: files that `sudo onlybash` left are named, with the way out.
func TestFilesOfAnotherOwner(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may use every file")
	}
	m := Manager{Home: t.TempDir()}
	log := filepath.Join(m.Home, "daemon.log")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	other := os.Getuid() + 1 // so that everything here is somebody else's
	if err := m.notMine(other); err != nil {
		t.Errorf("a file that can be used: %v", err)
	}
	if err := os.Chmod(log, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.notMine(other); err == nil || !strings.Contains(err.Error(), log+" belongs to ") || !strings.Contains(err.Error(), "sudo chown -R ") {
		t.Errorf("%v", err)
	}
	if err := m.notMine(os.Getuid()); err != nil {
		t.Errorf("my own: %v", err)
	}
}
