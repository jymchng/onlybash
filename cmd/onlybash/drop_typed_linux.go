package main

import "golang.org/x/sys/unix"

// dropTyped drops what was typed on the terminal and not read.
func dropTyped(fd uintptr) { _ = unix.IoctlSetInt(int(fd), unix.TCFLSH, unix.TCIFLUSH) }
