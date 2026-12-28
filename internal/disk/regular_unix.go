//go:build unix

package disk

import "syscall"

const nonblock = syscall.O_NONBLOCK // opening a pipe does not wait for a writer
