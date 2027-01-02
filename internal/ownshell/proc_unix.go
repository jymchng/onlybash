//go:build !windows

package ownshell

import (
	"os/exec"
	"syscall"
)

// apart keeps the terminal's ctrl+c and its end from the keeper. It stays in
// the terminal's session: sudo remembers a password for each terminal.
func apart(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
