package runtime

// Tool inventory (PRD-036): the tool names a default run registers, pinned as a
// golden file. Run with -update after an intentional change.

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var updateInventory = flag.Bool("update", false, "rewrite inventory golden files")

func TestToolInventory(t *testing.T) {
	e := NewEngine(Options{})
	ws, tr := &Workspace{Memory: t.TempDir()}, NewTranscript("")
	names := append([]string(nil), e.buildTools(&Config{}, ws, tr).order...)
	sort.Strings(names)
	var lines []string
	lines = append(lines, "registered (default config):")
	for _, n := range names {
		lines = append(lines, "  "+n)
	}
	var builtins []string
	for n := range builtinNames {
		builtins = append(builtins, n)
	}
	sort.Strings(builtins)
	lines = append(lines, "built-in names:")
	for _, n := range builtins {
		lines = append(lines, "  "+n)
	}
	path := filepath.Join("testdata", "inventory.golden")
	data := []byte(strings.Join(lines, "\n") + "\n")
	if *updateInventory {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run go test ./internal/runtime -run TestToolInventory -update)", path, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("tool inventory changed; run -update and explain the diff in the PRD that changed it:\n--- got\n%s\n--- want\n%s", data, want)
	}
}
