package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestGermanMCPPanel(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 50
	m.openMCPSheet()
	m.applyMCP(mcpLoadedMsg{show: true, list: &client.MCPList{Servers: []mcp.Status{
		{Name: "search", Scope: mcp.ScopeUser, State: mcp.StateFailed, Transport: "stdio", Target: "search-mcp", Error: "exit 1"},
		{Name: "calc", Scope: mcp.ScopeProject, State: mcp.StateConnected, Transport: "stdio", Target: "calc-mcp", Tools: []string{"add"}, ToolProblems: []string{"x: no name"}},
		{Name: "docs", Scope: mcp.ScopeProject, State: mcp.StateNeedsApproval, Transport: "http", Target: "https://example.test/mcp", Whole: "https://example.test/mcp"},
		{Name: "mail", Scope: mcp.ScopeLocal, State: mcp.StateFailed, OAuth: true, Transport: "http", Target: "https://example.test/mail"},
		{Name: "off", Scope: mcp.ScopePlugin, State: mcp.StateDisabled}, {Name: "no", Scope: mcp.ScopeUser, State: mcp.StateBlocked, Error: "the settings"},
		{Name: "agent", Scope: mcp.ScopeUser, State: mcp.StateIdle}, {Name: "slow", Scope: mcp.ScopeUser, State: mcp.StateStarting},
	}}})
	for _, width := range []int{60, 100} {
		m.width = width
		draw := func() string { return m.renderMCPSheet(width) }
		fitsAsEnglish(t, "servers", width, draw)
		for _, s := range m.mcpRows() {
			m.mcpPanel.page = s.Name
			fitsAsEnglish(t, s.Name, width, draw)
			for _, a := range mcpActions(s) { // the code compares these
				if i18n.Look(a) == a {
					t.Errorf("%q is not translated", a)
				}
			}
			if s.State == mcp.StateNeedsApproval {
				if v := stripANSI(draw()); !strings.Contains(v, "Das würdest du erlauben:\n    https://example.test/mcp") || !strings.Contains(v, "In diesem Projekt erlauben") {
					t.Errorf("%s", v)
				}
			}
		}
		m.mcpPanel.page = ""
	}
}

func TestGermanHooksPanel(t *testing.T) {
	load, status := hookList(t, 2)
	inGerman(t)
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openHooksSheet()
	m.applyHooks(hooksLoadedMsg{list: load()})
	draw := func(width int) func() string { return func() string { return m.renderHooksSheet(width) } }
	fitsAsEnglish(t, "hooks", 100, draw(100))
	m = pressKeys(t, m, kEnter)
	// The description is English, so the question is English as a whole.
	german := draw(100)()
	i18n.Use("en")
	if english := draw(100)(); german != english || !strings.Contains(german, "runs: echo hook-2") {
		t.Errorf("in German\n%s\nin English\n%s", german, english)
	}
	i18n.Use("de")
	if m = pressKeys(t, m, kUp, kEnter); status() != hooks.StatusDenied {
		t.Errorf("Deny made it %s", status())
	}
	m.applyHooks(hooksLoadedMsg{list: load()})
	if m = pressKeys(t, m, kEnter, kUp, kUp, kEnter); status() != hooks.StatusApproved {
		t.Errorf("Approve made it %s", status())
	}
	for _, s := range []hooks.Status{hooks.StatusApproved, hooks.StatusUnapproved, hooks.StatusChanged, hooks.StatusDenied, hooks.StatusDisabled, hooks.StatusNotEnabled, hooks.StatusUnreadable, hooks.StatusUntrusted} {
		if text := s.StatusText(); i18n.Look(text) == text {
			t.Errorf("no German for %q", text)
		}
	}
}

func TestGermanSkillsPanel(t *testing.T) {
	inGerman(t)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	o := plainOpts()
	o.Workspace = t.TempDir()
	m := newModel(o)
	m.width, m.height = 100, 40
	m.execCommand("/skills")
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "hello", Description: "Greet the user in French.", Scope: skills.ScopeProject, ModelInvocable: true, UserInvocable: true},
	}}, show: true})
	for _, width := range []int{60, 100} {
		fitsAsEnglish(t, "skills", width, func() string { return m.renderSkillsSheet(width) })
	}
	m = pressKeys(t, m, kSpace, kEsc)
	if v := strings.Join(m.history, ""); !strings.Contains(v, "1 Skill in diesem Projekt geändert") {
		t.Errorf("%s", v)
	}
	if data, _ := os.ReadFile(filepath.Join(o.Workspace, ".onlybash", "settings.local.json")); !strings.Contains(string(data), `"name-only"`) {
		t.Errorf("saved %s", data)
	}
}

func TestGermanPluginPanel(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.height = 40
	list := []config.PluginStatus{
		{ID: "demo@shop", Installed: true, Enabled: true, Description: "Shows things", Version: "1.0", Reason: "user", Source: "./demo", Hooks: 1},
		{ID: "off@shop", Installed: true}, {ID: "bad@shop", Installed: true, Problems: []string{"no file"}}, {ID: "wanted@shop"},
	}
	for _, width := range []int{60, 100} {
		m.width = width
		for tab := range pluginTabCount {
			s := &pluginSheet{list: list, shops: []config.PluginMarket{{Name: "shop", Source: "owner/repo", Offers: []config.PluginOffer{{ID: "new@shop", Name: "new", Market: "shop"}}}}}
			s.goTab(tab)
			m.pluginPanel = s
			draw := func() string { return m.renderPluginSheet(width) }
			fitsAsEnglish(t, pluginTabNames[tab], width, draw)
			switch tab {
			case tabInstalled:
				s.page = "demo@shop"
			case tabMarkets:
				s.page = "shop"
			default:
				continue
			}
			for _, ask := range []string{"", "remove", "uninstall"} {
				s.ask = ask
				fitsAsEnglish(t, s.page+" "+ask, width, draw)
				i18n.Use("en")
				english := len(m.pluginChoices(s))
				i18n.Use("de")
				if german := len(m.pluginChoices(s)); german != english {
					t.Errorf("%d choices, in English %d", german, english)
				}
			}
		}
		for _, scope := range []string{"", config.PluginScopeUser} {
			i18n.Use("en")
			_, english := m.pluginInstallChoices(&pluginSheet{scope: scope})
			i18n.Use("de")
			labels, german := m.pluginInstallChoices(&pluginSheet{scope: scope})
			if strings.Join(german, " ") != strings.Join(english, " ") {
				t.Errorf("the choices mean %v, in English %v", german, english)
			}
			if l := strings.Join(labels, " "); !strings.Contains(l, "Back to plugin list") {
				t.Errorf("the contents are listed in English, the choices as %s", l)
			}
		}
	}
}
