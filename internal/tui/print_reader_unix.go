//go:build !windows

package tui

import (
	"context"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const brokenPipe = syscall.EPIPE

// readerLeft waits until the other end of the pipe or socket f is closed, or
// until ctx ends. It is false for anything else, such as a file.
func readerLeft(ctx context.Context, f *os.File) bool {
	if st, err := f.Stat(); err != nil || st.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 {
		return false
	}
	fds := []unix.PollFd{{Fd: int32(f.Fd())}}
	for ctx.Err() == nil {
		n, err := unix.Poll(fds, 500) // reports these two unasked
		if n > 0 && err == nil {
			return fds[0].Revents&(unix.POLLERR|unix.POLLHUP) != 0
		}
		if err != nil && err != unix.EINTR && err != unix.EAGAIN {
			return false
		}
	}
	return false
}
