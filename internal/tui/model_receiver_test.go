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
	// They change their copy, or a closure keeps it.
	byValue := " Init Update View errText expandAgentRows expandErrors expandPastes expandToolGroups handleEvent handleMouse historyFlatLines killShell layout reconnectOrFinish update updateFlow withTail "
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
