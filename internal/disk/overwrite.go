package disk

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/errs"
)

// Dir is a folder whose files are written; *os.Root is one.
type Dir interface {
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Lstat(name string) (fs.FileInfo, error)
	Rename(from, to string) error
	Remove(name string) error
}

// at is a folder by its path.
type at string

func (d at) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(filepath.Join(string(d), name), flag, perm)
}
func (d at) Lstat(name string) (fs.FileInfo, error) { return os.Lstat(filepath.Join(string(d), name)) }
func (d at) Rename(from, to string) error {
	return os.Rename(filepath.Join(string(d), from), filepath.Join(string(d), to))
}
func (d at) Remove(name string) error { return os.Remove(filepath.Join(string(d), name)) }

// Overwrite writes a file of the person's, as os.WriteFile does, but what
// was there is never lost to a write that fails: see Swap. It follows
// symbolic links and keeps them. A device or pipe is written to directly.
func Overwrite(path string, data []byte, perm fs.FileMode) error {
	dir, name, fi := follow(path)
	if fi != nil && !fi.Mode().IsRegular() {
		return os.WriteFile(path, data, perm)
	}
	return OverwriteIn(at(dir), name, data, perm)
}

// OverwriteIn is Overwrite for a name directly in d. A link is not followed:
// what is there and no regular file is an error.
func OverwriteIn(d Dir, name string, data []byte, perm fs.FileMode) error {
	return swap{d: d, side: d, write: (*os.File).WriteAt}.overwrite(name, data, perm)
}

func (s swap) overwrite(name string, data []byte, perm fs.FileMode) error {
	tmp := TempName()
	_, missing := s.d.Lstat(name)
	if missing == nil {
		perm = 0o600 // until it gets those of the file, which may be private
	}
	f, err := s.side.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if errors.Is(err, fs.ErrPermission) {
		// A file one may write in a folder one may not.
		if missing != nil {
			return Explain(err)
		}
		s.side = at(os.TempDir())
		f, err = s.side.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	}
	if err != nil {
		return Explain(err)
	}
	defer func() { _ = s.side.Remove(tmp) }()
	if len(data) > 0 {
		_, err = s.write(f, data, 0)
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return Explain(err)
	}
	return s.do(tmp, name, nil)
}

// TempName is a name for a new file beside another.
func TempName() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return ".onlybash-" + hex.EncodeToString(b) + ".tmp"
}

// Swap puts the content of tmp, a complete file in d, in name's place. tmp
// may be left; the caller removes it. mode, unless nil, is what name's
// permissions become; they stay as they are otherwise.
//
// tmp is renamed over name when nobody can tell the difference. When name has
// more hard links, another owner or attributes that tmp cannot be given, or
// is a mounted file, it is written in place instead: a copy of the old
// content is made first, what is longer than the old content is written
// before any of that is touched, and a write that fails is taken back. If
// even that fails the error names the copy, which is then kept; a crash
// leaves it too, as .onlybash-….tmp.
func Swap(d Dir, tmp, name string, mode *fs.FileMode) error {
	return swap{d: d, side: d, write: (*os.File).WriteAt}.do(tmp, name, mode)
}

type swap struct {
	d    Dir
	side Dir // holds tmp and the copy: d, or a folder that can be written
	// write is (*os.File).WriteAt; tests make it fail half way.
	write func(f *os.File, b []byte, off int64) (int, error)
}

