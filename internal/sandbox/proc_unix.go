//go:build unix

package sandbox

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts the child in its own process group so a timeout can
// kill grandchildren too.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Start starts cmd; over is called when it has ended. Only Windows needs more.
func Start(cmd *exec.Cmd) (over func(), err error) { return func() {}, cmd.Start() }

// processGroupAlive reports whether a process of pid's group is left.
func processGroupAlive(pid int) bool { return syscall.Kill(-pid, 0) == nil }

// killProcessGroup kills the whole process group led by pid.
//
//go:noinline
func killProcessGroup(pid int) error {
	return syscall.Kill(-pid, syscall.SIGKILL)
}
