package server

// Project workspaces and subagent worktrees. A run whose client sent its
// folder (task metadata project_dir) works in that folder, as Claude Code
// works where it was started. A subagent of such a run works in its own
// git worktree of the project, on its own branch, so agents running in
// parallel do not trample each other's changes; a worktree the subagent
// left unchanged is removed when it finishes, as Claude Code's are.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/store"
	trees "github.com/jymchng/onlybash/internal/worktree"
)

// worktreeDir is where subagent worktrees live, inside the repository.
const worktreeDir = trees.Dir

// projectWorkdir is the folder a task works in: the client's project
// folder when it sent one that exists (settings "projectWorkspace": false
// keeps every run in its session's own folder), else "".
//
//go:noinline
func projectWorkdir(task *core.Task) string {
	dir, _ := findProjectWorkdir(task)
	return dir
}

// findProjectWorkdir is projectWorkdir for a run that is about to start: an
// error means that it cannot be told whether the run may work in its project,
// and then it may not start.
func findProjectWorkdir(task *core.Task) (string, error) {
	if task == nil {
		return "", nil
	}
	dir := task.Metadata[ProjectDirKey]
	if dir == "" || !filepath.IsAbs(dir) {
		return "", nil
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", nil
	}
	on, err := taskSwitches(task)
	if err != nil {
		return "", errs.Errorf("nothing was run, because a settings file cannot be read that may keep runs out of the project folder (projectWorkspace): %w. "+
			"Correct the file, then try again; `onlybash config check` shows what is wrong", err)
	}
	if !on.ProjectWorkspace {
		return "", nil
	}
	return filepath.Clean(dir), nil
}

// SettingsDirKey is the task metadata key of the folder whose settings
// govern a run when that is not its project_dir: a run in a worktree OnlyBash
// made keeps the settings of the project it came from, whose untracked
// settings.local.json is not in the worktree.
const SettingsDirKey = "settings_dir"

// settingsDir is the folder whose settings files govern a task, or "".
func settingsDir(task *core.Task) string {
	if task == nil {
		return ""
	}
	for _, k := range []string{SettingsDirKey, ProjectDirKey} {
		if d := task.Metadata[k]; filepath.IsAbs(d) {
			return filepath.Clean(d)
		}
	}
	return ""
}

// inheritSettingsDir gives a turn typed in a worktree session (attach, the
// agents hub) the settings_dir of the turn that made the worktree: the
// client only knows the folder. Other folders are left alone.
func (e *Executor) inheritSettingsDir(ctx context.Context, task *core.Task) {
	dir := task.Metadata[ProjectDirKey]
	if task.SessionID == "" || dir == "" || task.Metadata[SettingsDirKey] != "" {
		return
	}
	which := store.TaskFilter{SessionID: task.SessionID}
	if !strings.Contains(filepath.ToSlash(dir), "/"+worktreeDir+"/") {
		// A WorktreeCreate hook makes one anywhere: then the first turn says.
		which.ProjectDir, which.ExactDir, which.Limit = dir, true, 1
	}
	tasks, err := e.srv.Store.ListTasks(ctx, which)
	if err != nil {
		slog.Warn("look up the settings folder", "task_id", task.ID, "err", err)
		return
	}
	for _, t := range tasks {
		if d := t.Metadata[SettingsDirKey]; d != "" && t.Metadata[ProjectDirKey] == dir {
			task.Metadata[SettingsDirKey] = d
			return
		}
	}
}

// worktree is a subagent's checkout.
type worktree struct {
	_      [0]func()
	Path   string // the worktree's root
	Dir    string // the folder the child works in (same subfolder as the parent)
	Branch string
	Base   string   // the commit it started from
	repo   string   // the main repository's root
	notes  []string // for the person
	hooked bool     // a WorktreeCreate hook made it, so OnlyBash never removes it
}

