package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

// The project's file is replaced as a whole, so a full disk cannot cut it:
// another name for the old file still has all of it.
func TestProjectFileIsReplacedAsAWhole(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, ProjectFile), filepath.Join(dir, "other")
	const was = `{"mcpServers": {"a": {"command": "x"}}}`
	if err := os.WriteFile(path, []byte(was), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, other); err != nil {
		t.Skip("no hard links here: ", err)
	}
	if err := WriteProjectFile(dir, "b", &ServerConfig{Command: "y"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != was {
		t.Errorf("the old file was written over: %s %v", b, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) == was {
		t.Errorf("%s %v", got, err)
	}
	fi, err := os.Stat(path)
	was2, err2 := os.Stat(other)
	if err != nil || err2 != nil || fi.Mode() != was2.Mode() {
		t.Errorf("mode %v, was %v", fi.Mode(), was2.Mode())
	}
}
