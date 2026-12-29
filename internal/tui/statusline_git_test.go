package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A git that does not answer took all the time that a status line has, and
// nothing was shown.
func TestStatusLineWithASlowGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the slow git is a shell script")
	}
	was := gitWait
	gitWait = 200 * time.Millisecond
	t.Cleanup(func() { gitWait = was })
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	m := newModel(plainOpts())
	m.opts.StatusLine.Command = "echo here"
	start := time.Now()
	next, _ := m.Update(m.refreshStatusLine()())
	if got := next.(model).statusText; got != "here" || time.Since(start) > 8*time.Second {
		t.Errorf("%q after %v", got, time.Since(start))
	}
}
