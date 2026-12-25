package server

import "golang.org/x/sys/unix"

// totalMemory is the computer's memory in bytes, 0 when it cannot be read.
func totalMemory() uint64 {
	n, _ := unix.SysctlUint64("hw.memsize")
	return n
}
