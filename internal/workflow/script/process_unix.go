//go:build unix

package script

import (
	"os"
	"os/exec"
	"syscall"
)

// confine gives the engine a process group of its own, so that all of it can
// be ended.
func confine(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(p *os.Process) { _ = syscall.Kill(-p.Pid, syscall.SIGKILL) }
