//go:build windows

package sandbox

import (
	"os/exec"
	"strconv"
)

// setProcessGroup is a no-op on Windows: taskkill /T ends a process tree.
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup ends the process and its children.
func killProcessGroup(pid int) error {
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

func processGroupAlive(int) bool { return false } // no sandbox here, so no proxy
