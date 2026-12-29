package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// A subagent's worktree outlives its first turn when it is written to again,
// and others can work in it: the agents it starts without one of their own. So
// its turns are counted, and the last to end removes it if nothing changed.

// treeUsers are the turns in each worktree, by path.
type treeUsers struct {
	mu sync.Mutex
	n  map[string]int
}

func (u *treeUsers) enter(path string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.n == nil {
		u.n = map[string]int{}
	}
	u.n[path]++
}

// agentTree is the subagent's worktree that dir is in, nil for none.
func agentTree(dir string) *worktree {
	mark := filepath.FromSlash("/" + worktreeDir + "/agent-")
	at := strings.LastIndex(dir, mark)
	if at < 0 {
		return nil
	}
	name, _, _ := strings.Cut(dir[at+len(mark):], string(filepath.Separator))
	return &worktree{Path: dir[:at+len(mark)] + name, Dir: dir, Branch: ownBranch("agent-" + name).Branch, repo: dir[:at]}
}

// enterTree keeps the worktree that a task with meta works in, and makes it
// again when it is gone: the subagent had changed nothing in its first turn. In
// the session's own folder, where the turn would run otherwise, nobody finds
// what it writes. leave says what the turn leaves there; with tidy it removes a
// worktree without changes that nobody else works in.
func (e *Executor) enterTree(ctx context.Context, meta map[string]string, tidy bool) (leave func() (note string), err error) {
	w := agentTree(meta[ProjectDirKey])
	if w == nil {
		return func() string { return "" }, nil
	}
	e.trees.enter(w.Path) // before the look: from here on nobody removes it
	e.trees.mu.Lock()
	defer e.trees.mu.Unlock()
	if _, err := os.Lstat(w.Path); os.IsNotExist(err) {
		set := config.Worktrees(settingsDir(&core.Task{Metadata: meta}), taskFlag(&core.Task{Metadata: meta}))
		o := ownBranch(filepath.Base(w.Path))
		o.Reuse, o.Link, o.Sparse = true, set.SymlinkDirectories, set.SparsePaths
		if _, err := git(ctx, w.repo, "worktree", "prune"); err != nil { // it may still be listed
			slog.Debug("prune worktrees", "dir", w.repo, "err", err)
		}
		if _, err := addWorktree(ctx, w.repo, filepath.Base(w.Path), o); err != nil {
			e.trees.n[w.Path]--
			return nil, errs.Errorf("the worktree of this subagent, %s, is gone and cannot be made again: %w", w.Path, err)
		}
	}
	return func() string {
		if tidy {
			return e.leaveTree(ctx, w)
		}
		e.trees.mu.Lock()
		defer e.trees.mu.Unlock()
		e.trees.n[w.Path]--
		return ""
	}, nil
}

// leaveTree is the end of a turn in w. While others work there it stays.
func (e *Executor) leaveTree(ctx context.Context, w *worktree) string {
	e.trees.mu.Lock()
	defer e.trees.mu.Unlock()
	if e.trees.n[w.Path]--; e.trees.n[w.Path] > 0 {
		return w.left(ctx)
	}
	delete(e.trees.n, w.Path)
	return w.finish(ctx)
}

// lastReason is the end of what git said, such as "No space left on device":
// before it are its command and paths, which are in the log and differ for
// each of many agents.
func lastReason(err error) string {
	s := strings.TrimSpace(err.Error())
	return strings.TrimSpace(s[strings.LastIndex(s, ": ")+1:])
}
