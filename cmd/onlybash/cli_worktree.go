package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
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
	run := hooks.NewRunner(set, dir, func(string, string, json.RawMessage) bool { return true })
	run.Env = env
	top, _ := gitOut(ctx, dir, "rev-parse", "--show-toplevel")
	path, ok, err = run.MakeWorktree(ctx, hooks.Request{}, name, top, func(string, map[string]any) {})
	return path, ok, warn, err
}

// createWorktree makes (or reuses) <repo>/.onlybash/worktrees/<name> on
// branch worktree-<name> from HEAD, as Claude Code's --worktree does under
// .claude/worktrees.
func createWorktree(ctx context.Context, dir, name string) (string, error) {
	top, err := gitOut(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errs.Errorf("can only use --worktree in a git repository, but %s is not a git repository", dir)
	}
	if name == "" {
		name = fmt.Sprintf("wt-%06x", rand.IntN(1<<24))
	}
	if !worktreeNameRE.MatchString(name) || strings.Trim(name, ".") == "" {
		return "", errs.Errorf("invalid worktree name %q: use letters, digits, '.', '_' and '-'", name)
	}
	path := filepath.Join(top, ".onlybash", "worktrees", name)
	if fi, err := os.Stat(filepath.Join(path, ".git")); err == nil && !fi.IsDir() {
		return path, nil // an earlier session's worktree: continue in it
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	branch := "worktree-" + name
	args := []string{"worktree", "add", "-b", branch, path, "HEAD"}
	if _, err := gitOut(ctx, top, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		args = []string{"worktree", "add", path, branch}
	}
	if _, err := gitOut(ctx, top, args...); err != nil {
		return "", errs.Errorf("create worktree %s: %w", name, err)
	}
	return path, nil
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", errs.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
