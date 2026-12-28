package tui

// A conversation named in `--resume NAME` and `/resume NAME` is looked up in
// the other worktrees of the repository, too (card #466).

import (
	"context"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/worktree"
)

// NamedInTrees are the tasks of the conversations that are called name and
// belong to another worktree of dir's repository. titles are the names of all
// conversations: only when one fits is the rest read. The folders of a server
// on another machine (remote) are not here.
func NamedInTrees(ctx context.Context, c *client.Client, dir, name string, titles map[string]string, remote bool) ([]*core.Task, error) {
	fits := func(id string) bool { return strings.EqualFold(titles[id], name) }
	some := false
	for id := range titles {
		some = some || fits(id)
	}
	if !some || remote {
		return nil, nil
	}
	tops := worktree.List(ctx, dir)
	if len(tops) < 2 {
		return nil, nil
	}
	tasks, err := c.AllConversations(ctx)
	return slices.DeleteFunc(tasks, func(t *core.Task) bool {
		at := t.Metadata["project_dir"]
		return !fits(t.SessionID) || at == "" || at == dir || !inTrees(tops, at)
	}), err
}

// OpensThere reports whether a conversation of dir opens in dir: one whose
// folder is gone opens where the person is.
func OpensThere(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// named finds the conversation called name among rows and in the other
// worktrees. several says that more than one is called so, trees that one of
// them is in another worktree. One that is archived counts only when no other
// is called so.
func named(ctx context.Context, c *client.Client, dir, name, current string, rows []resumeRow, hidden map[string]bool, remote bool) (pick *resumeRow, several, trees bool, err error) {
	var fits []resumeRow
	for _, r := range rows {
		if strings.EqualFold(r.title, name) {
			fits = append(fits, r)
		}
	}
	if !remote {
		sessions, err := c.ListSessions(ctx, map[string]string{"named": "true", "slim": "true"})
		if err != nil {
			return nil, false, false, err
		}
		titles := map[string]string{}
		for _, s := range sessions {
			titles[s.ID] = s.Title
		}
		tasks, err := NamedInTrees(ctx, c, dir, name, titles, false)
		if err != nil {
			return nil, false, false, err
		}
		fits = append(fits, conversationRows(tasks, titles, current, func(string) bool { return true })...)
	}
	if shown := slices.DeleteFunc(slices.Clone(fits), func(r resumeRow) bool { return hidden[r.id] }); len(shown) > 0 {
		fits = shown
	}
	for i := range fits {
		trees = trees || fits[i].dir != dir
	}
	if len(fits) == 1 {
		return &fits[0], false, trees, nil
	}
	return nil, len(fits) > 1, trees, nil
}
