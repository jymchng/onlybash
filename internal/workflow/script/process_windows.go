package script

import (
	"os"
	"os/exec"
)

func confine(*exec.Cmd) {}

// killGroup: the engine starts no other process.
func killGroup(p *os.Process) { _ = p.Kill() }
