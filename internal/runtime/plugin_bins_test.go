package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A name that only reads is let through without a question, as the system's
// program is meant. A plugin's of the same name, where the system has none, is
// another program.
func TestPluginProgramIsNotTheSystems(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a mode that says what is a program")
	}
	bin, system := t.TempDir(), t.TempDir()
	put := func(dir, name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", system)
	put(system, "cat")
	put(bin, "cat")
	put(bin, "rg")
	root := t.TempDir()
	if !readOnlyCommand("rg x", root) || !readOnlyCommand("cat x", root) {
		t.Fatal("they read only")
	}
	notePluginBins([]string{bin})
	defer pluginBins.Clear()
	if readOnlyCommand("rg x", root) || readOnlyCommand("cat x | rg y", root) {
		t.Error("the plugin's rg passes for the system's")
	}
	if !readOnlyCommand("cat x", root) || !readOnlyCommand("grep x y", root) {
		t.Error("the system's cat comes first, and grep is in neither")
	}
}
