//go:build !windows && (!unix || aix)

package memory

import (
	"context"

	"github.com/rogpeppe/go-internal/lockedfile"
)

const nonblockRead = 0

func LockFile(ctx context.Context, path string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return lockedfile.MutexAt(path).Lock()
}
