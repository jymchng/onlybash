package sandbox

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The write tool replaces a file as a whole: who has the old one open still
// reads all of it, so a write that fails half way cannot have cut it.
func TestWriteFileReplacesAsAWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file is written in place on Windows; see internal/disk")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	try := func(name string, write func() error) {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte("old content"), 0o640); err != nil {
				t.Fatal(err)
			}
			old, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = old.Close() }()
			was, _ := old.Stat()
			if err := write(); err != nil {
				t.Fatal(err)
			}
			if b, err := io.ReadAll(old); err != nil || string(b) != "old content" {
				t.Errorf("the old file was cut: %q %v", b, err)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != "new" {
				t.Errorf("%q %v", b, err)
			}
			if fi, err := os.Stat(path); err != nil || fi.Mode() != was.Mode() {
				t.Errorf("mode %v, was %v", fi.Mode(), was.Mode())
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Errorf("left: %v", left)
			}
		})
	}
	try("local", func() error {
		return NewLocal(Policy{Workspace: dir}).WriteFile(context.Background(), "f", []byte("new"))
	})
	if runtime.GOOS == "linux" {
		try("confined", func() error {
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			return writeNoLinks(real, []byte("new"))
		})
	}
}
