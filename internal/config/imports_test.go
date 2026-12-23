package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutsideImportsAnswer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	sub := filepath.Join(repo, "sub")
	for _, d := range []string{filepath.Join(repo, ".git"), sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if im := InstructionImports(repo); im.Outside || im.Declined || im.Dir == "" {
		t.Fatalf("before: %+v", im)
	}
	if err := AnswerOutsideImports(sub, true); err != nil {
		t.Fatal(err)
	}
	// Once for the project; it is no trust in the repository.
	if im := InstructionImports(repo); !im.Outside || TrustedRepository(repo) {
		t.Fatalf("after yes: %+v", im)
	}
	if im := InstructionImports(t.TempDir()); im.Outside {
		t.Fatal("another folder got the answer")
	}
	if err := AnswerOutsideImports(repo, false); err != nil {
		t.Fatal(err)
	}
	if im := InstructionImports(sub); im.Outside || !im.Declined {
		t.Fatalf("after no: %+v", im)
	}
	if err := ForgetFolder(repo); err != nil {
		t.Fatal(err)
	}
	if im := InstructionImports(repo); im.Outside || im.Declined {
		t.Fatalf("forgotten: %+v", im)
	}
}

// A link must not bring OnlyBash's keys or sessions into a prompt.
func TestOwnFilesAreNotImported(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	refuse := InstructionImports(t.TempDir()).Refuse
	for path, want := range map[string]bool{
		filepath.Join(home, "auth.json"): true, filepath.Join(home, "sessions", "x", "key"): true,
		filepath.Join(home, "notes.md"): false, filepath.Join(t.TempDir(), "package.json"): false,
	} {
		if got := refuse(path) != ""; got != want {
			t.Errorf("%s: refused %v", path, got)
		}
	}
}
