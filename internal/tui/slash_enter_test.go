package tui

import (
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

// One Enter runs a command whose name is typed in full, with the menu still
// open. Before, the next prompt was added to the completed line and never ran.
func TestEnterRunsACommandTypedInFull(t *testing.T) {
	for _, name := range []string{"/export", "/help", "/compact", "/config", "/settings", "/clear", "/new"} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m = typeText(t, m, name)
		if cmd, _ := selectedSlash(m.menuFilter(), m.menuSel, m.skillCmds...); !m.menuOpen || cmd.Name != fullCommandName(name) {
			t.Fatalf("%s: open %v, marked %q", name, m.menuOpen, cmd.Name)
		}
		m = pressKeys(t, m, kEnter)
		if m.input.Value() != "" || m.menuOpen || len(m.inputHistory) != 1 || m.inputHistory[0] != name {
			t.Errorf("%s did not run: draft %q, menu %v, history %q", name, m.input.Value(), m.menuOpen, m.inputHistory)
		}
	}
}

// A skill's command too, though its argument is missing.
func TestEnterRunsASkillTypedInFull(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "look-over", Description: "x", Scope: skills.ScopeUser, UserInvocable: true, ArgumentHint: "[file]"},
	}}})
	m = pressKeys(t, typeText(t, m, "/look-over"), kEnter)
	if m.input.Value() != "" || !m.running {
		t.Fatalf("draft %q, running %v", m.input.Value(), m.running)
	}
}

// Nothing is left to complete in a prompt that names a command either.
func TestEnterSendsAPromptWithACommandInFull(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = pressKeys(t, typeText(t, m, "what does /status"), kEnter)
	if m.input.Value() != "" || !m.running {
		t.Fatalf("draft %q, running %v", m.input.Value(), m.running)
	}
}

// Enter still completes a part of a name, also inside a prompt, and another
// command that the arrows marked.
func TestEnterCompletesWhatIsNotTypedInFull(t *testing.T) {
	for _, c := range []struct {
		typed string
		down  int
		want  string
	}{{"/expo", 0, "/export "}, {"/goal", 1, "/goal-max "}, {"hi /stat", 0, "hi /status"}} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m = typeText(t, m, c.typed)
		for range c.down {
			m = pressKeys(t, m, kDown)
		}
		if m = pressKeys(t, m, kEnter); m.input.Value() != c.want || len(m.inputHistory) != 0 || m.running {
			t.Errorf("%s: draft %q, want %q, history %q", c.typed, m.input.Value(), c.want, m.inputHistory)
		}
	}
}
