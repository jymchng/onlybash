package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestSkillsBecomeSlashCommands(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "review", Description: "Review a diff", Scope: skills.ScopeProject, UserInvocable: true, ModelInvocable: true},
		{Name: "deploy", Description: "Deploy", Scope: skills.ScopeUser, UserInvocable: true, ArgumentHint: "[env]"},
		{Name: "hidden", Description: "Model only", Scope: skills.ScopeUser, ModelInvocable: true},
	}}})
	if len(m.skillCmds) != 2 {
		t.Fatalf("skill commands %+v", m.skillCmds)
	}
	menu := slashMenu("/rev", 0, 100, m.styles, "", m.skillCmds...)
	if !strings.Contains(menu, "/review") || !strings.Contains(menu, "Review a diff (project)") {
		t.Fatalf("menu:\n%s", menu)
	}
	if name, args, ok := parseSlashLine("/deploy staging", m.skillCmds...); !ok || name != "/deploy" || args != "staging" {
		t.Fatalf("parse %q %q %v", name, args, ok)
	}
	// Enter on a skill with an argument hint fills the prompt instead.
	m.input.SetValue("/dep")
	m.menuOpen = true
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.input.Value() != "/deploy " {
		t.Fatalf("input %q", m.input.Value())
	}
	// Running it sends the line as the turn (no client here: just the echo).
	m.input.Reset()
	cmd := m.execCommandArgs("/review", "the last commit")
	if cmd == nil || !strings.Contains(strings.Join(m.history, ""), "❯ /review the last commit") || !m.running {
		t.Fatalf("runSkill did not start a turn")
	}
}

func TestMCPNoticeAndList(t *testing.T) {
	t.Parallel()
	st := []mcp.Status{
		{Name: "calc", Scope: mcp.ScopeLocal, State: mcp.StateConnected, Tools: []string{"add"}},
		{Name: "broken", Scope: mcp.ScopeUser, State: mcp.StateFailed, Error: "boom"},
		{Name: "repo", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval},
	}
	if n := mcpNotice(st); n != "1 MCP server failed · 1 project MCP server needs approval · /mcp" {
		t.Fatalf("notice %q", n)
	}
	if mcpNotice(st[:1]) != "" {
		t.Fatal("notice for healthy servers")
	}
	out := renderMCPList(newStyles(true), &client.MCPList{Servers: st}, 100)
	for _, w := range []string{"calc    local    ✔ connected · 1 tool", "✘ failed: boom", "needs approval · /mcp approve repo"} {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in:\n%s", w, out)
		}
	}
}

func TestToolDisplayNamesAndMetadata(t *testing.T) {
	t.Parallel()
	if got := toolDisplayName("mcp__github__create_issue"); got != "github - create_issue (MCP)" {
		t.Fatal(got)
	}
	if got := toolDisplayName("skill"); got != "Skill" {
		t.Fatal(got)
	}
	o := plainOpts()
	o.Workspace = "rel/dir"
	md := taskMetadata(&o)
	if !filepath.IsAbs(md[projectDirKey]) || !strings.HasSuffix(md[projectDirKey], filepath.Join("rel", "dir")) {
		t.Fatalf("metadata %v", md)
	}
	o.Workspace = ""
	if md := taskMetadata(&o); len(md) != 1 || md["no_approval_queue"] != "true" {
		t.Fatalf("metadata without a workspace: %v", md)
	}
	o.NoPersistence = true
	if md := taskMetadata(&o); md["no_session_persistence"] != "true" || md["no_spending"] != "true" {
		t.Fatalf("--no-session-persistence: %v", md)
	}
}

func TestSlashLineWithArgumentsSubmitsOnFirstEnter(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.skillCmds = []slashCommand{{Name: "/hello", Description: "Greet", Skill: true}}
	for _, r := range "/hello Bob" {
		mm, _ := m.Update(keyRunes(string(r)))
		m = mm.(model)
	}
	if m.menuOpen {
		t.Fatal("menu still open after the arguments began")
	}
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil || !m.running || !strings.Contains(strings.Join(m.history, ""), "❯ /hello Bob") {
		t.Fatalf("first Enter did not run the skill (running=%v)", m.running)
	}
}

// As in Claude Code, a skill or command of the person's replaces a builtin
// of its name, also while a turn runs; switched off, the builtin is back.
func TestOwnCommandReplacesBuiltin(t *testing.T) {
	t.Parallel()
	own := []skills.Skill{
		{Name: "usage", Description: "Mine", Scope: skills.ScopeProject, UserInvocable: true},
		{Name: "goal", Description: "Mine", Scope: skills.ScopeProject, UserInvocable: true},
		{Name: "undo", Description: "Mine", Scope: skills.ScopeProject, UserInvocable: true},
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: own}})
	if menu := slashMenu("/usage", 0, 100, m.styles, "", m.skillCmds...); strings.Count(menu, "/usage") != 1 || !strings.Contains(menu, "Mine (project)") {
		t.Errorf("menu:\n%s", menu)
	}
	if menu := stripANSI(slashMenu("/usage", 0, 60, m.styles, "", m.skillCmds...)); !strings.Contains(menu, "Replaces the built-in one") {
		t.Errorf("the menu does not say so:\n%s", menu)
	}
	enter := func(m model, text string) model {
		m.input.SetValue(text)
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		return mm.(model)
	}
	for _, name := range []string{"/usage", "/goal", "/undo"} {
		got := enter(m, name)
		if !got.running || got.info != nil || !strings.Contains(strings.Join(got.history, ""), "❯ "+name) {
			t.Errorf("%s did not run as a prompt: %q", name, got.history)
		}
	}
	busy := m
	busy.running = true
	if got := enter(busy, "/usage"); got.info != nil || len(got.queued)+len(got.posted) != 1 {
		t.Errorf("while a turn runs: panel %v, queued %d", got.info != nil, len(got.queued)+len(got.posted))
	}
	own[0].Mode = skills.ModeOff
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: own}})
	if got := enter(m, "/usage"); got.info == nil || got.running {
		t.Error("switched off, the builtin does not run")
	}
}

// The first use says that the project's command took the built-in one's
// place; the next ones do not, and neither does the person's own command.
func TestReplacedBuiltinSaidOnce(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 60, 30
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "usage", Scope: skills.ScopeProject, UserInvocable: true},
		{Name: "zeta", Scope: skills.ScopeProject, UserInvocable: true},
		{Name: "goal", Scope: skills.ScopeUser, UserInvocable: true},
	}}})
	for i, c := range []struct {
		line string
		said int
	}{{"/zeta", 0}, {"/goal", 0}, {"/usage now", 1}, {"/usage again", 1}} {
		m.running = false
		name, args, _ := strings.Cut(c.line, " ")
		m.execCommandArgs(name, args)
		text := stripANSI(strings.Join(m.history, ""))
		if n := strings.Count(text, "the project's own"); n != c.said || !strings.Contains(text, "❯ "+c.line) {
			t.Errorf("%d %s: said %d times\n%s", i, c.line, n, text)
		}
	}
}