// makeWorktree makes a worktree for work in dir: a WorktreeCreate hook that
// the person approved for the task's folder does it, else git.
func (e *Executor) makeWorktree(ctx context.Context, task *core.Task, session *core.Session, dir, name string, o trees.Options, emit hooks.Emit) (*worktree, error) {
	run, request, err := e.sessionHooks(ctx, session, task)
	if err != nil {
		return nil, err
	}
	set := config.Worktrees(settingsDir(task), taskFlag(task))
	if set.BaseRef != "" {
		o.Fresh = set.BaseRef == config.WorktreeFresh
	}
	o.Link, o.Sparse = set.SymlinkDirectories, set.SparsePaths
	byGit := func() (*worktree, error) {
		w, err := addWorktree(ctx, dir, name, o)
		if err == nil {
			for _, note := range w.notes {
				emit("settings.switches_off", map[string]any{"message": note})
			}
		}
		return w, err
	}
	r, _ := run.(*hooks.Runner)
	if r == nil {
		return byGit()
	}
	top, _ := git(ctx, dir, "rev-parse", "--show-toplevel")
	path, ok, err := r.MakeWorktree(ctx, request(hooks.WorktreeCreate), name, top, emit)
	switch {
	case !ok:
		return byGit()
	case err != nil:
		return nil, errs.Errorf("%w%w", errHookedWorktree, err)
	}
	if err := trees.Check(ctx, path, firstNonEmpty(top, dir)); err != nil {
		return nil, errs.Errorf("%w%w", errHookedWorktree, err)
	}
	return &worktree{Path: path, Dir: path, hooked: true}, nil
}

// errHookedWorktree marks a WorktreeCreate hook that failed: the work does
// not go on in the shared folder then.
var errHookedWorktree = errors.New("")

//go:noinline
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return trees.Git(ctx, dir, args...)
}

// ownBranch is for a worktree of a subagent or a background session. They get
// one unasked, so they start from the current commit, with what is not pushed.
func ownBranch(name string) trees.Options { return trees.Options{Branch: "onlybash/" + name} }

// addWorktree has git make a worktree.
func addWorktree(ctx context.Context, dir, name string, o trees.Options) (*worktree, error) {
	t, err := trees.Add(ctx, dir, name, o)
	if err != nil {
		return nil, err
	}
	return &worktree{Path: t.Path, Dir: t.Dir, Branch: t.Branch, Base: t.Base, repo: t.Repo, notes: t.Notes}, nil
}

// keep is finish for a subagent that ended with err: the error then says where
// its changes are.
func (w *worktree) keep(ctx context.Context, err error) error {
	note := w.finish(ctx)
	if note == "" {
		note = "It had changed nothing, so its worktree is gone."
	}
	return errs.Errorf("%w\n\n%s", err, note)
}

// finish removes the worktree and its branch when the subagent changed
// nothing; otherwise it keeps both and says where the changes are.
func (w *worktree) finish(ctx context.Context) (note string) {
	if w.hooked {
		return "The subagent worked in " + w.Path + ", which a WorktreeCreate hook made. It is kept: review what changed there."
	}
	ctx = context.WithoutCancel(ctx)
	status, serr := git(ctx, w.Path, "status", "--porcelain")
	ahead, aerr := git(ctx, w.Path, "rev-list", "--count", w.Base+"..HEAD")
	n, _ := strconv.Atoi(ahead)
	if serr == nil && aerr == nil && status == "" && n == 0 {
		_, _ = git(ctx, w.repo, "worktree", "remove", "--force", w.Path)
		_, _ = git(ctx, w.repo, "branch", "-D", w.Branch)
		return ""
	}
	var what []string
	if n > 0 {
		what = append(what, fmt.Sprintf("%d new commit(s)", n))
	}
	if status != "" {
		what = append(what, fmt.Sprintf("%d changed file(s) not committed", len(strings.Split(status, "\n"))))
	}
	if len(what) == 0 {
		what = append(what, "changes")
	}
	return fmt.Sprintf("The subagent worked in a git worktree and left %s there: %s (branch %s). Review them there, then merge the branch or copy the changes; remove it with `git worktree remove %s`.",
		strings.Join(what, " and "), w.Path, w.Branch, w.Path)
}
