package worktree

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pin"
)

// Dir is where worktrees are, in the repository they are of.
const Dir = ".onlybash/worktrees"

// Tree is a worktree that git made.
type Tree struct {
	Path   string // its top
	Dir    string // the folder in it that dir is in the main checkout
	Branch string
	Base   string   // the commit it started from; "" for one that was there before
	Repo   string   // the top of the checkout it was made from
	Notes  []string // for the person: what is not as they may expect
}

// Options say how Add makes a worktree.
type Options struct {
	Branch string // the new branch
	Base   string // the commit or ref to start from; "" is HEAD
	Fresh  bool   // start from the remote's default branch, when Base is ""
	Reuse  bool   // go on in the worktree, or on the branch, when it is there
	// Link are folders of the checkout that the worktree gets as links, and
	// Sparse the only ones it has; both relative to the repository's top.
	Link, Sparse []string
}

// addMu has worktrees made one after another: git locks the repository, so
// agents started together would fail.
var addMu sync.Mutex

// Add makes the worktree .onlybash/worktrees/<name> of dir's repository. The
// caller has checked name. It fails outside git and without a commit.
func Add(ctx context.Context, dir, name string, o Options) (*Tree, error) {
	addMu.Lock()
	defer addMu.Unlock()
	top, err := Git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	top = filepath.FromSlash(top)
	home := top
	if at := strings.LastIndex(top, filepath.FromSlash("/"+Dir+"/agent-")); at >= 0 && !o.Reuse {
		// Beside another subagent's, not inside it: with that this one would go, too.
		home = top[:at]
	}
	t := &Tree{Path: filepath.Join(home, filepath.FromSlash(Dir), name), Branch: o.Branch, Repo: home}
	// A link that came with the repository could lead the files out of it.
	for at := t.Path; at != home; at = filepath.Dir(at) {
		if info, err := os.Lstat(at); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, errs.Errorf("%s is a link, so no worktree is made there", at)
		}
	}
	if o.Reuse {
		if _, err := os.Lstat(filepath.Join(t.Path, ".git")); err == nil {
			if err := Check(ctx, t.Path, top); err != nil {
				return nil, err
			}
			t.Branch, _ = Git(ctx, t.Path, "branch", "--show-current")
			t.place(ctx, dir)
			return t, nil
		}
	}
	_, err = Git(ctx, top, "rev-parse", "--verify", "--quiet", "refs/heads/"+t.Branch)
	there := err == nil
	base := o.Base
	if base == "" && o.Fresh && !there {
		var note string
		if base, note = freshBase(ctx, top); note != "" {
			t.Notes = append(t.Notes, note)
		}
	}
	if base == "" {
		base = "HEAD"
	}
	if t.Base, err = Git(ctx, top, "rev-parse", "--verify", "--end-of-options", base+"^{commit}"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o755); err != nil {
		return nil, err
	}
	// Ignore everything here, this file included, so that worktrees never
	// show in the project's git status.
	ignore := filepath.Join(filepath.Dir(t.Path), ".gitignore")
	if _, err := os.Lstat(ignore); os.IsNotExist(err) {
		_ = os.WriteFile(ignore, []byte("*\n"), 0o644)
	}
	args := []string{"worktree", "add", "-b", t.Branch, t.Path, t.Base}
	switch {
	case there && !o.Reuse:
		return nil, errs.Errorf("branch %s already exists", t.Branch)
	case there:
		args = []string{"worktree", "add", t.Path, t.Branch}
	}
	if len(o.Sparse) > 0 {
		args = slices.Insert(args, 2, "--no-checkout")
	}
	var failed error
	for attempt := 0; attempt < 3; attempt++ { // another git may hold the lock
		if _, err = Git(ctx, top, args...); err == nil {
			failed = nil
			break
		}
		if failed == nil {
			failed = err
		}
		// A failed add can leave the new branch behind: without this a
		// retry says that the branch exists and hides the real error.
		_, _ = Git(ctx, top, "worktree", "prune")
		if !there {
			_, _ = Git(ctx, top, "branch", "-D", t.Branch)
		}
		time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
	}
	if failed != nil {
		return nil, failed
	}
	if there {
		t.Base = ""
	}
	if len(o.Sparse) > 0 {
		notes, err := checkOut(ctx, t.Path, o.Sparse)
		if err != nil {
			_ = Remove(ctx, top, t.Path, "")
			if !there {
				_, _ = Git(ctx, top, "branch", "-D", t.Branch)
			}
			return nil, err
		}
		t.Notes = append(t.Notes, notes...)
	}
	t.place(ctx, dir)
	if pin.OfPullRequest(t.Path) {
		if len(o.Link) > 0 {
			t.Notes = append(t.Notes, "The folders of worktree.symlinkDirectories were not linked, because this is somebody's pull request, whose code could change them.")
		}
		// They may hold secrets, and its code may be a stranger's.
		if _, err := os.Lstat(filepath.Join(top, includeFile)); err == nil {
			t.Notes = append(t.Notes, "The files that "+includeFile+" names were not copied, because this is somebody's pull request. Copy what you need yourself.")
		}
	} else if note := includeNote(copyIncluded(ctx, top, t.Path)); note != "" {
		t.Notes = append(t.Notes, note)
	}
	if !pin.OfPullRequest(t.Path) {
		t.Notes = append(t.Notes, link(ctx, top, t.Path, o.Link)...)
	}
	if note := filterNote(ctx, top); note != "" {
		t.Notes = append(t.Notes, note)
	}
	return t, nil
}

var toldFilters sync.Map // the repositories filterNote was about

// filterNote says once for a repository that its own filters did not run.
func filterNote(ctx context.Context, top string) string {
	if config.TrustedRepository(top) {
		return ""
	}
	if own, _ := run(ctx, top, cleanEnv(), "config", "--local", "--name-only", "--get-regexp", `^filter\.`); own == "" {
		return ""
	}
	if _, told := toldFilters.LoadOrStore(top, true); told {
		return ""
	}
	return "You have not trusted this repository, so its git filters did not run: Git LFS files, for example, stay pointers in its worktrees. If you trust it, run: " + config.TrustCommand(top)
}

// place sets Dir. Git says where in the repository dir is, because dir may
// reach it through a link.
func (t *Tree) place(ctx context.Context, dir string) {
	t.Dir = t.Path
	if rel, err := Git(ctx, dir, "rev-parse", "--show-prefix"); err == nil && rel != "" {
		in := filepath.Join(t.Path, filepath.FromSlash(rel))
		if info, err := os.Stat(in); err == nil && info.IsDir() {
			t.Dir = in
		}
	}
}
