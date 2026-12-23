//go:build !linux && !darwin && !windows

package disk

import (
	"io/fs"
	"os"
)

func alike(_, _ *os.File, _ fs.FileInfo) bool { return false }

func rename(d Dir, tmp, name string, _, _ *os.File) error { return d.Rename(tmp, name) }
