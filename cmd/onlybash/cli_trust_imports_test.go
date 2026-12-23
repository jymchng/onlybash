package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestAskOnceAboutImports(t *testing.T) {
	for answer, want := range map[string]struct{ loads, again bool }{
		"y\n": {true, false}, "n\n": {false, false}, "\n": {false, true},
	} {
		_, project := configHome(t)
		outside := filepath.Join(t.TempDir(), "mine.md")
		if err := os.WriteFile(outside, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("@"+filepath.ToSlash(outside)), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if ok, _ := mayStart(".", false, nil, &out); !ok || strings.Contains(out.String(), "[y/n]") {
			t.Fatalf("asked without a person: %s", out.String())
		}
		if ok, _ := mayStart(".", false, strings.NewReader(answer), &out); !ok || !strings.Contains(out.String(), "mine.md") || !strings.Contains(out.String(), "Load files from outside this folder?") {
			t.Fatalf("%q: started %v: %s", answer, ok, out.String())
		}
		if im := config.InstructionImports(project); im.Outside != want.loads {
			t.Errorf("%q: %+v", answer, im)
		}
		out.Reset()
		mayStart(".", false, strings.NewReader("n\n"), &out)
		if asked := strings.Contains(out.String(), "[y/n]"); asked != want.again {
			t.Errorf("%q: asked again %v", answer, asked)
		}
	}
}
