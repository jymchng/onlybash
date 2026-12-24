package calls

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A habit would bring the copies back: headers are set with SetHeader.
func TestSetHeaderIsUsed(t *testing.T) {
	set := regexp.MustCompile(`\.Header(\(\))?\.Set\(`)
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		// Open pull requests change these two much (card #421).
		if err == nil && d.IsDir() && (d.Name() == "mcp" || d.Name() == "hooks") {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if set.MatchString(line) {
				t.Errorf("%s:%d: use calls.SetHeader: Header.Set is copied to every use, some 300 bytes (PRD-036)", path, i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBuilder(t *testing.T) {
	var b Builder
	b.WriteString("a")
	b.WriteRune('é')
	if err := b.WriteByte('z'); err != nil || b.String() != "aéz" {
		t.Errorf("%q %v", b.String(), err)
	}
}
