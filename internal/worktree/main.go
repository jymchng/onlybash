package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Main tells whether dir is in a linked worktree, and the same folder in the
// main checkout: its top when that has no such folder, and "" for a bare
// repository, which has no main checkout.
func Main(ctx context.Context, dir string) (main string, linked bool) {
	out, err := Git(ctx, dir, "rev-parse", "--git-common-dir", "--show-prefix", "--absolute-git-dir")
	at := strings.Split(out, "\n")
	if err != nil || len(at) != 3 {
		return "", false
	}
	common, own := filepath.FromSlash(at[0]), filepath.FromSlash(at[2])
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	if sameDir(common, own) {
		return "", false
	}
	top, err := Git(ctx, filepath.Dir(common), "rev-parse", "--show-toplevel")
	if top = filepath.FromSlash(top); err != nil || filepath.Base(common) != ".git" || !sameDir(top, filepath.Dir(common)) {
		return "", true
	}
	if sub := filepath.Join(top, filepath.FromSlash(at[1])); isDir(sub) {
		return sub, true
	}
	return top, true
}

func sameDir(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
