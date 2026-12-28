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

// Card #483: a rule with paths of a folder above is asked about too, and
// /memory's list says so.
func TestAskAboutRulesAbove(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configHome(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := filepath.Join(home, "work", "repo")
	for name, text := range map[string]string{"work/repo/a.go": "", "work/.claude/rules/go.md": "---\npaths: \"*.go\"\n---\nrule"} {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(project)
	for _, want := range []bool{true, false} {
		var out bytes.Buffer
		mayStart(".", false, strings.NewReader("y\n"), &out)
		if asked := strings.Contains(out.String(), "go.md") && strings.Contains(out.String(), "a rule of "); asked != want {
			t.Errorf("asked %v, want %v: %s", asked, want, out.String())
		}
	}
	if !config.InstructionImports(project).Outside {
		t.Error("the yes is not kept")
	}
}
