package disk

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"
)

// ErrNotRegular says that a path leads to a folder, a device or a pipe.
var ErrNotRegular = errors.New("not a regular file")

// OpenRegular opens a regular file, links followed, for reading. A device or
// a pipe is an error: reading one may never end.
func OpenRegular(path string) (*os.File, error) {
	// Before it is opened, as opening alone can wait or have an effect.
	if fi, err := os.Stat(path); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	var f *os.File
	err := patiently(time.Second, isShut, func() (err error) {
		f, err = os.OpenFile(path, os.O_RDONLY|nonblock, 0)
		return err
	})
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() { // it was replaced meanwhile
		_ = f.Close()
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	return f, nil
}

// ReadRegular is os.ReadFile for a file that may be anybody's, such as one of
// a repository: only a regular one is read, and one of more than limit bytes
// is an error.
func ReadRegular(path string, limit int64) ([]byte, error) {
	f, err := OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &fs.PathError{Op: "read", Path: path, Err: errors.New("larger than " + strconv.FormatInt(limit>>10, 10) + " KiB")}
	}
	return data, nil
}
