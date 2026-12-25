package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pin"
)

// Check refuses a folder as a place to work apart from the main checkout when
// git there acts on another one: `git reset --hard` would then change the
// files of main ("" outside git). A folder without git is fine when no
// repository is around it.
func Check(ctx context.Context, path, main string) error {
	real := pin.Resolved(path)
	if main != "" && within(real, pin.Resolved(main)) {
		return errs.Errorf("%s cannot be a worktree: the project itself is in it", path)
	}
	if !hasRepository(real) {
		return nil
	}
	top, err := Git(ctx, real, "rev-parse", "--show-toplevel")
	if err != nil {
		return errs.Errorf("%s cannot be a worktree, because git cannot say which repository it is: %w", path, err)
	}
	if pin.Resolved(filepath.FromSlash(top)) != real {
		return errs.Errorf("%s cannot be a worktree: git there works on %s", path, top)
	}
	if main == "" {
		return nil
	}
	here, err := Git(ctx, real, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if of, err := Git(ctx, main, "rev-parse", "--absolute-git-dir"); err == nil && pin.Resolved(filepath.FromSlash(of)) == pin.Resolved(filepath.FromSlash(here)) {
		return errs.Errorf("%s cannot be a worktree: it has the same git folder as %s", path, main)
	}
	return nil
}

// hasRepository reports whether dir or a folder above it has a .git.
func hasRepository(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || !os.IsNotExist(err) {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// within reports whether path is dir or below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isListed looks for path in what `git worktree list --porcelain` prints; the
// first entry is the main checkout.
func isListed(list, path string) bool {
	first := true
	for _, line := range strings.Split(list, "\n") {
		if at, ok := strings.CutPrefix(line, "worktree "); ok {
			if !first && pin.Resolved(filepath.FromSlash(strings.TrimSpace(at))) == pin.Resolved(path) {
				return true
			}
			first = false
		}
	}
	return false
}
