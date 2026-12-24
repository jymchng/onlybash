package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The model has over 8 KB, and each method that takes it by value carries the
// code and the stack maps for a copy (PRD-036). New ones take a pointer.
func TestModelIsNotCopied(t *testing.T) {
	// The methods of tea.Model.
	byValue := " Init Update View "
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	re := regexp.MustCompile(`(?m)^func \(\w+ model\) (\w+)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !strings.Contains(byValue, " "+m[1]+" ") {
				t.Errorf("%s: %s copies the model; give it the receiver (m *model), or, if it has to keep a copy, add it to byValue", f, m[1])
			}
		}
	}
}

// Options has nearly 1 KB: passed by value, each of the calls that draw
// something carried the code for a copy, 28 KB together (PRD-036).
func TestOptionsAreNotCopied(t *testing.T) {
	// They start something once and change or keep their copy.
	byValue := " EffortLevel ReportShells Run RunningShells TaskMetadata endPrinted forgetRun newModel printJSON printJSONEvents printJSONTurn runPlain runStreamInput "
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	re := regexp.MustCompile(`(?m)^func (?:\(\w+ \*?\w+\) )?(\w+)\([^{\n]*\b(?:o|opts) Options\b|^func \(\w+ Options\) (\w+)`)
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			found++
			if !strings.Contains(byValue, " "+m[1]+m[2]+" ") {
				t.Errorf("%s: %s copies the options; take *Options", f, m[1]+m[2])
			}
		}
	}
	if found == 0 {
		t.Error("nothing found: is the pattern right?")
	}
}
