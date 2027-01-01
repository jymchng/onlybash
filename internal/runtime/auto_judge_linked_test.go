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
