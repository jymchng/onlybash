package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// copyOf stores a session that /fork made of another one.
func (h *hookHarness) copyOf(id, from string) {
	h.t.Helper()
	if err := h.srv.Store.CreateSession(context.Background(), &core.Session{ID: id, AgentID: "agt_spawner", CopyOf: from, Workspace: h.project, CreatedAt: core.Now(), Version: 1}); err != nil {
		h.t.Fatal(err)
	}
}

// Card #432: a copy made with /fork changes no file next to the conversation
// it came from; it makes a worktree first, with the commits that are here, and
// that is not removed with work in it unasked.
func TestCopyWorksInItsOwnWorktree(t *testing.T) {
	h := treeHarness(t,
		toolCalls(`enter_worktree {"name":"first"}`),
		toolCalls(`write {"path":"b.txt","content":"x"}`, "bash echo x > b.txt", "bash cat a.txt", `enter_worktree {"name":"own"}`, `write {"path":"b.txt","content":"x"}`),
		toolCalls(`write {"path":"c.txt","content":"x"}`, `exit_worktree {"action":"remove"}`),
	)
	h.srv.executor.engineOpts.FileTools = true
	auto := map[string]string{"permission_mode": "bypassPermissions"}
	from := h.turn("", "one", auto).SessionID
	h.copyOf("ses_copy", from)
	before := len(h.fake.Requests())
	h.turn("ses_copy", "two", auto)
	system := h.fake.Requests()[before].System
	for _, want := range []string{"This conversation is a copy", filepath.Join(h.project, ".onlybash", "worktrees", "first"), "git switch -c NEW-NAME worktree-first"} {
		if !strings.Contains(system, want) {
			t.Errorf("the copy is not told %q", want)
		}
	}
	if strings.Count(h.lastResults(), "Call enter_worktree first") != 2 {
		t.Errorf("an edit beside the original: %s", h.lastResults())
	}
	own := filepath.Join(h.project, ".onlybash", "worktrees", "own")
	if _, err := os.Stat(filepath.Join(h.project, "b.txt")); err == nil {
		t.Error("the file was written in the shared folder")
	}
	h.turn("ses_copy", "three", auto)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(own, name)); err != nil {
			t.Errorf("%v\n%s", err, h.lastResults())
		}
	}
	if wt := h.stored("ses_copy").Worktree; wt == nil || wt.Path != own || !strings.Contains(h.lastResults(), "user's yes") {
		t.Errorf("%+v\n%s", wt, h.lastResults())
	}
}

func TestCopyWorksInPlace(t *testing.T) {
	for name, set := range map[string]func(h *hookHarness){
		"the settings say so": func(h *hookHarness) {
			h.write(filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json"), `{"worktree":{"bgIsolation":"none"}}`)
		},
		"not a repository": func(h *hookHarness) {
			if err := os.RemoveAll(filepath.Join(h.project, ".git")); err != nil {
				h.t.Fatal(err)
			}
		},
		"in a linked worktree": func(h *hookHarness) {
			dir := filepath.Join(h.t.TempDir(), "tree")
			if out, err := exec.Command("git", "-C", h.project, "worktree", "add", "-q", dir).CombinedOutput(); err != nil {
				h.t.Fatal(string(out))
			}
			h.project = dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := treeHarness(t, toolCalls("bash echo x > b.txt"))
			set(h)
			h.copyOf("ses_copy", "ses_gone")
			h.turn("ses_copy", "one", map[string]string{"permission_mode": "bypassPermissions"})
			if _, err := os.Stat(filepath.Join(h.project, "b.txt")); err != nil {
				t.Errorf("%v\n%s", err, h.lastResults())
			}
		})
	}
}
