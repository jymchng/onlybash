//go:build !windows

package tui

import (
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

// isTerminalFd reports whether fd is a terminal.
func isTerminalFd(fd uintptr) bool { return term.IsTerminal(fd) }

// waitReadable blocks until fd has input to read or wait passes, and reports
// whether input is ready.
func waitReadable(fd uintptr, wait time.Duration) bool {
	ms := int(wait / time.Millisecond)
	if ms < 1 {
		ms = 1
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, ms)
	return err == nil && n > 0 && fds[0].Revents&unix.POLLIN != 0
}
