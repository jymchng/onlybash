package errs

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Our code keeps to errs.Errorf: each fmt.Errorf takes about 110 bytes more of
// the binary, which has a limit (PRD-036).
func TestErrorfIsUsed(t *testing.T) {
	files := 0
	look := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "errs" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		data, err := os.ReadFile(path)
		for i, line := range bytes.Split(data, []byte("\n")) {
			code, _, _ := bytes.Cut(line, []byte("//"))
			if bytes.Contains(code, []byte("fmt.Errorf(")) {
				t.Errorf("%s:%d: write errs.Errorf (internal/errs): fmt.Errorf is inlined and takes about 110 bytes more of the binary at each call", path, i+1)
			}
		}
		return err
	}
	for _, dir := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(filepath.Join("..", "..", dir), look); err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Fatalf("only %d files read", files)
	}
}
