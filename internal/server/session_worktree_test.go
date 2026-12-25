package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

// results are what the tools of the last turn answered.
func (h *hookHarness) results() string {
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
		t.Fatalf("%+v\n%s", wt, h.results())
	}
	if first.Metadata[ProjectDirKey] != tree || first.Metadata[SettingsDirKey] != h.project {
		t.Errorf("%v", first.Metadata)
	}
	for path, want := range map[string]bool{filepath.Join(tree, "b.txt"): true, filepath.Join(h.project, "b.txt"): false, filepath.Join(h.project, "wrong.txt"): false} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: %v\n%s", path, err, h.results())
		}
	}
	h.turn(id, "two", auto) // the client still names the project
	if data, _ := os.ReadFile(filepath.Join(tree, "where.txt")); strings.TrimSpace(string(data)) != tree {
		t.Errorf("the next turn worked in %q\n%s", data, h.results())
	}
	if got := h.results(); !strings.Contains(got, "in a worktree already") {
		t.Errorf("a worktree in a worktree: %s", got)
	}
	last := h.turn(id, "three", auto)
	if _, err := os.Stat(filepath.Join(h.project, "back.txt")); err != nil || h.stored(id).Worktree != nil || last.Metadata[SettingsDirKey] != "" {
		t.Errorf("%v %+v %v\n%s", err, h.stored(id).Worktree, last.Metadata, h.results())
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
		"own branch":  {"git commit -q --allow-empty -m y; git checkout -q --detach HEAD~1", false},
	} {
		t.Run(name, func(t *testing.T) {
			h := treeHarness(t, toolCalls(`enter_worktree {"name":"try"}`, "bash "+c.do, `exit_worktree {"action":"remove"}`))
			id := h.turn("", "one", map[string]string{"permission_mode": "bypassPermissions"}).SessionID
			_, err := os.Stat(filepath.Join(h.project, ".onlybash", "worktrees", "try"))
			if os.IsNotExist(err) != c.gone || (h.stored(id).Worktree == nil) != c.gone {
				t.Errorf("gone %v, in %+v\n%s", os.IsNotExist(err), h.stored(id).Worktree, h.results())
			}
			if !c.gone && !strings.Contains(h.results(), "user's yes") {
				t.Errorf("%s", h.results())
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
	if got := h.results(); strings.Count(got, "not a worktree of this repository") != 2 {
		t.Errorf("%s", got)
	}
	tree := filepath.Join(h.project, ".onlybash", "worktrees", "here")
	if out, err := exec.Command("git", "-C", h.project, "worktree", "add", "-qb", "here", tree).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	h.turn(id, "two", nil)
	if wt := h.stored(id).Worktree; wt == nil || wt.Path != tree || wt.Made || !strings.Contains(h.results(), "was there before") {
		t.Fatalf("%+v %s", wt, h.results())
	}
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	h.turn(id, "three", nil)
	if h.stored(id).Worktree != nil || !strings.Contains(h.results(), h.project) {
		t.Errorf("%+v %s", h.stored(id).Worktree, h.results())
	}
}
