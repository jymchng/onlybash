package remote

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A host whose shell writes without end filled the memory of this computer for
// as long as a connection may take.
func TestSSHHostWritesWithoutEnd(t *testing.T) {
	f := newSSHFixture(t)
	stub := filepath.Join(t.TempDir(), "ssh")
	// #nosec G306 -- a script to run
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexec yes something\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetSSHCommand(stub))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	out, err := f.reg.run(ctx, f.hosts["gpu"], "true")
	if err == nil || !strings.Contains(err.Error(), "sent more than 1024 KB") || out != "" || ctx.Err() != nil {
		t.Fatalf("%d bytes, %v (time over: %v)", len(out), err, ctx.Err())
	}
}

func TestShort(t *testing.T) {
	if got := short("v0.8.208"); got != "v0.8.208" {
		t.Error(got)
	}
	if got := short(strings.Repeat("ü", 5000)); len([]rune(got)) != 101 {
		t.Errorf("%d", len([]rune(got)))
	}
}
