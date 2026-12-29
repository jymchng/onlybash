package sandbox

import (
	"errors"
	"syscall"
	"time"
)

// roomWait is how long a command waits for room before it is refused.
const roomWait = 30 * time.Second

// noRoom reports that a program could not be started for want of processes or of
// open files.
func noRoom(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE)
}
