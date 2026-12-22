package tui

// The /mcp panel, after Claude Code's (research/claude-code-agent-ux/
// screenshots/cc-65-mcp, cc-66-mcp-server): a list in the prompt box's
// place, grouped by where each server is configured,
//
//	MCP servers
//	3 servers
//
//	  Project MCPs (.mcp.json)
//	❯ ✔ calc            1 tool
//	  ⚠ docs            needs approval
//	  User MCPs
//	  ✘ search          failed
//
//	↑/↓ to navigate · enter to view · esc to close
//
// and, on Enter, the server's page (Status, Scope, URL or Command,
// Capabilities) with its actions: View tools, Approve / Deny for a project
// server, Back.

import (
	"context"
	"time"

	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

type mcpSheet struct {
	loading bool
	err     string
	cursor  int
	page    string // server name whose page is open
	action  int
	tools   bool // the page's tool list is open
}

var mcpGroups = []struct {
	scope mcp.Scope
	title string
}{
	{mcp.ScopeLocal, "Local MCPs (this project, only you)"},
	{mcp.ScopeProject, "Project MCPs (.mcp.json)"},
	{mcp.ScopeUser, "User MCPs"},
	{mcp.ScopePlugin, "Plugin MCPs"},
}

// openMCPSheet opens the panel and fetches the live state.
func (m *model) openMCPSheet() tea.Cmd {
	m.mcpPanel = &mcpSheet{loading: true}
	m.menuOpen, m.mentionOpen = false, false
	return m.loadMCP(true, false)
}

// mcpRows is the servers in display order.
func (m model) mcpRows() []mcp.Status {
	var out []mcp.Status
	for _, g := range mcpGroups {
		for _, s := range m.mcpStatus {
			if s.Scope == g.scope {
				out = append(out, s)
			}
		}
	}
	for _, s := range m.mcpStatus {
		known := false
		for _, g := range mcpGroups {
			known = known || s.Scope == g.scope
		}
		if !known {
			out = append(out, s)
		}
	}
	return out
}

func (m model) mcpPageServer() (mcp.Status, bool) {
	for _, s := range m.mcpStatus {
		if s.Name == m.mcpPanel.page {
			return s, true
		}
	}
	return mcp.Status{}, false
}

// mcpActions is the server page's menu.
func mcpActions(s mcp.Status) []string {
	acts := []string{}
	if len(s.Tools) > 0 {
		acts = append(acts, "View tools")
	}
	if s.OAuth {
		if s.SignedIn {
			acts = append(acts, "Sign out")
		} else {
			acts = append(acts, "Sign in")
		}
	}
	if s.Scope == mcp.ScopeProject {
		switch s.State {
		case mcp.StateNeedsApproval:
			acts = append(acts, "Approve in this project", "Deny in this project")
		case mcp.StateDisabled:
			acts = append(acts, "Approve in this project")
		default:
			acts = append(acts, "Disable in this project")
		}
	}
	acts = append(acts, "Reconnect", "Back")
	return acts
}

func (m *model) handleMCPKey(msg tea.KeyMsg) tea.Cmd {
	p := m.mcpPanel
	key := msg.String()
	if p.page != "" {
		s, ok := m.mcpPageServer()
		if !ok {
			p.page = ""
			return nil
		}
		if p.tools {
			if key == "esc" || key == "left" || key == "enter" {
				p.tools = false
			}
			return nil
		}
		acts := mcpActions(s)
		switch key {
		case "up":
			if p.action > 0 {
				p.action--
			}
		case "down":
			if p.action < len(acts)-1 {
				p.action++
			}
		case "esc", "left":
			p.page = ""
		case "enter":
			switch acts[p.action] {
			case "View tools":
				p.tools = true
			case "Back":
				p.page = ""
			case "Sign in":
				return m.mcpSignIn(s)
			case "Sign out":
				return m.mcpSignOut(s)
			case "Reconnect":
				p.loading = true
				return m.loadMCP(true, false)
			default:
				approve := strings.HasPrefix(acts[p.action], "Approve")
				dir := projectDir(m.opts)
				if dir == "" {
					p.err = "no project directory"
					return nil
				}
				if err := config.ApproveProjectMCP(dir, s.Name, approve, s.ApprovalHash); err != nil {
					p.err = err.Error()
					return nil
				}
				p.loading, p.action = true, 0
				return m.loadMCP(true, false)
			}
		}
		return nil
	}
	rows := m.mcpRows()
	switch key {
	case "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down":
		if p.cursor < len(rows)-1 {
			p.cursor++
		}
	case "enter", "right":
		if p.cursor < len(rows) {
			p.page, p.action, p.tools = rows[p.cursor].Name, 0, false
		}
	case "esc", "ctrl+c", "q":
		m.mcpPanel = nil
	}
	return nil
}

func mcpStateCell(st *styles, s mcp.Status) (glyph, text string) {
	switch s.State {
	case mcp.StateConnected:
		label := plural(len(s.Tools), "tool", "tools")
		if s.OAuth {
			label += " · oauth"
		}
		if s.ToolLoading != "" {
			label += " · " + s.ToolLoading
		}
		return st.green.Render("✔"), label
	case mcp.StateNeedsApproval:
		return st.yellow.Render("⚠"), "needs approval"
	case mcp.StateDisabled:
		return st.dim.Render("◯"), "disabled"
	}
	if s.OAuth && !s.SignedIn {
		return st.yellow.Render("⚠"), "sign-in required"
	}
	return st.red.Render("✘"), "failed"
}

func (m model) renderMCPSheet(width int) string {
	p, st := m.mcpPanel, m.styles
	var b strings.Builder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	if p.page != "" {
		if s, ok := m.mcpPageServer(); ok {
			b.WriteString(m.renderMCPPage(s, width))
			return b.String()
		}
	}
	b.WriteString("  " + st.bold.Render("MCP servers") + "\n")
	switch {
	case p.loading && len(m.mcpStatus) == 0:
		b.WriteString("  " + st.dim.Render("Checking servers…") + "\n")
	case p.err != "":
		b.WriteString("  " + st.red.Render(p.err) + "\n")
	default:
		b.WriteString("  " + st.dim.Render(plural(len(m.mcpStatus), "server", "servers")) + "\n")
	}
	b.WriteString("\n")
	if len(m.mcpStatus) == 0 && !p.loading {
		b.WriteString("  " + st.dim.Render("No MCP servers. Add one: onlybash mcp add NAME -- COMMAND, or a .mcp.json in the project.") + "\n")
	}
	nameW := 0
	for _, s := range m.mcpStatus {
		nameW = max(nameW, lipgloss.Width(s.Name))
	}
	rows := m.mcpRows()
	group := mcp.Scope("-")
	for i, s := range rows {
		if s.Scope != group {
			group = s.Scope
			title := string(s.Scope)
			for _, g := range mcpGroups {
				if g.scope == s.Scope {
					title = g.title
				}
			}
			b.WriteString("    " + st.dim.Render(title) + "\n")
		}
		on := i == p.cursor
		prefix := "    "
		name := s.Name + strings.Repeat(" ", nameW-lipgloss.Width(s.Name))
		if on {
			prefix = "  " + st.cyan.Render("❯") + " "
			name = st.cyan.Render(name)
		}
		glyph, text := mcpStateCell(st, s)
		b.WriteString(prefix + glyph + " " + name + "   " + st.dim.Render(text) + "\n")
	}
	b.WriteString("\n  " + st.dim.Render("Learn more: docs/skills-and-mcp.md") + "\n")
	b.WriteString("\n  " + st.dim.Render("↑/↓ to navigate · enter to view · esc to close") + "\n")
	return b.String()
}

func (m model) renderMCPPage(s mcp.Status, width int) string {
	p, st := m.mcpPanel, m.styles
	var b strings.Builder
	b.WriteString("  " + st.bold.Render(s.Name) + "\n")
	b.WriteString("  " + st.dim.Render("MCP server") + "\n\n")
	if p.tools {
		b.WriteString("  " + st.bold.Render("Tools") + "\n")
		for _, t := range s.Tools {
			b.WriteString("    " + truncate(mcp.ToolName(s.Name, t), max(10, width-6)) + "\n")
		}
		b.WriteString("\n  " + st.dim.Render("esc to go back") + "\n")
		return b.String()
	}
	glyph, text := mcpStateCell(st, s)
	status := glyph + " " + s.State
	if s.State == mcp.StateConnected {
		status = glyph + " connected"
	}
	target := "Command:"
	if s.Transport == "http" || s.Transport == "sse" {
		target = "URL:"
	}
	rows := [][2]string{
		{"Status", status},
		{"Scope", string(s.Scope)},
	}
	if s.OAuth {
		auth := st.yellow.Render("sign-in required") + st.dim.Render(" · run: onlybash mcp login "+s.Name)
		if s.SignedIn {
			auth = st.green.Render("✔ signed in")
		}
		rows = append(rows, [2]string{"Auth", auth})
	}
	if s.Source != "" {
		rows = append(rows, [2]string{"Config", s.Source})
	}
	rows = append(rows, [2]string{strings.TrimSuffix(target, ":"), s.Target})
	if s.Server != "" {
		rows = append(rows, [2]string{"Server", s.Server})
	}
	rows = append(rows, [2]string{"Capabilities", text})
	if note := mcp.UnpinnedNote(s.Unpinned); note != "" {
		rows = append(rows, [2]string{"Warning", previewOneLine(note)})
	}
	if s.Error != "" {
		rows = append(rows, [2]string{"Error", st.red.Render(previewOneLine(s.Error))})
	}
	for _, l := range m.kv(rows) {
		b.WriteString("  " + truncate(l, max(10, width-4)) + "\n")
	}
	if p.err != "" {
		b.WriteString("  " + st.red.Render(p.err) + "\n")
	}
	b.WriteString("\n")
	for i, a := range mcpActions(s) {
		if i == p.action {
			b.WriteString("  " + st.cyan.Render("❯ "+a) + "\n")
		} else {
			b.WriteString("    " + a + "\n")
		}
	}
	b.WriteString("\n  " + st.dim.Render("↑/↓ to navigate · enter to select · esc to go back") + "\n")
	return b.String()
}

// mcpAuthMsg reports a finished MCP sign-in or sign-out in the TUI process.
type mcpAuthMsg struct {
	name   string
	signIn bool
	scope  string
	err    error
}

// mcpSignIn runs the OAuth browser flow in the TUI process (the daemon has no
// browser), so the operator approves in their own browser; then it reloads the
// server's state.
func (m *model) mcpSignIn(s mcp.Status) tea.Cmd {
	cfg, ok := config.MCPEntry(projectDir(m.opts), s.Name)
	if !ok {
		m.mcpPanel.err = "server config not found"
		return nil
	}
	home := config.Home()
	var oauthCfg mcp.OAuthConfig
	if cfg.OAuth != nil {
		oauthCfg = *cfg.OAuth
	}
	url := cfg.URL
	m.mcpPanel.loading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		tok, err := mcp.Login(ctx, home, s.Name, oauthCfg, url, func(u string) { _ = openInBrowser(u) })
		return mcpAuthMsg{name: s.Name, signIn: true, scope: tok.Scope, err: err}
	}
}

// mcpSignOut forgets a server's stored OAuth token and reloads its state.
func (m *model) mcpSignOut(s mcp.Status) tea.Cmd {
	home := config.Home()
	return func() tea.Msg {
		_, err := mcp.Logout(home, s.Name)
		return mcpAuthMsg{name: s.Name, signIn: false, err: err}
	}
}