func (s swap) do(tmp, name string, mode *fs.FileMode) error {
	from, err := s.side.OpenFile(tmp, os.O_RDWR, 0)
	if err != nil {
		return Explain(err)
	}
	defer func() { _ = from.Close() }()
	if err := from.Sync(); err != nil { // some disks say only now that they are full
		return Explain(err)
	}
	fi, err := s.d.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if mode != nil {
			if err := from.Chmod(*mode); err != nil {
				return err
			}
		}
		_ = from.Close()
		return Explain(s.d.Rename(tmp, name))
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errs.Errorf("%s is not a regular file", name)
	}
	// Opened for writing, so that a file that may not be written is refused
	// here even where its folder would let it be replaced.
	old, err := s.d.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return Explain(err)
	}
	defer func() { _ = old.Close() }()
	if now, err := old.Stat(); err != nil || !os.SameFile(fi, now) {
		return errors.Join(errs.Errorf("%s was changed meanwhile", name), err)
	}
	want := fi.Mode()
	if mode != nil {
		want = *mode
	}
	if s.side == s.d && alike(from, old, fi) && from.Chmod(want) == nil {
		_, _ = from.Close(), old.Close() // Windows moves no open file
		if rename(s.d, tmp, name, from, old) == nil {
			return nil
		}
		// A mounted file, or one another program holds open.
		if from, err = s.side.OpenFile(tmp, os.O_RDONLY, 0); err != nil {
			return Explain(err)
		}
		if old, err = s.d.OpenFile(name, os.O_RDWR, 0); err != nil {
			return Explain(err)
		}
		if now, err := old.Stat(); err != nil || !os.SameFile(fi, now) {
			return errors.Join(errs.Errorf("%s was changed meanwhile", name), err)
		}
	}
	if err := s.inPlace(from, old); err != nil {
		return err
	}
	if want != fi.Mode() {
		return old.Chmod(want)
	}
	return nil
}

// CutError says that a file was written only in part and could not be put
// back, and where what it held is.
type CutError struct {
	File, Kept string
	Err        error
}

func (e *CutError) Error() string {
	return fmt.Sprintf("%s was written only in part; what it held before is in %s (%v)", e.File, e.Kept, e.Err)
}

func (e *CutError) Unwrap() error { return e.Err }

// inPlace gives old the content of from, or leaves it as it was.
func (s swap) inPlace(from, old *os.File) error {
	size, err := length(old)
	if err != nil {
		return err
	}
	next, err := length(from)
	if err != nil {
		return err
	}
	kept := TempName()
	bak, err := s.side.OpenFile(kept, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Explain(err)
	}
	keep := false
	defer func() {
		_ = bak.Close()
		if !keep {
			_ = s.side.Remove(kept)
		}
	}()
	if err = s.copy(bak, old, 0, size); err == nil {
		err = bak.Sync()
	}
	if err != nil {
		return Explain(err)
	}
	err = s.copy(old, from, size, next) // needs room, and touches nothing old
	if err == nil {
		err = s.copy(old, from, 0, min(size, next))
	}
	if err == nil && next < size {
		err = old.Truncate(next)
	}
	if err == nil {
		err = old.Sync()
	}
	if err == nil {
		return nil
	}
	if back := errors.Join(s.copy(old, bak, 0, size), old.Truncate(size)); back != nil {
		keep = true
		return &CutError{File: old.Name(), Kept: bak.Name(), Err: errors.Join(err, back)}
	}
	return Explain(err)
}

// copy copies the bytes from off to end to the same place in dst.
func (s swap) copy(dst, src *os.File, off, end int64) error {
	b := make([]byte, 64<<10)
	for off < end {
		n, err := src.ReadAt(b[:min(int64(len(b)), end-off)], off)
		if n == 0 {
			if err == nil || errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		if _, err := s.write(dst, b[:n], off); err != nil {
			return err
		}
		off += int64(n)
	}
	return nil
}

func length(f *os.File) (int64, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// follow is the folder and name path leads to over symbolic links, and what
// is there; nil when nothing is.
func follow(path string) (dir, name string, fi fs.FileInfo) {
	for range 40 {
		dir, name = filepath.Split(path) // not Dir: ".." after a link is not lexical
		if dir == "" {
			dir = "."
		}
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		var err error
		fi, err = os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return dir, name, nil
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return dir, name, fi
		}
		to, err := os.Readlink(filepath.Join(dir, name))
		if err != nil {
			return dir, name, fi
		}
		if path = to; !filepath.IsAbs(to) {
			path = dir + string(filepath.Separator) + to
		}
	}
	return dir, name, fi
}
