package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestPlanColorTasksReloadSkills(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	last := func() string { return stripANSI(strings.Join(m.history, "")) }

	m.planCommand("")
	if m.opts.Permission != core.PermPlan || !strings.Contains(last(), "Turned on plan mode") {
		t.Fatalf("plan: %q %q", m.opts.Permission, last())
	}
	m.planCommand("")
	if !strings.Contains(last(), "Already in plan mode. No plan written yet.") {
		t.Fatal(last())
	}
	m.lastPlan = "1. read\n2. edit"
	m.planCommand("")
	if !strings.Contains(last(), "Current plan:") || !strings.Contains(last(), "2. edit") {
		t.Fatal(last())
	}

	m.colorCommand("red")
	if m.opts.PromptColor != "9" || !strings.Contains(last(), "Session color set to: red") {
		t.Fatalf("color: %q", m.opts.PromptColor)
	}
	m.colorCommand("mauve")
	if m.opts.PromptColor != "9" || !strings.Contains(last(), "Unknown color mauve") {
		t.Fatal("bad colour accepted")
	}
	m.colorCommand("")
	if m.opts.PromptColor == "" {
		t.Fatal("no random colour")
	}
	m.colorCommand("default")
	if m.opts.PromptColor != "" {
		t.Fatal("not reset")
	}

	m.skillList = []skills.Skill{{Name: "old"}}
	m.applySkillsReloaded(skillsReloadedMsg{list: &client.SkillList{Skills: []skills.Skill{{Name: "new"}}}, before: map[string]bool{"old": true}})
	if !strings.Contains(last(), "Reloaded skills: 1 skill available (added new; removed old).") {
		t.Fatal(last())
	}
}
