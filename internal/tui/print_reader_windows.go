package tui

import (
	"context"
	"os"
	"syscall"
)

const brokenPipe = syscall.EPIPE

// readerLeft is not known before a write fails.
func readerLeft(context.Context, *os.File) bool { return false }
