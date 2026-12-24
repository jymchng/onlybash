package errs

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The packages that use errs.Errorf keep to it: each fmt.Errorf takes about
// 110 bytes more of the binary, which has a limit (PRD-036).
func TestErrorfIsUsed(t *testing.T) {
	root := filepath.Join("..", "..", "internal")
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch rel, _ := filepath.Rel(root, path); rel {
			case "errs", "tui", "config": // the last two still use fmt.Errorf
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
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
	})
	if err != nil || files < 100 {
		t.Fatalf("%d files read: %v", files, err)
	}
}
