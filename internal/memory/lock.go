//go:build windows || (unix && !aix)

package memory

import (
	"context"
	"os"
	"time"
)

// LockFile holds the lock of the file at path, which it makes, for this
// process and against others until the function it returns is called.
func LockFile(ctx context.Context, path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		acquired, err := tryLock(file)
		if acquired {
			return func() { _ = file.Close() }, nil
		}
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}
