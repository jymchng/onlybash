package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, path, s string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != s {
		t.Errorf("%s holds %.40q (%d bytes, %v), want %.40q", filepath.Base(path), b, len(b), err, s)
	}
}

func names(t *testing.T, dir string, n int) {
	t.Helper()
	if l, _ := os.ReadDir(dir); len(l) != n {
		t.Errorf("%d files are left: %v", len(l), l)
	}
}

// full takes room bytes and then refuses, in the middle of a write.
func full(room int) func(*os.File, []byte, int64) (int, error) {
	return func(f *os.File, b []byte, off int64) (int, error) {
		if len(b) <= room {
			room -= len(b)
			return f.WriteAt(b, off)
		}
		n, _ := f.WriteAt(b[:room], off)
		room = 0
		return n, syscall.ENOSPC
	}
}

// Wherever a write stops, the file holds all of the old content or all of
// the new; with one name and with two.
func TestOverwriteThatFailsHalfWay(t *testing.T) {
	long, short := strings.Repeat("old\r\n", 40000), strings.Repeat("new\n", 1000)
	for _, linked := range []bool{false, true} {
		for _, c := range [][2]string{{long, short}, {short, long}, {long, long[:len(long)-1] + "x"}, {"", short}} {
			was, next := c[0], c[1]
			stopped, finished := 0, 0
			for room := 0; finished == 0; room += 1 + len(was+next)/7 {
				dir := t.TempDir()
				path, files := filepath.Join(dir, "f"), 1
				write(t, path, was)
				if linked {
					if err := os.Link(path, path+"2"); err != nil {
						t.Skip("no hard links here: ", err)
					}
					files = 2
				}
				// Taking back needs no room: those blocks are the file's own.
				fail, taken := full(room), false
				s := swap{d: at(dir), side: at(dir), write: func(f *os.File, b []byte, off int64) (int, error) {
					if taken && filepath.Base(f.Name()) == "f" {
						return f.WriteAt(b, off)
					}
					n, err := fail(f, b, off)
					taken = err != nil
					return n, err
				}}
				err := s.overwrite("f", []byte(next), 0o644)
				if err != nil {
					stopped++
					want(t, path, was)
					if !strings.Contains(err.Error(), "nothing was changed: the disk is full") {
						t.Error(err)
					}
				} else {
					finished++
					want(t, path, next)
				}
				names(t, dir, files)
			}
			if stopped == 0 || finished == 0 {
				t.Errorf("stopped %d times, finished %d times", stopped, finished)
			}
		}
	}
}

// A file that can neither be written nor put back: the error says where its
// content is.
func TestOverwriteKeepsACopyWhenAllFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "old content")
	if err := os.Link(path, path+"2"); err != nil {
		t.Skip("no hard links here: ", err)
	}
	s := swap{d: at(dir), side: at(dir), write: func(f *os.File, b []byte, off int64) (int, error) {
		if f.Name() == path {
			return 0, syscall.EIO
		}
		return f.WriteAt(b, off)
	}}
	var cut *CutError
	if err := s.overwrite("f", []byte("new"), 0o644); !errors.As(err, &cut) || !strings.Contains(err.Error(), cut.Kept) {
		t.Fatal(err)
	}
	want(t, cut.Kept, "old content")
}

func TestOverwriteKeepsWhatTheFileIs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	over := func(p, s string) {
		t.Helper()
		if err := Overwrite(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	over(path, "one") // not there yet
	want(t, path, "one")
	if runtime.GOOS != "windows" {
		for _, mode := range []fs.FileMode{0o600, 0o755, 0o664} {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			over(path, mode.String())
			if fi, err := os.Stat(path); err != nil || fi.Mode() != mode {
				t.Errorf("%v became %v, %v", mode, fi.Mode(), err)
			}
		}
	}
	names(t, dir, 1)

	if err := os.Link(path, filepath.Join(dir, "hard")); err == nil {
		over(path, "two")
		want(t, filepath.Join(dir, "hard"), "two")
		_ = os.Remove(filepath.Join(dir, "hard"))
	}
	// A link stays one, also to a file that is not there yet, and through a
	// folder that is one.
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "f"), filepath.Join(sub, "l")); err != nil {
		t.Skip("no symbolic links here: ", err)
	}
	_ = os.Symlink("new", filepath.Join(sub, "dangling"))
	_ = os.Symlink(filepath.Join("a", "b"), filepath.Join(dir, "d"))
	over(filepath.Join(dir, "d", "l"), "three")
	want(t, path, "three")
	over(filepath.Join(sub, "dangling"), "four")
	want(t, filepath.Join(sub, "new"), "four")
	for _, l := range []string{"l", "dangling"} {
		if fi, err := os.Lstat(filepath.Join(sub, l)); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s is no link any more: %v", l, err)
		}
	}
	names(t, sub, 3)
}

// A file whose permissions say read-only is not replaced behind their back.
func TestOverwriteRefusesAReadOnlyFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everything")
	}
	path := filepath.Join(t.TempDir(), "f")
	write(t, path, "old")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(path, 0o644) }()
	if err := Overwrite(path, []byte("new"), 0o644); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v", err)
	}
	want(t, path, "old")
}

type mounted struct{ at }

func (mounted) Rename(string, string) error { return syscall.EBUSY }

func TestOverwriteWhereNothingCanBeReplaced(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows replaces by another call")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "old content")
	was, _ := os.Stat(path)
	if err := OverwriteIn(mounted{at(dir)}, "f", []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, path, "new")
	if now, _ := os.Stat(path); !os.SameFile(was, now) {
		t.Error("it is another file")
	}
	names(t, dir, 1)
	if os.Geteuid() == 0 {
		return
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()
	if err := Overwrite(path, []byte("in a folder that cannot be written"), 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, path, "in a folder that cannot be written")
}
