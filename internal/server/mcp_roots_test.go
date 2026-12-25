package server

import (
	"path/filepath"
	"reflect"
	"testing"
)

// MCP servers hear of the project's folder and those added to it, and of none
// (not of the home folder either) without a project.
func TestRootsFor(t *testing.T) {
	dir, extra := t.TempDir(), t.TempDir()
	md := map[string]string{ProjectDirKey: dir, "add_dirs": extra + "\n" + dir + "\nrelative"}
	if got, want := rootsFor(dir, md), []string{dir, filepath.Clean(extra)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := rootsFor("", map[string]string{}); len(got) != 0 {
		t.Errorf("without a project: %v", got)
	}
}
