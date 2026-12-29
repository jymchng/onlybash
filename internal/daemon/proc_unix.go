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
// or older never does. Only Linux tells it of any program; elsewhere it is
// known of one that this program started, or was before /restart.
func ended(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		var how syscall.WaitStatus
		got, _ := syscall.Wait4(pid, &how, syscall.WNOHANG, nil)
		return got == pid
	}
	return overIn(b)
}

// overIn reads /proc/PID/stat: Z waits for its parent to ask, and X is the
// moment in which the parent does, when a signal still finds the process.
func overIn(stat []byte) bool {
	_, state, _ := strings.Cut(string(stat[bytes.LastIndexByte(stat, ')')+1:]), " ")
	return state != "" && strings.ContainsRune("ZXx", rune(state[0]))
}

func terminate(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGTERM)
}
