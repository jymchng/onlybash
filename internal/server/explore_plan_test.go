package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Explore and Plan come with OnlyBash (card P27): they only read, in the
// conversation's folder, without its instruction files, on its model.
func TestExploreAndPlan(t *testing.T) {
	h := newDefsHarness(t, bashTurn("touch made-by-explore"), model.FakeTurn{Text: "found"}, model.FakeTurn{Text: "a plan"},
		model.FakeTurn{Text: "mine"}, model.FakeTurn{Text: "found"})
	t.Setenv("ONLYBASH_SUBAGENT_MODEL", "another-model")
	h.parent.Execution.PermissionMode = core.PermBypass
	for _, name := range []string{"explore", agentdefs.Plan} { // any case
		task, ag, _ := h.run(h.parent, name)
		if task.Execution.PermissionMode != core.PermPlan || task.Metadata[agentOmitKey] != "true" || task.Metadata["worktree"] != "" {
			t.Errorf("%s: mode %s, %v", name, task.Execution.PermissionMode, task.Metadata)
		}
		if ag.Model != "fake-1" || ag.SystemPrompt == "" || !strings.EqualFold(ag.Name, name) {
			t.Errorf("%s runs as %s on %s", name, ag.Name, ag.Model)
		}
	}
	if _, err := os.Stat(filepath.Join(h.project, "made-by-explore")); err == nil {
		t.Error("Explore wrote a file")
	}

	listed := func() string { return agentdefs.List(h.srv.executor.agents(h.parent).Definitions) }
	if got := listed(); !strings.Contains(got, "- Explore: ") || !strings.Contains(got, "- Plan: ") {
		t.Errorf("not offered: %s", got)
	}
	// One's own agent of that name goes first, with its model.
	h.agent("Explore", "")
	if task, ag, _ := h.run(h.parent, "Explore"); ag.Model != "another-model" || !strings.HasPrefix(ag.SystemPrompt, "Body of Explore") || task.Execution.PermissionMode != core.PermBypass {
		t.Errorf("own Explore: %s in %s", ag.Model, task.Execution.PermissionMode)
	}
	t.Setenv(envvar.NoExplorePlan, "1")
	if got := listed(); strings.Contains(got, "Plan") || !strings.Contains(got, "about Explore") {
		t.Errorf("switched off: %s", got)
	}
}

// A subagent's effort: the first of the variable, the call, the file, what was
// chosen for the parent, ONLYBASH_SUBAGENT_EFFORT, the conversation's level on
// the same model.
func TestSubagentEffort(t *testing.T) {
	type meta = map[string]string
	for name, c := range map[string]struct {
		parent    meta
		call, env string
		turn      string
		agent     string
		want, own string
	}{
		"the conversation's":           {parent: meta{"effort": "high"}, agent: "plain", want: "high"},
		"not on another model":         {parent: meta{"effort": "high"}, agent: "other-model"},
		"chosen for the parent":        {parent: meta{"effort": "high", effortOwnKey: "true"}, agent: "other-model", want: "high", own: "true"},
		"the file":                     {parent: meta{"effort": "high"}, agent: "low-file", want: "low", own: "true"},
		"the call goes before a file":  {parent: meta{"effort": "high"}, agent: "low-file", call: "max", want: "max", own: "true"},
		"a skill's, for the turn":      {parent: meta{"effort": "high"}, agent: "plain", turn: "medium", env: "low", want: "medium", own: "true"},
		"the default for subagents":    {parent: meta{"effort": "high"}, agent: "other-model", env: "Low", want: "low"},
		"a default that is no level":   {parent: meta{"effort": "high"}, agent: "plain", env: "hihg", want: "high"},
		"a default of one's own":       {parent: meta{"effort": "high"}, agent: "plain", env: "Turbo", want: "Turbo"},
		"the variable goes before all": {parent: meta{"effort": "xhigh", runtime.EffortFixedKey: "true"}, agent: "low-file", call: "max", env: "low", want: "xhigh"},
		"Explore":                      {parent: meta{"effort": "high"}, agent: "Explore", want: "high"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newDefsHarness(t, model.FakeTurn{Text: "done"})
			t.Setenv(envvar.SubagentEffort, c.env)
			h.agent("plain", "")
			h.agent("low-file", "effort: low\n")
			h.agent("other-model", "model: haiku\n")
			h.settings(`{"agentModels":{"haiku":"small"}}`)
			for k, v := range c.parent {
				h.parent.Metadata[k] = v
			}
			d := &delegator{exec: h.srv.executor, parent: h.parent}
			ctx := runtime.WithDelegationOptions(context.Background(), runtime.DelegationOptions{Effort: c.call, TurnEffort: c.turn})
			if _, err := d.Delegate(ctx, c.agent, "work"); err != nil {
				t.Fatal(err)
			}
			evs := parentEvents(t, h.srv, h.parent.ID, "subagent.started")
			task, err := h.srv.Store.GetTask(context.Background(), evs[0].Data["child_task_id"].(string))
			if err != nil {
				t.Fatal(err)
			}
			if md := task.Metadata; md["effort"] != c.want || md[effortOwnKey] != c.own {
				t.Errorf("effort %q (own %q), want %q (%q)", md["effort"], md[effortOwnKey], c.want, c.own)
			}
		})
	}
}

// An agent that is written to again goes on at its level.
func TestSubagentKeepsItsEffort(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "more"})
	h.agent("low-file", "effort: low\n")
	task, ag, _ := h.run(h.parent, "low-file")
	r := &recipient{Recipient: runtime.Recipient{Name: "low-file", SessionID: task.SessionID}, agentID: ag.ID, last: task}
	id, err := h.srv.executor.startTurnWith(context.Background(), r, "go on", "main", turnStart{})
	if err != nil {
		t.Fatal(err)
	}
	next, err := h.srv.Store.GetTask(context.Background(), id)
	if err != nil || next.Metadata["effort"] != "low" || next.Metadata[effortOwnKey] != "true" {
		t.Errorf("%v %v", next.Metadata, err)
	}
}
