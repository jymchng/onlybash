package main

import "golang.org/x/sys/windows"

// dropTyped drops what was typed on the terminal and not read.
func dropTyped(fd uintptr) { _ = windows.FlushConsoleInputBuffer(windows.Handle(fd)) }
