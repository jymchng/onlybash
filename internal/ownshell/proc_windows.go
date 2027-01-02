package ownshell

import (
	"os/exec"
	"syscall"
)

// apart keeps the terminal's ctrl+c and its end from the keeper:
// CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW, as the daemon.
func apart(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000200 | 0x08000000}
}
