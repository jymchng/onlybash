package worktree

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Work says what would be lost with the worktree at path: "" when there is
// nothing that git knows of. base is the commit it started from.
func Work(ctx context.Context, path, branch, base string) string {
	var what []string
	status, err := Git(ctx, path, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	switch {
	case err != nil:
		return "changes that cannot be counted"
	case status != "":
		what = append(what, fmt.Sprintf("%d changed file(s) not committed", len(strings.Split(status, "\n"))))
	}
	tips := []string{"rev-list", "--count", "HEAD"}
	if branch != "" {
		tips = append(tips, "refs/heads/"+branch)
	}
	out, err := Git(ctx, path, append(tips, "--not", base)...)
	n, bad := strconv.Atoi(out)
	switch {
	case base == "" || err != nil || bad != nil:
		what = append(what, "commits that cannot be counted")
	case n > 0:
		what = append(what, fmt.Sprintf("%d new commit(s)", n))
	}
	// Those of subagents are made in it, where git ignores them.
	if inner, _ := os.ReadDir(filepath.Join(path, filepath.FromSlash(Dir))); slices.ContainsFunc(inner, fs.DirEntry.IsDir) {
		what = append(what, "worktrees inside it")
	}
	return strings.Join(what, " and ")
}

// Remove deletes the worktree at path of the repository at main with all that
// is in it, and branch, "" for none.
func Remove(ctx context.Context, main, path, branch string) error {
	if _, err := Git(ctx, main, "worktree", "remove", "--force", path); err != nil {
		return err
	}
	if branch != "" {
		_, _ = Git(ctx, main, "branch", "-D", branch)
	}
	return nil
}

// Known reports whether path is the top of a worktree of the repository at
// main, and not its main checkout.
func Known(ctx context.Context, main, path string) bool {
	out, err := Git(ctx, main, "worktree", "list", "--porcelain")
	if err != nil {
		return false
	}
	return isListed(out, path)
}
