package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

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

// Card #491: Enter runs the marked command, also from a part of its name or
// after the arrows, as Claude Code's documentation says.
func TestEnterRunsTheMarkedCommand(t *testing.T) {
	for _, c := range []struct {
		typed string
		down  int
		ran   string
	}{{"/expo", 0, "/export"}, {"/adddir", 0, "/add-dir"}, {"/dir", 0, "/add-dir"}, {"/ne", 0, "/clear"}, {"/goal", 1, "/goal-max"}, {"/HEL", 0, "/help"}, {"/conti", 0, "/resume"}} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m = typeText(t, m, c.typed)
		for range c.down {
			m = pressKeys(t, m, kDown)
		}
		if m = pressKeys(t, m, kEnter); len(m.inputHistory) != 1 || m.inputHistory[0] != c.ran || m.menuOpen || m.running {
			t.Errorf("%s: draft %q, history %q, running %v, want %s", c.typed, m.input.Value(), m.inputHistory, m.running, c.ran)
		}
	}
}

// In the middle of a prompt, and with nothing but the slash, it completes.
func TestEnterCompletesInsideAPrompt(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	if m = pressKeys(t, typeText(t, m, "hi /stat"), kEnter); m.input.Value() != "hi /status" || len(m.inputHistory) != 0 || m.running {
		t.Errorf("draft %q, history %q", m.input.Value(), m.inputHistory)
	}
	m = newModel(plainOpts())
	m.width, m.height = 100, 40
	if m = pressKeys(t, typeText(t, m, "/"), kEnter); m.input.Value() == "" || len(m.inputHistory) != 0 || m.running {
		t.Errorf("a slash alone: draft %q, history %q", m.input.Value(), m.inputHistory)
	}
}

// After a typo no row is marked: Enter sends what stands there, Tab and the
// arrows take a row.
func TestATypoMarksNoCommand(t *testing.T) {
	typo := func() model {
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		return typeText(t, m, "/exprt")
	}
	m := typo()
	if menu := m.View(); !strings.Contains(menu, "/export") || strings.Contains(menu, "❯ /export") {
		t.Errorf("menu:\n%s", menu)
	}
	if m = pressKeys(t, m, kEnter); len(m.inputHistory) != 1 || m.inputHistory[0] != "/exprt" || m.running {
		t.Errorf("Enter: draft %q, history %q", m.input.Value(), m.inputHistory)
	}
	if m = pressKeys(t, typo(), tea.KeyMsg{Type: tea.KeyTab}); m.input.Value() != "/export " {
		t.Errorf("Tab: %q", m.input.Value())
	}
	if m = pressKeys(t, typo(), kDown, kEnter); len(m.inputHistory) != 1 || m.inputHistory[0] != "/export" {
		t.Errorf("the arrow: %q", m.inputHistory)
	}
	m = newModel(plainOpts())
	m.width, m.height = 100, 40
	if m = typeText(t, m, "/zzqq"); !strings.Contains(m.View(), `No commands match "/zzqq"`) {
		t.Errorf("nothing said:\n%s", m.View())
	}
}

// The mark goes back to the top with every letter: Enter runs what is marked,
// which must not be what an earlier arrow left.
func TestTheMarkFollowsTheLetters(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m = pressKeys(t, typeText(t, m, "/c"), kDown, kDown)
	if m.menuSel != 2 {
		t.Fatalf("row %d", m.menuSel)
	}
	if m = typeText(t, m, "o"); m.menuSel != 0 {
		t.Errorf("row %d after another letter", m.menuSel)
	}
	// Those that start so come before those with a word that does.
	if list := filterSlash("/co"); !strings.HasPrefix(list[0].Name, "/co") {
		t.Errorf("first is %s", list[0].Name)
	}
}
