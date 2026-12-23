package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The program's stdout and stderr are wrapped when they are a terminal, so
// asking a writer whether it is an *os.File says no on a real terminal, and
// nothing else fails. Code asks termtext.File instead.
func TestNoPlainFileAssertion(t *testing.T) {
	plain := regexp.MustCompile(`\.\(\*os\.File\)|case \*os\.File\b|[!=]= *(io\.Writer\()?os\.Std(out|err)\b|os\.Std(out|err)\)? *[!=]=`)
	allowed := map[string]string{
		"cli_daemon.go": "return ok && f == os.Stdout", // isStdout, after termtext.File
	}
	for _, dir := range []string{".", "../../internal/tui"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatal(dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(src), "\n") {
				line = strings.TrimSpace(line)
				if plain.MatchString(line) && allowed[filepath.Base(file)] != line {
					t.Errorf("%s:%d: use termtext.File: %s", file, i+1, line)
				}
			}
		}
	}
}
