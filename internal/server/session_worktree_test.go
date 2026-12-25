package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pin"
)

func toolCalls(calls ...string) (out []model.FakeTurn) {
	for i, c := range calls {
		name, args, _ := strings.Cut(c, " ")
		if name == "bash" {
			data, _ := json.Marshal(map[string]string{"command": args})
			args = string(data)
		}
		out = append(out, model.FakeTurn{ToolCalls: []model.ToolCall{{ID: fmt.Sprintf("c%d", i), Name: name, Arguments: args}}})
	}
	return append(out, model.FakeTurn{Text: "done"})
}

// treeHarness has a project in git with one commit.
func treeHarness(t *testing.T, turns ...[]model.FakeTurn) *hookHarness {
	var script []model.FakeTurn
	for _, turn := range turns {
		script = append(script, turn...)
	}
	h := newHookHarness(t, script)
	h.project = pin.Resolved(h.project)
	h.write(filepath.Join(h.project, "a.txt"), "a\n")
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.test"}, {"add", "a.txt"}, {"commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", h.project}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	return h
}

func (h *hookHarness) stored(id string) *core.Session {
	h.t.Helper()
	s, err := h.srv.Store.GetSession(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

// lastResults are what the tools of the last turn answered.
func (h *hookHarness) lastResults() string {
	reqs := h.fake.Requests()
	var b strings.Builder
	for _, m := range reqs[len(reqs)-1].Messages {
		if m.Role == model.RoleTool {
			b.WriteString(m.Content + "\n")
		}
	}
	return b.String()
}

// The conversation goes into a worktree in the middle of a turn, stays there
// in the next, does nothing in the main checkout, and comes back.
func TestConversationInAWorktree(t *testing.T) {
	h := treeHarness(t,
		toolCalls(`enter_worktree {"name":"try"}`, "bash echo new > b.txt; pwd", "bash cd ../../.. && touch wrong.txt"),
		toolCalls("bash pwd > where.txt", `enter_worktree {"name":"other"}`),
		toolCalls(`exit_worktree {"action":"keep"}`, "bash echo x > back.txt"),
	)
	auto := map[string]string{"permission_mode": "auto"}
	tree := filepath.Join(h.project, ".onlybash", "worktrees", "try")
	first := h.turn("", "one", auto)
	id := first.SessionID
	wt := h.stored(id).Worktree
	if wt == nil || wt.Path != tree || wt.From != h.project || wt.Branch != "worktree-try" || wt.Base == "" || !wt.Made {
		t.Fatalf("%+v\n%s", wt, h.lastResults())
	}
	if first.Metadata[ProjectDirKey] != tree || first.Metadata[SettingsDirKey] != h.project {
		t.Errorf("%v", first.Metadata)
	}
	for path, want := range map[string]bool{filepath.Join(tree, "b.txt"): true, filepath.Join(h.project, "b.txt"): false, filepath.Join(h.project, "wrong.txt"): false} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: %v\n%s", path, err, h.lastResults())
		}
	}
	h.turn(id, "two", auto) // the client still names the project
	if data, _ := os.ReadFile(filepath.Join(tree, "where.txt")); strings.TrimSpace(string(data)) != tree {
		t.Errorf("the next turn worked in %q\n%s", data, h.lastResults())
	}
	if got := h.lastResults(); !strings.Contains(got, "in a worktree already") {
		t.Errorf("a worktree in a worktree: %s", got)
	}
	last := h.turn(id, "three", auto)
	if _, err := os.Stat(filepath.Join(h.project, "back.txt")); err != nil || h.stored(id).Worktree != nil || last.Metadata[SettingsDirKey] != "" {
		t.Errorf("%v %+v %v\n%s", err, h.stored(id).Worktree, last.Metadata, h.lastResults())
	}
	if _, err := os.Stat(tree); err != nil {
		t.Error("keep removed it")
	}
}

