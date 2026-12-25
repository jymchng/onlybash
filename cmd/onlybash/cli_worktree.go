package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/worktree"
)

// optionalValue is a flag whose value may be left out (-w/--worktree
// [name], --debug [filter]): set is true either way.
type optionalValue struct {
	set  bool
	name string
}

func (w *optionalValue) String() string   { return w.name }
func (w *optionalValue) IsBoolFlag() bool { return true }

func (w *optionalValue) Set(v string) error {
	w.set = true
	if v != "true" {
		w.name = v
	}
	return nil
}

// joinWorktreeValue turns "-w NAME" into "-w=NAME", as Claude Code's
// optional-value flag reads the next word as the name.
func joinWorktreeValue(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "-w" || a == "--worktree" || a == "-worktree") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			out = append(out, a+"="+args[i+1])
			i++
			continue
		}
		out = append(out, a)
	}
	return out
}

var worktreeNameRE = lazyregexp.New(`^[A-Za-z0-9._-]{1,64}$`)

// hookedWorktree has an approved WorktreeCreate hook make the worktree; ok is
// false when there is none. warn says that one waits for an approval.
func hookedWorktree(ctx context.Context, dir, name string, set *hooks.Set, env map[string]string) (path string, ok bool, warn string, err error) {
	if name == "" {
		name = fmt.Sprintf("wt-%06x", rand.IntN(1<<24))
	}
	if !worktreeNameRE.MatchString(name) || strings.Trim(name, ".") == "" {
		return "", false, "", nil // createWorktree says so
	}
	for _, src := range set.Sources {
		if src.Status != hooks.StatusApproved && src.Status != hooks.StatusDenied && src.Status != hooks.StatusDisabled &&
			slices.ContainsFunc(src.Handlers, func(h hooks.Handler) bool { return h.Event == hooks.WorktreeCreate }) {
			warn = "A WorktreeCreate hook in " + src.Label() + " was not run: " + hooks.HowTo(src)
		}
	}
	run := worktreeHooks(set, dir, env)
	top, _ := worktree.Git(ctx, dir, "rev-parse", "--show-toplevel")
	path, ok, err = run.MakeWorktree(ctx, hooks.Request{}, name, top, func(string, map[string]any) {})
	if ok && err == nil {
		err = worktree.Check(ctx, path, cmp.Or(top, dir))
	}
	return path, ok, warn, err
}

func worktreeHooks(set *hooks.Set, dir string, env map[string]string) *hooks.Runner {
	run := hooks.NewRunner(set, dir, func(string, string, json.RawMessage) bool { return true })
	run.Env = env
	return run
}

// createWorktree makes (or reuses) <repo>/.onlybash/worktrees/<name> on
// branch worktree-<name>, as Claude Code's --worktree does under
// .claude/worktrees. base is the commit to start from; "" is the remote's
// default branch when fresh, else HEAD.
func createWorktree(ctx context.Context, dir, name, base string, fresh bool) (*worktree.Tree, error) {
	if _, err := worktree.Git(ctx, dir, "rev-parse", "--show-toplevel"); err != nil {
		if strings.Contains(err.Error(), "includeIf") {
			return nil, err
		}
		return nil, errs.Errorf("can only use --worktree in a git repository, but %s is not a git repository", dir)
	}
	if name == "" {
		name = fmt.Sprintf("wt-%06x", rand.IntN(1<<24))
	}
	if !worktreeNameRE.MatchString(name) || strings.Trim(name, ".") == "" {
		return nil, errs.Errorf("invalid worktree name %q: use letters, digits, '.', '_' and '-'", name)
	}
	set := config.Worktrees(dir, config.FlagSettings())
	t, err := worktree.Add(ctx, dir, name, worktree.Options{Branch: "worktree-" + name, Base: base, Fresh: fresh, Reuse: true,
		Link: set.SymlinkDirectories, Sparse: set.SparsePaths})
	if err != nil {
		return nil, errs.Errorf("create worktree %s: %w", name, err)
	}
	return t, nil
}

// branchOf is the branch checked out in dir, or "".
func branchOf(ctx context.Context, dir string) string {
	branch, _ := worktree.Git(ctx, dir, "branch", "--show-current")
	return branch
}
