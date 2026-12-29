//go:build unix

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A git that hangs ends /fork in time, and the daemon is not blamed for it.
func TestForkSaysThatGitIsSlow(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	defer func(d time.Duration) { forkLimit = d }(forkLimit)
	forkLimit = time.Second
	c, asked := forkServer(t)
	o := plainOpts()
	o.Client = c
	m := newModel(o)
	m.width, m.height, m.sessionID, m.history = 100, 60, "ses_1", nil
	m = settleModel(t, m, m.execCommandArgs("/fork", "go"))
	v := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	if !strings.Contains(v, "git took longer than 1s in this folder. Try again: /fork go") || strings.Contains(v, "daemon") || m.waiting != nil {
		t.Errorf("it shows:\n%s", m.View())
	}
	for what := range asked() {
		if strings.HasPrefix(what, "POST") {
			t.Errorf("it asked for %s", what)
		}
	}
}
