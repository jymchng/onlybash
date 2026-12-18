package tui

// Slash-command pickup and argument hints, as Claude Code (COMP-15/16):
//
//   - a `/` that opens a word anywhere in the prompt (at the start, or after
//     whitespace) completes the command under the caret: `/goal /st`, `hi /st`.
//     A slash inside a path or URL never opens the menu.
//   - accepting a row replaces only the `/token`, never the whole prompt.
//   - once a command name is complete and a space is typed, its argument hint
//     shows dim after the prompt: a builtin's syntax (`/goal ` →
//     `[<condition> | clear]`) or a skill's argument-hint frontmatter
//     (`/deploy ` → `[env]`). Typing an argument clears it.

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestSlashTokenFindsCommandAnywhere(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value      string
		pos        int
		query      string
		start, end int
		ok         bool
	}{
		{"/sta", 4, "sta", 0, 4, true},
		{"hi /st", 6, "st", 3, 6, true},
		{"/goal /st", 9, "st", 6, 9, true},
		{"/goal /", 7, "", 6, 7, true},
		{"word /co", 8, "co", 5, 8, true},
		{"a /compact", 6, "com", 2, 10, true},
		{"src/agt", 7, "", 0, 0, false},
		{"fix src/agt/tui", 15, "", 0, 0, false},
		{"see https://example.dev/a/b", 28, "", 0, 0, false},
		{"a / b", 5, "", 0, 0, false},
		{"a/b", 3, "", 0, 0, false},
		{"word /co more", 13, "", 0, 0, false},
		{"/status", 0, "", 0, 0, false},
	}
	for _, tc := range cases {
		q, start, end, ok := slashToken(tc.value, tc.pos)
		if ok != tc.ok || q != tc.query || start != tc.start || end != tc.end {
			t.Errorf("slashToken(%q,%d) = (%q,%d,%d,%v), want (%q,%d,%d,%v)",
				tc.value, tc.pos, q, start, end, ok, tc.query, tc.start, tc.end, tc.ok)
		}
	}
}

func TestAcceptSlashTokenReplacesOnlyTheToken(t *testing.T) {
	t.Parallel()
	got, caret := acceptSlashToken("please /com more words", 7, 11, "/compact", true)
	if got != "please /compact more words" || caret != len("please /compact") {
		t.Fatalf("got %q caret %d", got, caret)
	}
	got, caret = acceptSlashToken("/goal /st", 6, 9, "/status", true)
	if got != "/goal /status" || caret != len("/goal /status") {
		t.Fatalf("got %q caret %d", got, caret)
	}
	// A whole-draft command gets one trailing space for its arguments.
	got, caret = acceptSlashToken("/go", 0, 3, "/goal", true)
	if got != "/goal " || caret != len("/goal ") {
		t.Fatalf("got %q caret %d", got, caret)
	}
}

// /goal /<command> triggers the command picker: the menu opens on the token
// after the space and Tab completes it without touching "/goal ".
func TestGoalNestedCommandPickup(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	for _, ch := range "/goal /st" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	if !m.menuOpen {
		t.Fatal("typing /goal /st did not open the command menu")
	}
	if _, ok := selectedSlash(m.menuFilter(), m.menuSel); !ok {
		t.Fatalf("no command picked for filter %q", m.menuFilter())
	}
	if cmd, _ := selectedSlash(m.menuFilter(), m.menuSel); cmd.Name != "/status" {
		t.Fatalf("first match = %q, want /status", cmd.Name)
	}
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = mm.(model)
	if got := m.input.Value(); got != "/goal /status" {
		t.Fatalf("Tab completed to %q, want /goal /status", got)
	}
	if m.menuOpen {
		t.Fatal("menu should close after accepting")
	}
}

