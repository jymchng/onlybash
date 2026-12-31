//go:build unix

package main

import "golang.org/x/sys/unix"

// typedWaits reports whether a line was typed on the terminal and not read.
func typedWaits(fd uintptr) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 0)
	return err == nil && n > 0 && fds[0].Revents&unix.POLLIN != 0
}
