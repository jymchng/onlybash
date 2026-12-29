//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

// A protected file in a writable folder: a command cannot write or replace it;
// when a program outside does while the command runs, that is told, and the
// next command has a cover again.
func TestCoverIsLost(t *testing.T) {
	var file string
	var told []string
	b := newBox(t, 0, func(r string, c *Confinement) {
		file = r + "/ws/kept"
		if err := os.WriteFile(file, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		c.DenyWrite = append(c.DenyWrite, file)
	})
	b.Local.policy.Replaced = func(paths []string) { told = append(told, paths...) }
	run := func(command string) *ExecResult {
		t.Helper()
		told = nil
		res, err := b.Exec(context.Background(), ExecRequest{Command: command})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	const tries = "echo theirs > kept; echo theirs > new; mv -f new kept; rm -f kept; "
	if run(tries); told != nil {
		t.Errorf("a command alone: %v", told)
	}
	if data, _ := os.ReadFile(file); string(data) != "mine" {
		t.Errorf("a command wrote %q", data)
	}
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := os.Stat(file + ".started"); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		err := os.WriteFile(file+".new", []byte("mine again"), 0o600)
		if err == nil {
			err = os.Rename(file+".new", file)
		}
		done <- err
	}()
	run(": > kept.started; for i in $(seq 200); do grep -q again kept && break; sleep 0.05; done")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(told, []string{file}) {
		t.Errorf("replaced outside: told %v", told)
	}
	if run(tries); told != nil {
		t.Errorf("the next command: %v", told)
	}
	if data, _ := os.ReadFile(file); string(data) != "mine again" {
		t.Errorf("the next command wrote %q", data)
	}
}
