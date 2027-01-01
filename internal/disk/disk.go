// Package disk replaces files whole and says in plain words why a file could
// not be written.
package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// Why is the plain reason, and what a person can do about it, when err says
// that the place cannot be written to. Both are "" for any other error.
func Why(err error) (reason, remedy string) {
	switch {
	case errors.Is(err, syscall.ENOSPC) || isFull(err):
		return "the disk is full", "free some space"
	case errors.Is(err, syscall.EDQUOT):
		return "your disk quota is used up", "delete some files"
	case errors.Is(err, syscall.EROFS) || isReadOnly(err):
		return "the disk is read-only", "make it writable"
	case errors.Is(err, fs.ErrPermission):
		return "access was refused", "check the folder's permissions"
	}
	return "", ""
}

// Explain puts Why before a failed save's error.
func Explain(err error) error {
	reason, remedy := Why(err)
	if reason == "" {
		return err
	}
	return errs.Errorf("not saved, nothing was changed: %s; %s and try again (%w)", reason, remedy, err)
}

// Replace puts data at path as a whole: when it fails, what was there stays
// as it was. The file gets perm. The error is explained.
func Replace(path string, data []byte, perm fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp") // mode 0600
	if err != nil {
		return Explain(err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil && perm != 0o600 {
		err = tmp.Chmod(perm)
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return Explain(err)
	}
	return Explain(Rename(tmp.Name(), path))
}

// Rename is os.Rename onto a file that another program may be reading.
func Rename(from, to string) error {
	return Patiently(func() error { return os.Rename(from, to) })
}

// ReadFile is os.ReadFile for a file that another program may be replacing.
func ReadFile(path string) (data []byte, err error) {
	err = patiently(time.Second, isShut, func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// Remove is os.Remove for a file that another program may be reading.
func Remove(path string) error {
	return Patiently(func() error { return os.Remove(path) })
}

// RemoveAll is os.RemoveAll for a folder that a program which was just ended
// may still have as its working directory.
func RemoveAll(dir string) error {
	return Patiently(func() error { return os.RemoveAll(dir) })
}

// Patiently does it again for a moment while it fails with inUse: Windows
// neither replaces nor removes a file that any program has open, and does not
// open one that is being replaced.
func Patiently(do func() error) error { return PatientlyFor(time.Second, do) }

// PatientlyFor is Patiently with a time of its own.
func PatientlyFor(most time.Duration, do func() error) error { return patiently(most, inUse, do) }

// IsHeld reports that an operation failed because another program has the file
// open.
func IsHeld(err error) bool { return isShut(err) }

func patiently(most time.Duration, passing func(error) bool, do func() error) error {
	err := do()
	for wait, until := time.Millisecond, time.Now().Add(most); passing(err) && time.Now().Before(until); wait = min(2*wait, 50*time.Millisecond) {
		time.Sleep(wait)
		err = do()
	}
	return err
}
