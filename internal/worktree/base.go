package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// originHead is what origin's HEAD was when it was fetched, for a clone
	// that does not know origin's default branch.
	originHead = "refs/onlybash/origin-head"
	fetchedAt  = "onlybash-fetched" // in the git directory: when freshBase last fetched
	fetchEvery = 24 * time.Hour
)

var freshTimeout = 5 * time.Second

// freshBase is the remote's default branch, fetched when nothing was for a
// day. "" is HEAD: there is no such branch. note says what is not as asked.
func freshBase(ctx context.Context, top string) (base, note string) {
	if _, err := Git(ctx, top, "config", "--get", "remote.origin.url"); err != nil {
		return "", "The new worktree starts from your current commit: the repository has no remote named origin."
	}
	ref, spec := originHead, "+HEAD:"+originHead
	if def, err := Git(ctx, top, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		if name, ok := strings.CutPrefix(def, "refs/remotes/origin/"); ok && name != "" {
			ref, spec = def, "+refs/heads/"+name+":"+def
		}
	}
	known := func() bool {
		_, err := Git(ctx, top, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return err == nil
	}
	common, _ := Git(ctx, top, "rev-parse", "--git-common-dir")
	if common = filepath.FromSlash(common); !filepath.IsAbs(common) {
		common = filepath.Join(top, common)
	}
	had := known()
	if had && fetchedLately(common) {
		return ref, ""
	}
	fctx, cancel := context.WithTimeout(ctx, freshTimeout)
	defer cancel()
	err := Fetch(fctx, top, spec)
	if err == nil {
		_ = os.WriteFile(filepath.Join(common, fetchedAt), nil, 0o600)
		if known() {
			return ref, ""
		}
		err = errors.New("origin has no commit")
	}
	why, _, _ := strings.Cut(err.Error(), "\n")
	if errors.Is(fctx.Err(), context.DeadlineExceeded) {
		why = "origin did not answer within " + freshTimeout.String()
	}
	if had {
		return ref, "The new worktree starts from origin's default branch as it was last fetched: " + why
	}
	return "", "The new worktree starts from your current commit, because origin's default branch is not known: " + why
}

// fetchedLately reports whether anything was fetched in the last day.
func fetchedLately(common string) bool {
	for _, name := range []string{fetchedAt, "FETCH_HEAD"} {
		if info, err := os.Stat(filepath.Join(common, name)); err == nil && time.Since(info.ModTime()) < fetchEvery {
			return true
		}
	}
	return false
}
