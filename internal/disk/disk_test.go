package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestExplain(t *testing.T) {
	for err, want := range map[error]string{
		syscall.ENOSPC: "the disk is full; free some space",
		syscall.EDQUOT: "your disk quota is used up; delete some files",
		syscall.EROFS:  "the disk is read-only; make it writable",
		syscall.EACCES: "access was refused; check the folder's permissions",
	} {
		wrapped := fmt.Errorf("save: %w", &fs.PathError{Op: "write", Path: "/x", Err: err})
		got := Explain(wrapped)
		if !strings.HasPrefix(got.Error(), "not saved, nothing was changed: "+want) || !errors.Is(got, err) {
			t.Errorf("%v: %v", err, got)
		}
	}
	if err := errors.New("other"); Explain(err) != err || Explain(nil) != nil {
		t.Error("another error was changed")
	}
}

// A plain os.Rename fails on Windows whenever something reads the file.
func TestNoPlainRename(t *testing.T) {
	for _, root := range []string{"..", filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "_linux.go") || filepath.Base(path) == "disk.go" {
				return err
			}
			b, err := os.ReadFile(path)
			if strings.Contains(string(b), "os.Rename(") {
				t.Errorf("%s: use disk.Rename", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	for _, s := range []string{"one", "two"} {
		if err := Replace(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != s {
			t.Fatalf("%q %v", b, err)
		}
	}
	// A folder in its place cannot be replaced; nothing is left behind.
	if err := os.MkdirAll(filepath.Join(dir, "g", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Replace(filepath.Join(dir, "g"), []byte("z"), 0o600); err == nil {
		t.Error("no error")
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Errorf("left: %v", left)
	}
}
