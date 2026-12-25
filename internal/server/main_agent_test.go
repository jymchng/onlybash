package server

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// turn runs a prompt of the person, a wake-up when it is like last.
func (h *defsHarness) turn(session string, meta map[string]string, last *core.Task) *core.Task {
	h.t.Helper()
	k := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: h.parent.AgentID, SessionID: session, State: core.TaskAccepted,
		Input: "go on", Metadata: map[string]string{ProjectDirKey: h.project}, CreatedAt: core.Now(), Version: 1}
	for key, v := range meta {
		k.Metadata[key] = v
	}
	if last != nil {
		w, err := wakeTask(last, "shell")
		if err != nil {
			h.t.Fatal(err)
		}
		k = w
	}
	if err := h.srv.Store.CreateTask(h.t.Context(), k); err != nil {
		h.t.Fatal(err)
	}
	if err := h.srv.executor.Run(h.t.Context(), k.ID); err != nil {
		h.t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		done, err := h.srv.Store.GetTask(h.t.Context(), k.ID)
		if err != nil || time.Now().After(end) {
			h.t.Fatal(done, err)
		}
		if done.State.Terminal() && !h.srv.executor.Tracked(k.ID) {
			return done
		}
	}
}

func TestMainAgent(t *testing.T) {
	h := newDefsHarness(t, slices.Repeat([]model.FakeTurn{{Text: "done"}}, 9)...)
	h.agent("lead", "tools: Agent(scout), Bash\ndisallowedTools: Bash(git push *)\nomitClaudeMd: true\nmaxTurns: 1\ninitialPrompt: Begin.\n")
	h.agent("scout", "")
	h.file("PROJECT RULE", "CLAUDE.md")
	as := func(name string) map[string]string { return map[string]string{core.MetaMainAgent: name} }

	if k := h.turn("", as("lead"), nil); k.State != core.TaskFailed || !strings.Contains(k.Error, "onlybash trust") || len(h.fake.Requests()) != 0 {
		t.Fatalf("a file of a repository that is not trusted: %s %s", k.State, k.Error)
	}
	trustRepository(t, h.project)
	first := h.turn("", as("lead"), nil)
	if first.State != core.TaskCompleted {
		t.Fatal(first.Error)
	}
	check := func(what string, k *core.Task) {
		t.Helper()
		reqs := h.fake.Requests()
		req := reqs[len(reqs)-1]
		tools := offered(req)
		if !strings.HasPrefix(req.System, "Body of lead.") || !slices.Contains(tools, "task") || !slices.Contains(tools, "bash") || slices.Contains(tools, "web_fetch") || slices.Contains(tools, "spawn_session") {
			t.Errorf("%s: %q %.200s", what, tools, req.System)
		}
		if !strings.Contains(req.System+req.Messages[0].Content, "PROJECT RULE") {
			t.Errorf("%s: omitClaudeMd is for subagents", what)
		}
		if k.Metadata["agent_tools"] != "task,bash" || k.Metadata["disallowed_tools"] != "bash(git push *)" {
			t.Errorf("%s: %q %q", what, k.Metadata["agent_tools"], k.Metadata["disallowed_tools"])
		}
	}
	check("first", first)
	// The session keeps it: for a prompt that does not name it, one that names
	// another, and a turn made from the last.
	check("next", h.turn(first.SessionID, nil, nil))
	last := h.turn(first.SessionID, as("scout"), nil)
	check("named again", last)
	check("woken", h.turn("", nil, last))

	// It may start only the subagents it lists, and they are bound as it is.
	d := &delegator{exec: h.srv.executor, parent: last}
	if _, err := d.Delegate(t.Context(), "other", "work"); err == nil || !strings.Contains(err.Error(), "may start only: scout") {
		t.Errorf("%v", err)
	}
	if child, _, _ := h.run(last, "scout"); child.Metadata["disallowed_tools"] != "bash(git push *)" || child.Metadata[agentTypesKey] != "" || child.Metadata["system_prompt"] != "" {
		t.Errorf("%v", child.Metadata)
	}
	// A file that is gone does not leave the conversation without its limits.
	h.file("no header", ".claude", "agents", "lead.md")
	if k := h.turn(first.SessionID, nil, nil); k.State != core.TaskFailed || !strings.Contains(k.Error, "lead") {
		t.Errorf("%s %s", k.State, k.Error)
	}
}

func TestMainAgentReadsOnly(t *testing.T) {
	h := newDefsHarness(t, bashTurn("touch made"), model.FakeTurn{Text: "done"})
	h.write(h.home+"/agents/reader.md", "reader", "tools: Read, Grep\n")
	k := h.turn("", map[string]string{core.MetaMainAgent: "reader", "system_prompt": "Mine."}, nil)
	reqs := h.fake.Requests()
	if k.State != core.TaskCompleted || !strings.HasPrefix(reqs[0].System, "Mine.") || k.Metadata[metaModeCeiling] != "plan" {
		t.Errorf("%s %v %.80s", k.Error, k.Metadata, reqs[0].System)
	}
	if out := reqs[1].Messages[len(reqs[1].Messages)-1].Content; !strings.Contains(out, "plan") {
		t.Errorf("a command that writes ran: %s", out)
	}
}

func TestLookUpMainAgent(t *testing.T) {
	h := newDefsHarness(t)
	h.write(h.home+"/agents/quick.md", "quick", "model: fast\neffort: low\npermissionMode: acceptEdits\ninitialPrompt: /review\n")
	h.settings(`{"agentModels":{"fast":"small-1"}}`)
	ask := func(name string, mode core.PermissionMode) (*agentdefs.Main, error) {
		return h.srv.ext.MainAgent(context.Background(), &agentdefs.MainRequest{Name: name, Metadata: map[string]string{ProjectDirKey: h.project}, Model: "big-1", PermissionMode: mode})
	}
	got, err := ask("Quick", core.PermAuto)
	if err != nil || got.Name != "quick" || got.Model != "small-1" || got.Effort != "low" || got.PermissionMode != core.PermAcceptEdits || got.InitialPrompt != "/review" {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := ask("quick", core.PermPlan); err != nil || got.PermissionMode != core.PermPlan {
		t.Errorf("a file widened the mode: %+v %v", got, err)
	}
	if got, err := ask("Explore", core.PermAuto); err != nil || got.PermissionMode != core.PermPlan || got.Model != "" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := ask("nosuch", core.PermAuto); err == nil || !strings.Contains(err.Error(), "Explore, Plan, quick") {
		t.Errorf("%v", err)
	}
	// A repository's own setting counts once the repository is trusted.
	h.file(`{"agent":"quick"}`, ".claude", "settings.json")
	h.file(`{"agent":"quick"}`, ".onlybash", "settings.json")
	if name, _ := config.MainAgent(h.project, nil, nil); name != "" {
		t.Errorf("%q", name)
	}
	trustRepository(t, h.project)
	if name, _ := config.MainAgent(h.project, nil, nil); name != "quick" {
		t.Errorf("%q", name)
	}
}
