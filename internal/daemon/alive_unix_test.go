//go:build !windows

package daemon

import (
	"os/exec"
	"testing"
)

// A process that ended does not come back. Between its end and the moment its
// parent has taken note of it, it was first over, then alive once more: the
// daemon that crashed was then not recorded, and nobody was told.
func TestEndedStaysEnded(t *testing.T) {
	back := 0
	for range 30 {
		cmd := exec.Command("/bin/sh", "-c", ":")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid, waited := cmd.Process.Pid, make(chan struct{})
		for alive(pid) {
		}
		go func() { _ = cmd.Wait(); close(waited) }()
		for taken := false; !taken; {
			select {
			case <-waited:
				taken = true
			default:
			}
			if alive(pid) {
				back++
			}
		}
	}
	if back > 0 {
		t.Errorf("alive again %d times after its end", back)
	}
}
