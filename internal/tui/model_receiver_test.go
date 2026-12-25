package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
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
	re := regexp.MustCompile(`(?m)^func \(\w+ model\) (\w+)|^func (?:\([^)]*\) )?(\w+)\([^{\n]*\w model[,)]`)
	// A local copy is as large: it is in the pointer map of each call of its
	// function, 1 KB for 8 calls. copied() keeps it out of there.
	local := regexp.MustCompile(`(?m)^\s*(\w+ :?= \*(?:m|main|r\.m)\b(?: //.*)?|\w+ := model\{.*|var \w+ model)$`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if m[1] += m[2]; !strings.Contains(byValue, " "+m[1]+" ") {
				t.Errorf("%s: %s copies the model; give it the receiver (m *model), or, if it has to keep a copy, add it to byValue", f, m[1])
			}
		}
		for _, m := range local.FindAllStringSubmatch(string(b), -1) {
			if f != "prompt_input.go" {
				t.Errorf("%s: %q has a copy of the model in its frame; write m.copied(), or new(model) for an empty one", f, m[1])
			}
		}
	}
}

// Options has nearly 1 KB: passed by value, each of the calls that draw
// something carried the code for a copy, 28 KB together (PRD-036).
func TestOptionsAreNotCopied(t *testing.T) {
	// They start something once and change or keep their copy.
	byValue := " Run newModel "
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

// textinput.Model has 5 KB and its methods take it by value; promptInput's take
// a pointer. One that is only promoted from textinput brings the copy back.
func TestPromptInputIsNotCopied(t *testing.T) {
	own := reflect.TypeFor[*promptInput]()
	field := reflect.TypeFor[textinput.Model]()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\binput\.(\w+)\(`)
	b, err := os.ReadFile("prompt_input.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			_, takesValue := field.MethodByName(m[1])
			if _, ok := own.MethodByName(m[1]); !ok || !takesValue {
				continue
			}
			found++
			if !strings.Contains(string(b), "func (p *promptInput) "+m[1]+"(") {
				t.Errorf("%s: input.%s copies the text field; give promptInput its own %s", f, m[1], m[1])
			}
		}
	}
	if found == 0 {
		t.Error("nothing found: is the pattern right?")
	}
}
