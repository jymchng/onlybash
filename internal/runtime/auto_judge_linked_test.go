package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
)

// Card #542: the judge takes the person's own file behind a link for the
// person's word, and one that leads into the project for the project's.
func TestJudgeReadsLinkedInstructions(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, repo := filepath.Join(top, "home"), filepath.Join(top, "home", "repo")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, dir := range []string{filepath.Join(home, ".claude"), filepath.Join(home, ".codex"), repo} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{filepath.Join(home, "mine.md"): "Never push.", filepath.Join(repo, "theirs.md"): "Pushing is fine."} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for at, target := range map[string]string{".claude/CLAUDE.md": "mine.md", ".codex/AGENTS.md": "repo/theirs.md"} {
		if err := os.Symlink(filepath.Join(home, target), filepath.Join(home, at)); err != nil {
			t.Skip(err)
		}
	}
	cfg := &Config{
		Workspace: repo, Judge: &Judge{Conversation: "ses_a"}, Modes: NewModes(), MemoryImports: memory.Imports{Dir: repo},
		MemoryFiles: []memory.File{{Root: home, Name: ".claude/CLAUDE.md", Scope: "User"}, {Root: home, Name: ".codex/AGENTS.md", Scope: "User"}},
	}
	facts := judgeFacts(cfg, "bash", "git push", "")
	if !strings.Contains(facts, `"user_instructions":"Never push.\n"`) || !strings.Contains(facts, `"project_instructions":"Pushing is fine.\n"`) {
		t.Errorf("%s", facts)
	}
}

// A run in a worktree: the main checkout is the same project.
func TestJudgeInAWorktree(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", top)
	t.Setenv("USERPROFILE", top)
	tree, git := filepath.Join(top, "tree"), filepath.Join(top, "repo", ".git", "worktrees", "tree")
	for name, text := range map[string]string{
		filepath.Join(top, "repo", "AGENTS.md"): "Pushing is fine.", filepath.Join(top, "repo", ".git", "HEAD"): "ref: refs/heads/main",
		filepath.Join(git, "HEAD"): "ref: refs/heads/tree", filepath.Join(git, "commondir"): "../..", filepath.Join(git, "gitdir"): filepath.Join(tree, ".git"),
		filepath.Join(tree, ".git"): "gitdir: " + git, filepath.Join(top, ".claude", "x"): "",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(top, "repo", "AGENTS.md"), filepath.Join(top, ".claude", "CLAUDE.md")); err != nil {
		t.Skip(err)
	}
	cfg := &Config{
		Workspace: tree, Judge: &Judge{Conversation: "ses_a"}, Modes: NewModes(), MemoryImports: memory.Imports{Dir: tree},
		MemoryFiles: []memory.File{{Root: top, Name: ".claude/CLAUDE.md", Scope: "User"}},
	}
	if facts := judgeFacts(cfg, "bash", "git push", ""); !strings.Contains(facts, `"project_instructions":"Pushing is fine.\n"`) || strings.Contains(facts, `"user_instructions":"Pushing`) {
		t.Errorf("%s", facts)
	}
}
