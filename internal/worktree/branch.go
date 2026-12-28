package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Branch is the branch checked out in dir, "" for none. It reads the
// repository's files only: git, which could start a program of a repository
// that nobody trusted, does not run.
func Branch(dir string) string {
	for at := filepath.Clean(dir); ; at = filepath.Dir(at) {
		git := filepath.Join(at, ".git")
		info, err := os.Stat(git)
		if err != nil {
			if at == filepath.Dir(at) {
				return ""
			}
			continue
		}
		if !info.IsDir() { // a linked worktree or a submodule
			to, ok := strings.CutPrefix(readShort(git), "gitdir:")
			if !ok {
				return ""
			}
			if git = filepath.FromSlash(strings.TrimSpace(to)); !filepath.IsAbs(git) {
				git = filepath.Join(at, git)
			}
		}
		branch, ok := strings.CutPrefix(readShort(filepath.Join(git, "HEAD")), "ref: refs/heads/")
		if !ok {
			return ""
		}
		return branch
	}
}

// readShort is the text of a file of git's that holds one line.
func readShort(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// List are the tops of all worktrees of dir's repository, the main checkout
// too; nil outside git.
func List(ctx context.Context, dir string) (tops []string) {
	out, err := Git(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	for entry := range strings.SplitSeq(strings.ReplaceAll(out, "\r", ""), "\n\n") {
		if path, ok := strings.CutPrefix(strings.SplitN(entry, "\n", 2)[0], "worktree "); ok && !strings.Contains(entry, "\nbare") {
			tops = append(tops, filepath.FromSlash(path))
		}
	}
	return tops
}
