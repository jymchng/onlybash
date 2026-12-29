//go:build !linux && !darwin

package disk

import (
	"io/fs"
	"time"
)

// ChangeTime is the time of the last write: Go does not tell the change time here.
func ChangeTime(fi fs.FileInfo) time.Time { return fi.ModTime() }
