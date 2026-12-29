package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/remote/sshtest"
)

// On a slow line the way to the host takes longer than a request may: it goes
// on without the request, and the next one finds it.
func TestSlowHostConnectsAcrossRequests(t *testing.T) {
	f := newSSHFixture(t)
	stub := filepath.Join(t.TempDir(), "ssh")
	// #nosec G306 -- a script to run
	if err := os.WriteFile(stub, []byte(strings.Replace(sshtest.Script, "#!/bin/sh\n", "#!/bin/sh\nsleep 0.5\n", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	f.reg.now = time.Now
	t.Cleanup(SetSSHCommand(stub))
	ask := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		_, err := f.reg.ClientContext(ctx, "gpu")
		return err
	}
	if err := ask(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the first request: %v", err)
	}
	for end := time.Now().Add(30 * time.Second); ask() != nil; {
		if time.Now().After(end) {
			t.Fatal("no request ever reaches the host")
		}
	}
	f.reg.Close()
	if n := f.reg.Tunnels(); len(n) != 0 {
		t.Errorf("open after Close: %v", n)
	}
}
