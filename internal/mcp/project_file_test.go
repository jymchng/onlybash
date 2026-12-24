package mcp

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The project's file is replaced as a whole, so a full disk cannot cut it:
// who has the old one open still reads all of it.
func TestProjectFileIsReplacedAsAWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file is written in place on Windows; see internal/disk")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ProjectFile)
	const was = `{"mcpServers": {"a": {"command": "x"}}}`
	if err := os.WriteFile(path, []byte(was), 0o640); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	if err := WriteProjectFile(dir, "b", &ServerConfig{Command: "y"}); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(old); err != nil || string(b) != was {
		t.Errorf("the old file was written over: %s %v", b, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) == was {
		t.Errorf("%s %v", got, err)
	}
	before, _ := old.Stat()
	if fi, err := os.Stat(path); err != nil || fi.Mode() != before.Mode() {
		t.Errorf("mode %v, was %v", fi.Mode(), before.Mode())
	}
}
