package model

import "time"

// FastRetries takes the waits out of retries, for tests outside the package.
func FastRetries() (undo func()) {
	base, stream := retryBase, streamBackoff
	retryBase, streamBackoff = time.Millisecond, func(int) int { return 1 }
	return func() { retryBase, streamBackoff = base, stream }
}
