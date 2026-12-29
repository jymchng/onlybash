package disk

import (
	"errors"
	"syscall"
)

// Windows has numbers of its own; syscall.ENOSPC is not one it returns.
const (
	errAccessDenied     = syscall.Errno(5) // also a rename over a file that is open
	errSharingViolation = syscall.Errno(32)
	errWriteProtect     = syscall.Errno(19)
	errHandleDiskFull   = syscall.Errno(39)
	errDiskFull         = syscall.Errno(112)
	errNotReplaced      = syscall.Errno(1175) // ReplaceFile's: it was open
)

func isFull(err error) bool {
	return errors.Is(err, errDiskFull) || errors.Is(err, errHandleDiskFull)
}

func isReadOnly(err error) bool { return errors.Is(err, errWriteProtect) }

// isShut: another program has the file open and lets nobody else open it, as
// for the moment in which it is replaced.
func isShut(err error) bool { return errors.Is(err, errSharingViolation) }

func inUse(err error) bool {
	return errors.Is(err, errAccessDenied) || errors.Is(err, errSharingViolation) || errors.Is(err, errNotReplaced)
}
