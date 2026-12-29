//go:build darwin || freebsd

package main

import "golang.org/x/sys/unix"

// dropTyped drops what was typed on the terminal and not read.
func dropTyped(fd uintptr) { _ = unix.IoctlSetPointerInt(int(fd), unix.TIOCFLUSH, unix.TCIFLUSH) }
