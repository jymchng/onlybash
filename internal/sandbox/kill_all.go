package sandbox

import (
	"os/exec"
	"time"
)

// KillAll makes the end of cmd's context kill what the command started too,
// which would go on otherwise and hold its output open.
func KillAll(cmd *exec.Cmd) {
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd.Process.Pid) }
	cmd.WaitDelay = time.Second
}
