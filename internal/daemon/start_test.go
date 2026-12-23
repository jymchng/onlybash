package daemon

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Card #209: a daemon that refuses to start is not waited for, and the person
// reads why.
func TestConnectSaysWhyTheDaemonDidNotStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "onlybash")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho 'onlybash server: written by a newer onlybash' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err := Manager{Home: dir, Exe: exe}.Connect(t.Context(), "test")
	if err == nil || !strings.Contains(err.Error(), "did not start: written by a newer onlybash (log: ") {
		t.Fatalf("%v", err)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("waited %v", d)
	}
}
