package runtime_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
)

// Card #483: a rule with paths of a folder above the project loads with a
// file it is for, once the person said yes to files from outside.
func TestRulesAboveLoadWithTheirFiles(t *testing.T) {
	for _, yes := range []bool{false, true} {
		run := scopedRun(t, map[string]string{"work/repo/a.go": "package a", "work/repo/.git/HEAD": "ref: refs/heads/main", "work/.claude/rules/go.md": "---\npaths: \"**/*.go\"\n---\nABOVE"},
			toolTurn(bashCall("1", "cat a.go")), done())
		home, err := filepath.EvalSymlinks(run.workdir)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		repo := filepath.Join(home, "work", "repo")
		run.cfg.Workspace = repo
		run.cfg.MemoryFiles = []memory.File{{Root: repo, Name: "CLAUDE.md", Scope: "Project"}}
		run.cfg.MemoryIndex = memory.Index{Dir: repo, Above: memory.AboveRules(t.Context(), []string{filepath.Join(home, "work")})}
		run.cfg.MemoryImports = memory.Imports{Dir: repo, Outside: yes}
		if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("its own"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := run.next(t)
		if text := added(t, got[len(got)-1]); strings.Contains(text, "ABOVE") != yes {
			t.Errorf("yes %v: %q", yes, text)
		}
	}
}