// Mid-prompt completion in a sentence keeps the words around the token.
func TestMidPromptSlashCompletionKeepsPrompt(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	for _, ch := range "hi /st" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	if !m.menuOpen {
		t.Fatal("mid-prompt slash did not open the menu")
	}
	if cmd, _ := selectedSlash(m.menuFilter(), m.menuSel); cmd.Name != "/status" {
		t.Fatalf("first match = %q", cmd.Name)
	}
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = mm.(model)
	if got := m.input.Value(); got != "hi /status" {
		t.Fatalf("input %q, want hi /status", got)
	}
}

func TestSlashInsidePathDoesNotOpenMenu(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	for _, ch := range "fix src/agt/tui" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	if m.menuOpen {
		t.Fatal("a slash inside a path must not open the command menu")
	}
}

// The builtin argument hint shows dim after the command and its space and
// clears once an argument is typed.
func TestArgumentHintForBuiltin(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.input.SetValue("/goal ")
	m.input.CursorEnd()
	view := stripANSI(m.View())
	if !strings.Contains(view, "❯ /goal  [<condition> | clear]") {
		t.Fatalf("argument hint missing:\n%s", view)
	}
	m.input.SetValue("/goal c")
	m.input.CursorEnd()
	if strings.Contains(stripANSI(m.View()), "[<condition> | clear]") {
		t.Fatal("hint should clear once an argument is typed")
	}
}

// /<skill> with argument-hint frontmatter shows the hint after its space,
// and typing the skill's arguments clears it.
func TestArgumentHintForSkill(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "deploy", Description: "Deploy", Scope: skills.ScopeProject, UserInvocable: true, ArgumentHint: "[env]"},
	}}})
	m.input.SetValue("/dep")
	m.menuOpen = true
	var mm tea.Model
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.input.Value() != "/deploy " {
		t.Fatalf("completing with arguments left %q, want /deploy ", m.input.Value())
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "❯ /deploy  [env]") {
		t.Fatalf("skill argument hint missing:\n%s", view)
	}
	m.input.SetValue("/deploy staging")
	m.input.CursorEnd()
	if strings.Contains(stripANSI(m.View()), "[env]") {
		t.Fatal("skill hint should clear once its argument is typed")
	}
}

// A command with no argument hint that is the whole draft still runs on the
// Enter that completes it; a command with a hint, or one mid-prompt, only
// completes and lets the user type.
func TestMenuAcceptKeepsArgumentCommandsOpen(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	for _, ch := range "/go" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	if !m.menuOpen {
		t.Fatal("menu did not open on /go")
	}
	// /goal has an argument hint: Enter completes it and leaves the space
	// for its condition, showing the hint.
	// (m is built with a real window so the composer line is rendered.)
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if got := m.input.Value(); got != "/goal " {
		t.Fatalf("input %q, want /goal ", got)
	}
	if m.running {
		t.Fatal("a command with arguments must not run before its arguments are typed")
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "❯ /goal  [<condition> | clear]") {
		t.Fatalf("hint missing after completing with Enter:\n%s", view)
	}
	// A command with no hint completes too ("/help "): Enter never runs a
	// command from the menu; the second Enter does.
	m = newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	for _, ch := range "/hel" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.info != nil || m.input.Value() != "/help " {
		t.Fatalf("the completing Enter must only fill \"/help \": input %q, sheet open %v", m.input.Value(), m.info != nil)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.info == nil {
		t.Fatalf("/help did not open on the second Enter (input %q)", m.input.Value())
	}
}

// /<skill> with no argument-hint completes to "/review " on Enter and runs
// on the second Enter.
func TestSkillWithoutHintStillRunsOnEnter(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "review", Description: "Review a diff", Scope: skills.ScopeProject, UserInvocable: true},
	}}})
	for _, ch := range "/rev" {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		m = mm.(model)
	}
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.input.Value() != "/review " || m.running {
		t.Fatalf("the completing Enter must only fill \"/review \": input %q running %v", m.input.Value(), m.running)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.input.Value() != "" || !m.running {
		t.Fatalf("skill without a hint should run on the completing Enter: input %q running %v", m.input.Value(), m.running)
	}
}
