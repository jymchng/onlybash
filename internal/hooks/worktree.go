package hooks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// Has reports whether an approved hook waits for the event, whatever its
// matcher.
func (r *Runner) Has(event string) bool {
	return slices.ContainsFunc(r.set.Sources, func(s Source) bool {
		return s.Status == StatusApproved && slices.ContainsFunc(s.Handlers, func(h Handler) bool { return h.Event == event && h.State == "" })
	})
}

// WatchList are the files that the matchers of FileChanged hooks name, each a
// plain name in the working folder, as documented.
func (r *Runner) WatchList() (out []string) {
	for _, src := range r.set.Sources {
		for _, h := range src.Handlers {
			if src.Status != StatusApproved || h.Event != FileChanged || h.State != "" {
				continue
			}
			for _, name := range strings.Split(h.Matcher, "|") {
				if name = strings.TrimSpace(name); name != "" {
					out = append(out, filepath.Join(r.cwd, name))
				}
			}
		}
	}
	return out
}

// MakeWorktree has the WorktreeCreate hooks make a worktree in place of git
// and returns its folder. ok is false when there is no such hook. top is the
// top of the repository, "" without one.
func (r *Runner) MakeWorktree(ctx context.Context, req Request, name, top string, emit Emit) (path string, ok bool, err error) {
	if !r.Has(WorktreeCreate) {
		return "", false, nil
	}
	req.Event, req.More = WorktreeCreate, map[string]any{"name": name}
	out := r.Run(ctx, req, emit)
	if out.Decision == Block {
		return "", true, errs.Errorf("no worktree was made: %s", out.Reason)
	}
	path, err = worktreePath(out.Worktree, r.cwd, top)
	return path, true, err
}

// RemoveWorktree has the WorktreeRemove hooks remove a worktree that a hook
// made. ok is false when there is no such hook. A hook that failed did remove
// it when the folder is gone.
func (r *Runner) RemoveWorktree(ctx context.Context, req Request, path string, emit Emit) (ok bool, err error) {
	if !r.Has(WorktreeRemove) {
		return false, nil
	}
	req.Event, req.More = WorktreeRemove, map[string]any{"worktree_path": path}
	out := r.Run(ctx, req, emit)
	if _, err := os.Lstat(path); out.Decision == Block && !os.IsNotExist(err) {
		return true, errs.Errorf("the worktree stays: %s", out.Reason)
	}
	return true, nil
}

// worktreePath checks the folder that a hook named. A link in the repository
// could lead the work out of it, so none may be on the way.
func worktreePath(path, cwd, top string) (string, error) {
	if path == "" {
		return "", errs.Errorf("no worktree was made: the WorktreeCreate hook did not print its folder")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	} else if slices.ContainsFunc(strings.Split(filepath.ToSlash(path), "/"), func(s string) bool { return s == "." || s == ".." }) {
		return "", errs.Errorf("the WorktreeCreate hook named %s: a full path may not have . or .. in it", path)
	}
	path = filepath.Clean(path)
	if rel, err := filepath.Rel(top, path); top != "" && err == nil && filepath.IsLocal(rel) {
		at := top
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			at = filepath.Join(at, part)
			if info, err := os.Lstat(at); err == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", errs.Errorf("the WorktreeCreate hook named %s, but %s is a link", path, at)
			}
		}
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", errs.Errorf("the WorktreeCreate hook named %s, which is not a folder", path)
	}
	return path, nil
}