// Work in a worktree is not removed without the person's yes; a clean one is.
func TestRemoveWorktree(t *testing.T) {
	for name, c := range map[string]struct {
		do   string
		gone bool
	}{
		"clean":       {"true", true},
		"changed":     {"echo x > new.txt", false},
		"commit":      {"echo x > new.txt; git add .; git commit -qm y", false},
		"commit away": {"git checkout -qb else; git commit -q --allow-empty -m y; git checkout -q --detach HEAD~1", true},
		"inner tree":  {"git worktree add -qb in .onlybash/worktrees/in", false},
		"own branch":  {"git commit -q --allow-empty -m y; git checkout -q --detach HEAD~1", false},
	} {
		t.Run(name, func(t *testing.T) {
			h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`, "bash "+c.do, `exit_worktree {"action":"remove"}`))
			id := h.turn("", "one", map[string]string{"permission_mode": "bypassPermissions"}).SessionID
			_, err := os.Stat(filepath.Join(h.project, ".onlybash", "worktrees", "try"))
			if os.IsNotExist(err) != c.gone || (h.stored(id).Worktree == nil) != c.gone {
				t.Errorf("gone %v, in %+v\n%s", os.IsNotExist(err), h.stored(id).Worktree, h.lastResults())
			}
			if !c.gone && !strings.Contains(h.lastResults(), "user's yes") {
				t.Errorf("%s", h.lastResults())
			}
		})
	}
}

// An existing worktree elsewhere needs the person's yes, also in auto mode; a
// folder that is none is refused, and one that is gone is left.
func TestEnterByPath(t *testing.T) {
	h := treeHarness(t, toolCalls(`enter_worktree {"path":"/"}`, `enter_worktree {"path":"PATH"}`),
		toolCalls(`enter_worktree {"path":".onlybash/worktrees/here"}`, `exit_worktree {"action":"remove"}`), toolCalls("bash pwd"))
	id := h.turn("", "one", nil).SessionID
	if got := h.lastResults(); strings.Count(got, "not a worktree of this repository") != 2 {
		t.Errorf("%s", got)
	}
	tree := filepath.Join(h.project, ".onlybash", "worktrees", "here")
	if out, err := exec.Command("git", "-C", h.project, "worktree", "add", "-qb", "here", tree).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	h.turn(id, "two", nil)
	if wt := h.stored(id).Worktree; wt == nil || wt.Path != tree || wt.Made || !strings.Contains(h.lastResults(), "was there before") {
		t.Fatalf("%+v %s", wt, h.lastResults())
	}
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	h.turn(id, "three", nil)
	if h.stored(id).Worktree != nil || !strings.Contains(h.lastResults(), h.project) {
		t.Errorf("%+v %s", h.stored(id).Worktree, h.lastResults())
	}
}

// A worktree that a hook made is removed by the WorktreeRemove hook, after the
// person's yes; one that fails leaves the folder, and the conversation in it.
func TestWorktreeRemoveHook(t *testing.T) {
	for name, c := range map[string]struct {
		cmd  string
		yes  bool
		gone bool
	}{
		"yes":   {`jq -r .worktree_path | xargs rm -r`, true, true},
		"no":    {`jq -r .worktree_path | xargs rm -r`, false, false},
		"fails": {`echo busy >&2; exit 1`, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath("jq"); err != nil {
				t.Skip("no jq")
			}
			h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`, "bash touch here", `exit_worktree {"action":"remove"}`))
			tree := filepath.Join(filepath.Dir(h.project), "made-"+filepath.Base(h.project))
			t.Cleanup(func() { _ = os.RemoveAll(tree) })
			settings, _ := json.Marshal(map[string]any{"hooks": map[string]any{
				"WorktreeCreate": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "mkdir '" + tree + "' && echo '" + tree + "'"}}}},
				"WorktreeRemove": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": c.cmd}}}},
			}})
			h.write(h.shared(), string(settings))
			h.approve()
			answer := "No"
			if c.yes {
				answer = "Yes"
			}
			task := h.submit("", "one", map[string]string{InteractiveKey: "true", "permission_mode": "bypassPermissions"})
			if asked := answerAll(t, h.srv, task, answer); len(asked) != 1 || !strings.Contains(asked[0].Question, tree) {
				t.Errorf("%+v", asked)
			}
			id := waitTask(t, h.srv, task).SessionID
			_, err := os.Stat(tree)
			if os.IsNotExist(err) != c.gone || (h.stored(id).Worktree == nil) != c.gone {
				t.Errorf("gone %v, in %+v\n%s", os.IsNotExist(err), h.stored(id).Worktree, h.lastResults())
			}
		})
	}
}

