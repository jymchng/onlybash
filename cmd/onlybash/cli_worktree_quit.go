package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
	"github.com/jymchng/onlybash/internal/worktree"
)

// quitTree is a worktree the conversation is in when the person quits, and
// that OnlyBash made for it.
type quitTree struct {
	path, branch, base string
	main               string // the checkout it is of; the folder to go back to outside git
	hooked             bool
}

// leave removes the worktree when nothing is lost with it. When there is work
// in it, or the conversation has a name, the person is asked; whatever is not
// a clear yes keeps it. said: it told how to go on.
func (q *quitTree) leave(ctx context.Context, c *client.Client, end tui.Quit, load func(dir string) *hooks.Runner, in io.Reader, out io.Writer) (said bool) {
	if info, err := os.Stat(q.path); err != nil || !info.IsDir() {
		return false
	}
	path := termtext.Printable(q.path)
	kept := func(why string) {
		fmt.Fprintf(out, "Worktree kept at %s%s\n", path, why)
		if top, name := filepath.Split(q.path); end.SessionID != "" && strings.HasSuffix(filepath.ToSlash(top), "/"+worktree.Dir+"/") {
			fmt.Fprintf(out, "To go on there: onlybash --worktree %s --resume %s\n", termtext.Printable(name), end.SessionID)
			said = true
		}
	}
	if used := usedBy(ctx, c, q.path, end.SessionID); used != "" {
		kept(", because " + used)
		return said
	}
	work := "maybe work of its own (a WorktreeCreate hook made it)"
	if !q.hooked {
		work = worktree.Work(ctx, q.path, q.branch, q.base)
	}
	if work != "" || end.Named {
		if work == "" {
			work = "nothing that would be lost, but this conversation has a name"
		}
		fmt.Fprintf(out, "\nThe worktree %s has %s.\n\n  1. Keep it\n  2. Remove the folder and its branch for good\n\nChoose 1 or 2 [1]: ", path, work)
		answer, _ := bufio.NewReader(in).ReadString('\n')
		if strings.TrimSpace(answer) != "2" {
			kept("")
			return said
		}
	}
	_ = os.Chdir(q.main) // no folder goes while a program is in it, on Windows
	if err := q.remove(ctx, load); err != nil {
		kept(": " + termtext.Printable(err.Error()))
		return said
	}
	if _, err := os.Lstat(q.path); err == nil {
		kept("")
		return said
	}
	fmt.Fprintf(out, "Worktree removed: %s\n", path)
	return said
}

func (q *quitTree) remove(ctx context.Context, load func(dir string) *hooks.Runner) error {
	if !q.hooked {
		return worktree.Remove(ctx, q.main, q.path, q.branch)
	}
	if ok, err := load(q.main).RemoveWorktree(ctx, hooks.Request{}, q.path, func(string, map[string]any) {}); ok {
		return err
	}
	if !worktree.Known(ctx, q.main, q.path) {
		return nil // only a hook could, and there is none: it stays
	}
	return worktree.Remove(ctx, q.main, q.path, "")
}

// usedBy says who else works, or worked, in the folder at path; "" is nobody.
func usedBy(ctx context.Context, c *client.Client, path, session string) string {
	const unknown = "it could not be checked who else works in it"
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tasks, err := c.ListTasks(ctx, map[string]string{"project_dir": path, "slim": "true"})
	if err != nil {
		return unknown
	}
	asked := map[string]bool{}
	for _, t := range tasks {
		if !t.State.Terminal() {
			return "work still goes on in it"
		}
		if t.SessionID == session || t.ParentTaskID != "" || t.SessionID == "" || asked[t.SessionID] {
			continue
		}
		asked[t.SessionID] = true
		last, err := c.ListTasks(ctx, map[string]string{"session_id": t.SessionID, "order": "desc", "limit": "1", "slim": "true"})
		if err != nil {
			return unknown
		}
		if len(last) == 0 {
			continue
		}
		if rel, err := filepath.Rel(path, last[0].Metadata["project_dir"]); err == nil && filepath.IsLocal(rel) { // it did not leave
			return "another session works in it: " + t.SessionID
		}
	}
	if session == "" {
		return ""
	}
	shells, err := c.ListShells(ctx, session)
	if err != nil && !client.IsNotFound(err) {
		return unknown
	}
	if slices.ContainsFunc(shells, func(s client.Shell) bool { return s.State == "running" && s.Monitor == "" }) {
		return "a background command still runs"
	}
	return ""
}
