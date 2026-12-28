//go:build !windows

package daemon

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// Asked again: when its parent takes note of the end between the first two
	// looks, the second finds no process, which says nothing.
	return p.Signal(syscall.Signal(0)) == nil && !ended(pid) && p.Signal(syscall.Signal(0)) == nil
}

// ended reports a process that is over but still has its id, because the
// program that started it has not asked for its exit: a terminal of v0.8.161
// or older never does. Only Linux tells.
func ended(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, state, _ := strings.Cut(string(b[bytes.LastIndexByte(b, ')')+1:]), " ")
	return strings.HasPrefix(state, "Z")
}

func terminate(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGTERM)
}
