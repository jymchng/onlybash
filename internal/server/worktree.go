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
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/store"
)

// worktreeDir is where subagent worktrees live, inside the repository.
const worktreeDir = ".onlybash/worktrees"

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
	Base   string // the commit it started from
	repo   string // the main repository's root
	hooked bool   // a WorktreeCreate hook made it, so OnlyBash never removes it
}

// makeWorktree makes a worktree for work in dir: a WorktreeCreate hook that
// the person approved for the task's folder does it, else git.
func (e *Executor) makeWorktree(ctx context.Context, task *core.Task, session *core.Session, dir, name string, emit hooks.Emit) (*worktree, error) {
	run, request, err := e.sessionHooks(ctx, session, task)
	if err != nil {
		return nil, err
	}
	r, _ := run.(*hooks.Runner)
	if r == nil {
		return addWorktree(ctx, dir, name)
	}
	top, _ := git(ctx, dir, "rev-parse", "--show-toplevel")
	path, ok, err := r.MakeWorktree(ctx, request(hooks.WorktreeCreate), name, top, emit)
	switch {
	case !ok:
		return addWorktree(ctx, dir, name)
	case err != nil:
		return nil, errs.Errorf("%w%w", errHookedWorktree, err)
	}
	return &worktree{Path: path, Dir: path, hooked: true}, nil
}

// errHookedWorktree marks a WorktreeCreate hook that failed: the work does
// not go on in the shared folder then.
var errHookedWorktree = errors.New("")

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", errs.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// worktreeMu serialises worktree creation: git locks the repository while
// adding one, so agents spawned together would otherwise race and fail.
var worktreeMu sync.Mutex

// addWorktree checks out HEAD of dir's repository into a new worktree on
// branch onlybash/<name>. It fails when dir is not in a git repository
// with at least one commit.
func addWorktree(ctx context.Context, dir, name string) (*worktree, error) {
	worktreeMu.Lock()
	defer worktreeMu.Unlock()
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	base, err := git(ctx, top, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	root := filepath.Join(top, filepath.FromSlash(worktreeDir))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	// Ignore everything here, this file included, so the worktrees never
	// show in the project's git status.
	ignore := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(ignore); os.IsNotExist(err) {
		_ = os.WriteFile(ignore, []byte("*\n"), 0o644)
	}
	wt := &worktree{Path: filepath.Join(root, name), Branch: "onlybash/" + name, Base: base, repo: top}
	if _, err := git(ctx, top, "rev-parse", "--verify", "--quiet", "refs/heads/"+wt.Branch); err == nil {
		return nil, errs.Errorf("branch %s already exists", wt.Branch)
	}
	var firstErr error
	for attempt := 0; attempt < 3; attempt++ { // another git process may hold the lock
		_, addErr := git(ctx, top, "worktree", "add", "-b", wt.Branch, wt.Path, base)
		if addErr == nil {
			firstErr = nil
			break
		}
		if firstErr == nil {
			firstErr = addErr
		}
		// A failed add can leave the new branch behind (for example when
		// the folder cannot be created): remove it, or every retry fails
		// with "branch already exists" and hides the real error.
		_, _ = git(ctx, top, "worktree", "prune")
		_, _ = git(ctx, top, "branch", "-D", wt.Branch)
		time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
	}
	if firstErr != nil {
		return nil, firstErr
	}
	wt.Dir = wt.Path
	// Git's own answer: dir may reach the repository through a link.
	if rel, err := git(ctx, dir, "rev-parse", "--show-prefix"); err == nil && rel != "" {
		wt.Dir = filepath.Join(wt.Path, filepath.FromSlash(rel))
	}
	return wt, nil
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
