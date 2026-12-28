package envvar

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Card #467: numbers are read as Claude Code reads them.
func TestNumbers(t *testing.T) {
	for v, want := range map[string]int{
		"64000": 64000, "64_000": 64000, "64e3": 64000, "2e3": 2000, "2E+3": 2000, "1.5e3": 1500, "0": 0, " 7 ": 7, "2.0": 2,
		"": -1, "x": -1, "-1": -1, "2e-3": -1, "1.5": -1, "0x10": -1, "inf": -1, "nan": -1, "1e99": -1, "5s": -1, "_": -1,
	} {
		t.Setenv("BASH_MAX_OUTPUT_LENGTH", v)
		if n, ok := Int("BASH_MAX_OUTPUT_LENGTH"); ok != (want >= 0) || ok && n != want {
			t.Errorf("%q: %d %t", v, n, ok)
		}
		if named := slices.Contains(Unread(), "BASH_MAX_OUTPUT_LENGTH"); named != (want < 0 && v != "") {
			t.Errorf("%q: named %t", v, named)
		}
	}
	t.Setenv("API_TIMEOUT_MS", "99999999999999")
	if d, ok := Millis("API_TIMEOUT_MS"); !ok || d < 24*time.Hour {
		t.Errorf("a very long time is %v", d)
	}
	for v, ok := range map[string]bool{"2": true, "2e0": false, "1_0": false} {
		t.Setenv(SpawnDepth, v)
		if _, read := Digits(SpawnDepth); read != ok || slices.Contains(Unread(), SpawnDepth) == ok {
			t.Errorf("plain digits only: %q", v)
		}
	}
}

// Every variable read as a number is one that doctor checks.
func TestEveryNumberIsChecked(t *testing.T) {
	read := regexp.MustCompile(`envvar\.(?:Int|Millis|Digits)\("([A-Z0-9_]+)"\)`)
	found := 0
	for _, dir := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path)
			for _, m := range read.FindAllSubmatch(data, -1) {
				if found++; !slices.Contains(numbers, string(m[1])) {
					t.Errorf("%s: %s is not in numbers", path, m[1])
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found < 10 {
		t.Fatalf("only %d found", found)
	}
}