// Removing the worktree a turn began in is no failure of /rewind.
func TestRemoveWorktreeOfAnEarlierTurn(t *testing.T) {
	h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`), toolCalls(`exit_worktree {"action":"remove"}`))
	id := h.turn("", "one", nil).SessionID
	task := h.turn(id, "two", nil)
	h.srv.executor.flushEvents(task.ID)
	if ev := taskEvents(t, h.srv, task.ID, "snapshot.failed"); len(ev) != 0 || h.stored(id).Worktree != nil {
		t.Errorf("%+v %s", ev, h.lastResults())
	}
}

// Removing a worktree that was there before keeps another branch that is
// checked out in it, and one in which another session is stays.
func TestRemoveReopenedWorktree(t *testing.T) {
	bypass := map[string]string{"permission_mode": "bypassPermissions", InteractiveKey: "true"}
	remove := toolCalls(`enter_worktree {"name":"try"}`, `exit_worktree {"action":"remove"}`)
	h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`, "bash git switch -qc mine && git commit -q --allow-empty -m y"),
		remove, toolCalls(`exit_worktree {"action":"keep"}`), remove)
	tree := filepath.Join(h.project, ".onlybash", "worktrees", "try")
	id := h.turn("", "one", map[string]string{"permission_mode": "bypassPermissions"}).SessionID
	task := h.submit("", "two", bypass)
	if asked := answerAll(t, h.srv, task, "Yes"); len(asked) != 0 {
		t.Errorf("%+v", asked)
	}
	if _, err := os.Stat(tree); err != nil || !strings.Contains(h.lastResults(), id) {
		t.Fatalf("another session is there: %v %s", err, h.lastResults())
	}
	h.turn(id, "three", nil)
	task = h.submit("", "four", bypass)
	if asked := answerAll(t, h.srv, task, "Yes"); len(asked) != 0 {
		t.Errorf("the branch keeps the commit, so nothing is lost: %+v %s", asked, h.lastResults())
	}
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Fatalf("%v %s", err, h.lastResults())
	}
	for branch, there := range map[string]bool{"mine": true, "worktree-try": false} {
		if hasBranch(t, h.project, branch) != there {
			t.Errorf("branch %s: want %v", branch, there)
		}
	}
}

// Worktrees that the server makes follow worktree.symlinkDirectories and
// worktree.sparsePaths, and exit_worktree leaves what a link points to.
func TestWorktreeFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there")
	}
	h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`, "bash cat deps/x; ls", `exit_worktree {"action":"remove"}`))
	h.write(filepath.Join(h.project, ".git", "info", "exclude"), "deps/\n")
	h.write(filepath.Join(h.project, "deps", "x"), "kept")
	h.write(config.SettingsPath(), `{"worktree":{"symlinkDirectories":["deps"],"sparsePaths":["none"]}}`)
	h.turn("", "one", map[string]string{"permission_mode": "auto"})
	if got := h.lastResults(); !strings.Contains(got, "kept") {
		t.Errorf("no link: %s", got)
	}
	if _, err := os.Stat(filepath.Join(h.project, ".onlybash", "worktrees", "try")); err == nil {
		t.Error("the worktree is still there")
	}
	if b, err := os.ReadFile(filepath.Join(h.project, "deps", "x")); string(b) != "kept" {
		t.Errorf("%q %v", b, err)
	}
}
