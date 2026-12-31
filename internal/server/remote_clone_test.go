//go:build unix

package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A clone for another host that is stopped leaves neither its folder nor a
// git that goes on.
func TestStoppedCloneIsDeleted(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "done"}})
	bin := t.TempDir()
	ticks := filepath.Join(bin, "ticks")
	script := "#!/bin/sh\nmkdir -p \"$5\"\necho part > \"$5/part\"\n(while :; do echo x >> " + ticks + "; sleep 0.05; done) &\nwait\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(ticks); err == nil {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	var body remoteSpawnBody
	body.Name, body.Workspace = "big", &runtime.SpawnWorkspace{Git: &runtime.SpawnGitRepo{URL: "https://example.invalid/big.git"}}
	if dir, err := p.b.remote.prepareWorkspace(ctx, body); err == nil {
		t.Fatalf("cloned to %s", dir)
	}
	root, err := p.b.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(root, "workspaces", "*")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	size := func() int64 {
		st, err := os.Stat(ticks)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	before := size()
	time.Sleep(300 * time.Millisecond)
	if after := size(); after != before {
		t.Error("what git started goes on")
	}
}
