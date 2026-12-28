package server

import (
	"context"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	trees "github.com/jymchng/onlybash/internal/worktree"
)

// ownTree is what a copy made with /fork is told while it works in the folder
// of the conversation it came from: to make a worktree of its own before it
// changes files (card #432). "" when it may work in place: worktree.bgIsolation
// is "none", it is in a worktree, or no worktree can be made here.
func (e *Executor) ownTree(ctx context.Context, task *core.Task, session *core.Session) string {
	if session.CopyOf == "" || session.Branched || session.Worktree != nil {
		return ""
	}
	dir := projectWorkdir(task)
	if _, top := madeIn(dir); top != "" || config.Worktrees(settingsDir(task), taskFlag(task)).BgIsolation == config.IsolateNone {
		return ""
	}
	if _, err := git(ctx, dir, "rev-parse", "--verify", "HEAD"); err != nil {
		run, _, err := e.sessionHooks(ctx, session, task)
		if r, _ := run.(*hooks.Runner); err != nil || r == nil || !r.Has(hooks.WorktreeCreate) {
			return ""
		}
	} else if _, linked := trees.Main(ctx, dir); linked {
		return ""
	}
	text := `## A copy of another conversation
This conversation is a copy, and the one it was made from goes on beside it in the same folder. Before you change a file of the project, with an edit or with a command, call enter_worktree once and make your changes in that worktree. Until then changes in this folder are refused. To read, search and answer you need no worktree. It starts from the current commit unless the settings say otherwise, so changes in this folder that are not committed are not in it. When you are done, commit your work there and tell the user the branch, unless their instructions leave git to them.`
	if from, err := e.srv.Store.GetSession(ctx, session.CopyOf); err == nil && from.Worktree != nil {
		text += "\nThe other conversation works in the worktree " + from.Worktree.Path + ": do not enter it, and change and run nothing there."
		if branch, err := git(ctx, from.Worktree.Path, "branch", "--show-current"); err == nil && branch != "" {
			text += " If your task builds on its work, start from its branch: in your new worktree run git switch -c NEW-NAME " + branch + " before anything else."
		}
	}
	return text
}
