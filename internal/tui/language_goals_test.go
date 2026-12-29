package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/snapshot"
)

func TestGermanRewind(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 40
	var conflicts []snapshot.Conflict
	for _, r := range []string{snapshot.ReasonEditedSince, snapshot.ReasonEditedBetween, snapshot.ReasonShared, snapshot.ReasonUnfinished, snapshot.ReasonMissingBlob} {
		conflicts = append(conflicts, snapshot.Conflict{Path: "a.go", Reason: r, CanForce: true})
	}
	plan := &snapshot.Result{Restored: []string{"a.go"}, Deleted: []string{"b.go", "c.go"}, Conflicts: conflicts, NotCovered: []snapshot.PathReason{{Path: "big.bin"}, {Path: "x"}}}
	list := &rewindList{previous: "ses_1", note: "no git", rows: []rewindPrompt{{text: "add a test"}, {text: "fix it"}}}
	menu := &rewindMenu{rows: []rewindRow{{"x", "from"}}}
	for name, s := range map[string]*rewindSheet{
		"the list": {list: list, sel: 1}, "the menu": {menu: menu, n: 2}, "files": {plan: plan, n: 2}, "both": {plan: &snapshot.Result{Restored: []string{"a.go"}}, n: 2, scope: "both"},
		"undo": {plan: &snapshot.Result{}, undo: true},
	} {
		m.rewindPanel = s
		for _, width := range []int{60, 100} {
			m.width = width
			fitsAsEnglish(t, name, width, func() string { return m.renderRewindSheet(width) })
		}
		if s.plan == nil {
			continue
		}
		i18n.Use("en")
		english := s.choices()
		i18n.Use("de")
		for i, c := range s.choices() {
			if c.onConflict != english[i].onConflict || c.label == english[i].label {
				t.Errorf("%s: %+v, in English %+v", name, c, english[i])
			}
		}
	}
	for _, r := range []string{"", snapshot.ReasonWasIgnored, snapshot.ReasonNotCaptured, snapshot.ReasonSymlinkParent, snapshot.ReasonTooLarge, snapshot.ReasonNested} {
		if s := conflictText(r); !strings.Contains(s, "bleibt so") {
			t.Errorf("%q: %q", r, s)
		}
	}
	for want, f := range map[string]*snapshot.Result{
		"1 Datei wiederhergestellt. /rewind undo nimmt das zurück.":                        {Restored: []string{"a"}},
		"2 Dateien gelöscht. /rewind undo nimmt das zurück.":                               {Deleted: []string{"a", "b"}},
		"1 Datei wiederhergestellt, 1 Datei gelöscht. /rewind undo nimmt das zurück.":      {Restored: []string{"a"}, Deleted: []string{"b"}},
		"Keine Datei musste wiederhergestellt werden.\nNicht wiederhergestellt: a: full\n": {Failed: []snapshot.PathReason{{Path: "a", Reason: "full"}}},
	} {
		if text, _ := restoredText(&client.RewindResult{Files: f}); !strings.HasPrefix(text+"\n", strings.TrimSuffix(want, "\n")) {
			t.Errorf("%q, want %q", text, want)
		}
	}
}

// TestRestoredTextStays: the English sentences as they were before they
// became whole ones for the translators.
func TestRestoredTextStays(t *testing.T) {
	for want, f := range map[string]*snapshot.Result{
		"Restored 1 file. /rewind undo takes that back.":                 {Restored: []string{"a"}},
		"Deleted 2 files. /rewind undo takes that back.":                 {Deleted: []string{"a", "b"}},
		"Restored 1 file, deleted 1 file. /rewind undo takes that back.": {Restored: []string{"a"}, Deleted: []string{"b"}},
		"No files needed restoring. Left 1 file as they are.":            {Skipped: []snapshot.PathReason{{Path: "a"}}},
	} {
		if text, _ := restoredText(&client.RewindResult{Files: f}); text != want {
			t.Errorf("%q, want %q", text, want)
		}
	}
}

func TestGermanExport(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 40
	m.openInfo("Export")
	for name, v := range map[string]*exportView{"where": {}, "whole": {all: true, file: true}, "the name": {naming: true, name: "a.md"}, "there": {replace: true, path: "a.md"}} {
		m.info.export = v
		for _, width := range []int{60, 100} {
			m.width = width
			fitsAsEnglish(t, name, width, func() string { return m.renderInfoSheet(width) })
		}
	}
}

func TestGermanGoals(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 40
	m.goal = &goalState{cond: "the tests pass", set: time.Now().Add(-time.Minute), turns: 2}
	if asked := m.goal.asked(); !strings.Contains(asked, "2 turns)") {
		t.Errorf("the model reads %q", asked)
	}
	m.openInfo("Goal")
	for _, g := range []*goalState{m.goal, {cond: "x", paused: true}, {cond: "x", checking: true}, nil} {
		m.goal = g
		for _, width := range []int{60, 100} {
			m.width = width
			fitsAsEnglish(t, "the goal", width, func() string { return m.renderInfoSheet(width) })
		}
	}

	m = flowModel(core.WorkflowRunning)
	m.height = 40
	m.flow.goals = &client.GoalList{Revision: 9, Phase: "implement_goal", Goals: []client.WorkflowGoal{
		{ID: "gol_1", Text: "Add the limiter", Status: "verified", Attempts: 2, CreatedBy: "model", Check: &client.WorkflowCheck{Command: "make test", Source: "person"}},
		{ID: "gol_2", Text: "Make it configurable", Status: "active"},
		{ID: "gol_4", Text: "Document it", Status: "postponed"},
		{ID: "gol_5", Text: "Benchmark it", Status: "skipped", Reason: "not needed"},
		{ID: "gol_6", Text: "Migrate it", Status: "deleted"},
	}}
	m.openInfo("Goals")
	m.flow.detail = true
	for _, width := range []int{60, 100} {
		m.width = width
		fitsAsEnglish(t, "the goals", width, func() string { return m.renderInfoSheet(width) })
		for typ, d := range map[string]map[string]any{
			"workflow.phase":         {"phase": "implement_goal", "goal_index": 1, "goal_count": 3, "goal_text": "x"},
			"workflow.transition":    {"from": "implement_goal", "to": "verify_goal", "files": []any{"a", "b"}},
			"goal.list_initialized":  {"goal_count": 2},
			"goal.list_mutated":      {"operation": "append", "index": 2, "goal_count": 3},
			"goal.control_requested": {"operation": "bring_forward", "index": 1},
			"goal.plan_mutated":      {"operation": "skip", "index": 1, "had_person_check": true},
			"goal.check_started":     {"command": "true"},
			"goal.check_finished":    {"outcome": "failed", "exit_code": 1},
			"goal.verified":          {"attempts": 1, "goal_count": 3},
			"workflow.phase_retry":   {"phase": "clarify", "count": 1, "limit": 3, "expected_tool": "x"},
			"workflow.paused":        {}, "workflow.resumed": {"phase": "clarify"}, "workflow.failed": {}, "workflow.cancelled": {},
			"workflow.completed": {"goals": map[string]any{"verified": 2, "skipped": 1}},
		} {
			fitsAsEnglish(t, typ, width, func() string { return flowEventRow(m.styles, flowEv(typ, d), width, nil) })
		}
	}
	m.flow.confirmCancel = true
	if cmd := m.confirmFlowCancel("ja"); cmd == nil {
		t.Error("ja does not cancel the goal-max")
	}
	if cmd := m.confirmFlowCancel("nein"); cmd != nil {
		t.Error("nein cancels the goal-max")
	}
}
