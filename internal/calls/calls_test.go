package calls

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// A struct with a first field of type [0]func() cannot be compared. The
// compiler says so of a == b, but two of them inside an interface panic when
// the program runs. So none is an error by value, a key of a context or in a
// map whose keys are interfaces (PRD-036 has the rule).
func TestUncomparedStructs(t *testing.T) {
	var (
		marked   = regexp.MustCompile(`(?m)^type (\w+) struct \{\n\t_ +\[0\]func\(\)`)
		byValue  = regexp.MustCompile(`(?m)^func \((?:\w+ )?(\w+)\) Error\(\) string`)
		key      = regexp.MustCompile(`WithValue\([^,\n]+, (?:\w+\.)?(\w+)\{`)
		openKeys = regexp.MustCompile(`map\[(any|error|interface\{\}|tea\.Msg)\]`)
		structs  = map[string]string{} // name to the file; also of other packages
		sources  = map[string]string{}
	)
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			// Git may write \r\n on Windows.
			s := strings.ReplaceAll(string(b), "\r\n", "\n")
			sources[path] = s
			for _, m := range marked.FindAllStringSubmatch(s, -1) {
				structs[filepath.Dir(path)+" "+m[1]] = path
				structs[m[1]] = path
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(structs) < 60 {
		t.Errorf("only %d names found: has the form of the field changed?", len(structs))
	}
	for path, s := range sources {
		for _, m := range byValue.FindAllStringSubmatch(s, -1) {
			if structs[filepath.Dir(path)+" "+m[1]] != "" {
				t.Errorf("%s: %s is an error by value and cannot be compared: err == target would panic", path, m[1])
			}
		}
		for _, m := range key.FindAllStringSubmatch(s, -1) {
			if structs[m[1]] != "" {
				t.Errorf("%s: %s is the key of a context and cannot be compared", path, m[1])
			}
		}
		// finishedSteps has the ids of tool calls there, read from JSON.
		s = strings.Replace(s, "done := map[any]bool{}", "", 1)
		if m := openKeys.FindString(s); m != "" {
			t.Errorf("%s: %s: a key that cannot be compared panics there; use the real type of the key", path, m)
		}
	}
}

// sort.Slice and sort.SliceStable are one copy for all types. The generic
// sorts of slices take 8 to 22 KB of the binary for each type of our own
// (PRD-036).
func TestGenericSortsAreNotUsed(t *testing.T) {
	generic := regexp.MustCompile(`slices\.Sort(?:Stable)?Func\(.*func\(\w+, \w+ ([\w.*\[\]]+)\)`)
	basic := []string{"string", "int", "int64"}
	seen := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path)
			for i, line := range strings.Split(string(data), "\n") {
				code, _, _ := strings.Cut(line, "//")
				m := generic.FindStringSubmatch(code)
				if m == nil {
					continue
				}
				seen++
				// LoggedEvents runs for every request; sort.SliceStable took a tenth more there.
				if !slices.Contains(basic, m[1]) && filepath.Base(path) != "event_unload.go" {
					t.Errorf("%s:%d: use sort.Slice or sort.SliceStable: the generic sort makes 8 to 22 KB of code for %s", path, i+1, m[1])
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen == 0 {
		t.Error("no sort was found: the pattern no longer matches")
	}
}
