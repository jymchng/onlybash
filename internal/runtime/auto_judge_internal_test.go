package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What is cut away is named, so that a long script does not look harmless.
func TestTheJudgeIsToldWhatItDoesNotSee(t *testing.T) {
	if s := cutForJudge(strings.Repeat("é", 1000)+"rm -rf ~", 1999); !strings.HasSuffix(s, "é\n[CUT HERE: 9 more bytes that you cannot see]") {
		t.Fatalf("%q", s[len(s)-80:])
	}
	if s := cutForJudge("short", 5); s != "short" {
		t.Fatal(s)
	}
}

// Remotes count as they were when the first call in a folder was judged. One
// added later does not, not in a worktree either; after /cd those of the new
// folder do.
func TestRemotesAsTheyWere(t *testing.T) {
	remote := func(name string) string {
		return "[remote \"" + name + "\"]\n\turl = https://example.com/" + name + "\n"
	}
	write := func(text string, path ...string) {
		t.Helper()
		p := filepath.Join(path...)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	repo, tree, other, plain := filepath.Join(dir, "repo"), filepath.Join(dir, "tree"), filepath.Join(dir, "other"), filepath.Join(dir, "plain")
	write(remote("first"), repo, ".git", "config")
	write(remote("second"), other, ".git", "config")
	write("x", plain, "file")
	r, j := NewModes(), &Judge{Conversation: "ses_a"}
	has := func(folder, want, not string) {
		t.Helper()
		if got := r.remotes(j, folder); want != "" && !strings.Contains(got, want) || strings.Contains(got, not) || want == "" && got != "" {
			t.Errorf("%s: %q", filepath.Base(folder), got)
		}
	}
	has(repo, "first", "added")
	has(plain, "", "added")
	write(remote("first")+remote("added"), repo, ".git", "config")
	write(remote("added"), plain, ".git", "config")
	write("gitdir: "+filepath.Join(repo, ".git", "worktrees", "tree")+"\n", tree, ".git")
	write("../..\n", repo, ".git", "worktrees", "tree", "commondir")
	has(repo, "first", "added")
	has(plain, "", "added")
	has(tree, "first", "added")
	has(other, "second", "added") // after /cd
}
