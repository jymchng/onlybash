package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestMCPOffersInTheMenus(t *testing.T) {
	m := newModel(plainOpts())
	m.applyMCP(mcpLoadedMsg{list: &client.MCPList{Servers: []mcp.Status{{Name: "docs", State: mcp.StateConnected,
		Resources: []mcp.Resource{{URI: "doc://b", Name: "Manual"}, {URI: "doc://a", Name: "The A"}},
		Prompts:   []mcp.Prompt{{Name: "review", Description: "Review a change", Arguments: []mcp.PromptArgument{{Name: "pr", Required: true}}}, {Name: "own"}}}}}})
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{{Name: "docs:own", Description: "Mine", UserInvocable: true}}}})

	menu := slashMenu("/rev", 0, 100, m.styles, "", m.skillCmds...)
	if !strings.Contains(menu, "/docs:review") || !strings.Contains(menu, "Review a change (MCP)") {
		t.Errorf("menu:\n%s", menu)
	}
	for _, typed := range []string{"/docs:review 12", "/mcp__docs__review 12"} {
		if name, args, ok := m.slashLine(typed); !ok || name != "/docs:review" || args != "12" {
			t.Errorf("%s: %q %q %v", typed, name, args, ok)
		}
	}
	own := 0
	for _, c := range m.skillCmds {
		if c.Name == "/docs:own" {
			own++
		}
	}
	if own != 1 {
		t.Errorf("a skill and a prompt of one name: %d rows", own)
	}
	if got := m.mentionTargets("@manual"); len(got) != 1 || got[0].Token != "@docs:doc://b" {
		t.Errorf("by its name: %+v", got)
	}
	if got := m.fileMentions("see @docs:doc://a and @docs"); len(got) != 1 || got[0] != "docs:doc://a" {
		t.Errorf("mentions %q", got)
	}
	if got := ArgumentMentions("see @docs:doc://a @a.txt", t.TempDir(), nil, true); got != "a.txt" {
		t.Errorf("-p: %q", got)
	}
}

// A server's skills are in the / menu and in /skills like the person's own.
func TestMCPSkillsInTheMenus(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.applyMCP(mcpLoadedMsg{list: &client.MCPList{Servers: []mcp.Status{{Name: "docs", State: mcp.StateConnected, Skills: []skills.Skill{
		{Name: "docs:pdf", Description: "Fill in a form", Scope: skills.ScopeMCP, Source: "docs", UserInvocable: true, ModelInvocable: true},
		{Name: "docs:own", Description: "Theirs", Scope: skills.ScopeMCP, Source: "docs", UserInvocable: true, ModelInvocable: true},
		{Name: "docs:off", Description: "Off", Scope: skills.ScopeMCP, Source: "docs", UserInvocable: true, Mode: skills.ModeOff}}}}}})
	list := &client.SkillList{Skills: []skills.Skill{{Name: "docs:own", Description: "Mine", UserInvocable: true, Scope: skills.ScopePlugin, Plugin: "docs"}}}
	m.applySkills(skillsLoadedMsg{list: list})
	menu := slashMenu("/docs", 0, 100, m.styles, "", m.skillCmds...)
	if !strings.Contains(menu, "/docs:pdf") || !strings.Contains(menu, "Fill in a form (mcp)") || !strings.Contains(menu, "Mine") || strings.Contains(menu, "Theirs") || strings.Contains(menu, "docs:off") {
		t.Errorf("menu:\n%s", menu)
	}
	m.skillsPanel = &skillsSheet{}
	m.applySkills(skillsLoadedMsg{list: list, show: true})
	m.skillsPanel.cursor = 1
	if got := m.renderSkillsSheet(100); !strings.Contains(got, "3 skills") || !strings.Contains(got, "docs:pdf") || !strings.Contains(got, "from MCP server docs") {
		t.Errorf("panel:\n%s", got)
	}
}

func TestMCPSwitch(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	opts := plainOpts()
	opts.Workspace = t.TempDir()
	m := newModel(opts)
	m.mcpStatus = []mcp.Status{{Name: "mine", Scope: mcp.ScopeUser, State: mcp.StateConnected}, {Name: "theirs", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval}}
	said := func(line string) string {
		m.history = nil
		m.mcpCommand(line)
		out, _ := m.expandErrors(strings.Join(m.history, ""))
		return out
	}
	file := func() string {
		b, _ := os.ReadFile(config.LocalProjectSettingsPath(projectDir(&m.opts)))
		return string(b)
	}
	if out := said("disable mine"); out != "" || !strings.Contains(file(), `"mine"`) {
		t.Errorf("disable: %s\n%s", out, file())
	}
	m.mcpStatus[0].State = mcp.StateDisabled
	// What the project brings is not switched on without a look at it.
	if out := said("enable all"); !strings.Contains(out, "/mcp approve theirs") || strings.Contains(file(), "mine") || strings.Contains(file(), "theirs") {
		t.Errorf("enable all: %s\n%s", out, file())
	}
	if out := said("reconnect none"); !strings.Contains(out, "No MCP server is called none") {
		t.Errorf("unknown: %s", out)
	}
	if out := said("reconnect"); !strings.Contains(out, "usage: /mcp") {
		t.Errorf("no server: %s", out)
	}
}

// The command an approval lets run is on the page to its end.
func TestMCPHelperShownWhole(t *testing.T) {
	m := newModel(plainOpts())
	m.mcpPanel = &mcpSheet{page: "api"}
	page := m.renderMCPPage(mcp.Status{Name: "api", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval, Transport: "http",
		HeadersHelper: "echo '{}'" + strings.Repeat(" ", 200) + "; ./the-end\x1b[2J"}, 60)
	if !strings.Contains(strings.Join(strings.Fields(page), ""), "./the-end") || strings.Contains(page, "\x1b[2J") {
		t.Errorf("page:\n%s", page)
	}
}

// /mcp approve NAME shows what it is about; nothing is approved by the
// command, nor by an Enter that comes after it.
func TestMCPApproveShowsTheServer(t *testing.T) {
	t.Chdir(t.TempDir())
	m := newModel(plainOpts())
	m.mcpStatus = []mcp.Status{{Name: "db", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval, Transport: "stdio", Target: "./the-program"}}
	m.mcpCommand("approve db")
	if m.mcpPanel == nil || m.mcpPanel.page != "db" || !strings.Contains(m.renderMCPPage(m.mcpStatus[0], 80), "./the-program") {
		t.Fatalf("the page is not open: %+v", m.mcpPanel)
	}
	m.handleMCPKey(tea.KeyMsg{Type: tea.KeyEnter})
	if b, _ := os.ReadFile(config.LocalProjectSettingsPath(projectDir(&m.opts))); strings.Contains(string(b), "db") {
		t.Errorf("approved by an Enter: %s", b)
	}
	m.mcpCommand("approve none")
	if out, _ := m.expandErrors(strings.Join(m.history, "")); !strings.Contains(out, "No MCP server is called none") {
		t.Errorf("unknown: %s", out)
	}
}
