//go:build e2e && linux

package e2e

import (
	"os/exec"
	"testing"
)

// A server that never answers holds up neither the terminal, nor the first
// answer longer than some seconds, nor the end of the daemon. MCP_TIMEOUT is
// ten minutes here: who waits for that server fails, on any machine.
func TestHangingServerHoldsNothingUp(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.env = append(w.env, "MCP_TIMEOUT=600000")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(w.exe, args...)
		cmd.Env, cmd.Dir = w.env, w.project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("onlybash %v: %v\n%s", args, err, out)
		}
	}
	run("mcp", "add", "--scope", "user", "hangs", "--", "sleep", "600")
	p := w.open(100)
	p.wait(ready)
	p.say("hi there")
	p.wait("You said: hi there")
	p.say("/exit ")
	p.wait("[exit 0]")
	run("stop")
}
