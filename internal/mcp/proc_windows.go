//go:build windows

package mcp

import (
	"os/exec"

	"github.com/jymchng/onlybash/internal/sandbox"
)

func setProcessGroup(*exec.Cmd) {}

// killProcessGroup: npx is a script that starts another program, the server.
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process != nil && sandbox.KillGroup(cmd.Process.Pid) != nil {
		_ = cmd.Process.Kill()
	}
}
