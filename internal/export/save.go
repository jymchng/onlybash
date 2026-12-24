package export

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

var (
	// ErrEmpty is a conversation with nothing in it: no file is made.
	ErrEmpty = errors.New("this conversation is empty: there is nothing to export")
	// ErrExists is a file that is there and was not to be replaced.
	ErrExists = errors.New("the file is already there; it was not changed")
)

// Conversation writes a session's stored conversation to w.
func Conversation(ctx context.Context, c *client.Client, w io.Writer, o Options) error {
	out := New(w, o)
	err := c.EachTranscriptEntry(ctx, o.Session, func(dec *json.Decoder) error {
		var e Entry
		var bad *json.UnmarshalTypeError
		if err := dec.Decode(&e); errors.As(err, &bad) {
			// The model may rewrite its memory by hand.
			e = Entry{Role: "assistant", Content: "[An entry that cannot be read]"}
		} else if err != nil {
			return err
		}
		return out.Add(e)
	})
	var syntax *json.SyntaxError
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF),
		errors.As(err, &syntax) && strings.Contains(syntax.Error(), "unexpected end"):
		return errors.New("the server stopped in the middle of its answer; try again")
	case err != nil && !client.IsNotFound(err): // no transcript before the first turn
		return err
	}
	n, err := out.Close()
	if err == nil && n == 0 {
		return ErrEmpty
	}
	return err
}

// IsMarkdown reports whether a file of this name gets Markdown.
func IsMarkdown(name string) bool { return strings.EqualFold(filepath.Ext(name), ".md") }

// Save makes the file at path from what write writes, readable by its owner
// only, and returns its size. A file that is there is kept, unless replace is
// set; then it stays whole until the new one is. After an error nothing is
// left behind.
func Save(path string, replace bool, write func(io.Writer) error) (size int64, err error) {
	target := path
	var f *os.File
	fi, statErr := os.Stat(path)
	switch {
	case statErr == nil && !fi.Mode().IsRegular():
		return 0, errs.Errorf("%s is not a file; choose another name", path)
	case statErr == nil && !replace:
		return 0, ErrExists
	case statErr == nil:
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return 0, inWords(path, err)
		}
		f, err = os.CreateTemp(filepath.Dir(target), ".onlybash-export-*") // 0600
	default:
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return 0, inWords(path, err)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			err = inWords(path, err)
		}
	}()
	b := bufio.NewWriterSize(f, 64<<10)
	if err = write(b); err != nil {
		return 0, err
	}
	if err = b.Flush(); err != nil {
		return 0, err
	}
	if fi, err = f.Stat(); err != nil {
		return 0, err
	}
	if err = f.Close(); err != nil { // some disks say only now that they are full
		return 0, err
	}
	if f.Name() != path {
		err = swapIn(f.Name(), target)
	}
	return fi.Size(), err
}

// swapIn puts the finished file tmp in the place of target, which keeps its
// owner and hard links, or stays as it was after an error.
func swapIn(tmp, target string) error {
	dir, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer dir.Close()
	mode := fs.FileMode(0o600)
	err = disk.Swap(dir, filepath.Base(tmp), filepath.Base(target), &mode)
	_ = os.Remove(tmp) // left when target was written in place
	return err
}

// inWords says what is wrong with the file at path. Other errors, such as the
// server's, stay as they are.
func inWords(path string, err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	if !errors.As(err, &pe) && !errors.As(err, &le) {
		return err
	}
	dir := filepath.Dir(path)
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT),
		runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(112)): // ERROR_DISK_FULL
		return errs.Errorf("the disk with %s is full; nothing was saved", dir)
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return errs.Errorf("there is no folder %s; make it first or choose another name", dir)
	case errors.Is(err, fs.ErrPermission):
		return errs.Errorf("you may not write %s; choose another folder", path)
	}
	return errs.Errorf("cannot save %s: %w", path, err)
}
