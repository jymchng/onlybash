package tui

// The /mcp panel, after Claude Code's (research/claude-code-agent-ux/
// screenshots/cc-65-mcp, cc-66-mcp-server): a list in the prompt box's
// place, grouped by where each server is configured,
//
//	MCP servers
//	3 servers
//
//	  Project MCPs (.mcp.json, agent files)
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
	"errors"
	"net/url"
	"time"

	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/startedby"
)

type mcpSheet struct {
	_       [0]func()
	loading bool
	busy    string // what loading waits for; "": the servers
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
	{mcp.ScopeLocal, i18n.Mark("Local MCPs (this project, only you)")},
	{mcp.ScopeProject, i18n.Mark("Project MCPs (.mcp.json, agent files)")},
	{mcp.ScopeUser, i18n.Mark("User MCPs")},
	{mcp.ScopePlugin, i18n.Mark("Plugin MCPs")},
}

// openMCPSheet opens the panel and fetches the live state.
func (m *model) openMCPSheet() tea.Cmd {
	m.mcpPanel = &mcpSheet{loading: true}
	m.menuOpen, m.mentionOpen = false, false
	return m.loadMCP(true, false)
}

// mcpRows is the servers in display order.
func (m *model) mcpRows() []mcp.Status {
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

func (m *model) mcpPageServer() (mcp.Status, bool) {
	for _, s := range m.mcpStatus {
		if s.Name == m.mcpPanel.page {
			return s, true
		}
	}
	return mcp.Status{}, false
}

// mcpActions is the server page's menu, in English: the code compares it, the
// page translates it.
func mcpActions(s mcp.Status) []string {
	acts := []string{}
	if s.State == mcp.StateBlocked { // only the settings change that
		return append(acts, i18n.Mark("Back"))
	}
	if len(s.Tools) > 0 {
		acts = append(acts, i18n.Mark("View tools"))
	}
	if s.OAuth {
		if s.SignedIn {
			acts = append(acts, i18n.Mark("Sign out"))
		} else {
			acts = append(acts, i18n.Mark("Sign in"))
		}
	}
	if s.Scope == mcp.ScopeProject {
		switch s.State {
		case mcp.StateNeedsApproval:
			acts = append(acts, i18n.Mark("Approve in this project"), i18n.Mark("Deny in this project"))
		case mcp.StateDisabled:
			acts = append(acts, i18n.Mark("Approve in this project"))
		default:
			acts = append(acts, i18n.Mark("Disable in this project"))
		}
	}
	if s.State != mcp.StateDisabled && s.State != mcp.StateNeedsApproval && s.State != mcp.StateIdle {
		acts = append(acts, i18n.Mark("Reconnect"))
	}
	if s.Scope != mcp.ScopeProject {
		acts = append(acts, map[bool]string{true: i18n.Mark("Enable"), false: i18n.Mark("Disable")}[s.State == mcp.StateDisabled])
	}
	return append(acts, i18n.Mark("Back"))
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
				p.loading, p.busy, p.err = true, i18n.T("Connecting again…"), ""
				return m.reconnectMCP(s.Name)
			case "Disable", "Enable":
				if err := config.SwitchMCP(projectDir(&m.opts), s.Name, acts[p.action] == "Enable"); err != nil {
					p.err = m.errText(err, "")
					return nil
				}
				p.loading, p.action = true, 0
				return m.loadMCP(true, false)
			default:
				approve := strings.HasPrefix(acts[p.action], "Approve")
				dir := projectDir(&m.opts)
				if dir == "" {
					p.err = i18n.T("The current folder cannot be read. Start onlybash in the project, then decide.")
					return nil
				}
				var err error
				if approve && startedby.Agent() {
					err = startedby.Refusal()
				} else {
					err = config.ApproveProjectMCP(dir, s.Name, approve, s.ApprovalHash)
				}
				if err != nil {
					p.err = i18n.T("Not saved. ") + m.errText(err, "")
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

// maxToolProblems is how many a server's page shows.
const maxToolProblems = 5

func mcpStateCell(st *styles, s mcp.Status) (glyph, text string) {
	switch s.State {
	case mcp.StateConnected:
		label := i18n.N(len(s.Tools), "%d tool", "%d tools")
		if n := len(s.ToolProblems); n > 0 {
			label += " · " + i18n.N(n, "%d tool problem", "%d tool problems")
		}
		if s.OAuth {
			label += " · oauth"
		}
		if s.ToolLoading != "" {
			label += " · " + s.ToolLoading
		}
		return st.green.Render("✔"), label
	case mcp.StateNeedsApproval:
		return st.yellow.Render("⚠"), i18n.T("needs approval")
	case mcp.StateStarting:
		return st.dim.Render("◌"), i18n.T("starting…")
	case mcp.StateDisabled:
		return st.dim.Render("◯"), i18n.T("disabled")
	case mcp.StateIdle:
		return st.green.Render("✔"), i18n.T("starts with its agent")
	case mcp.StateBlocked:
		return st.red.Render("✘"), i18n.T("blocked")
	}
	if s.OAuth && !s.SignedIn {
		return st.yellow.Render("⚠"), i18n.T("sign-in required")
	}
	if s.Retrying {
		return st.red.Render("✘"), i18n.T("failed · retrying")
	}
	return st.red.Render("✘"), i18n.T("failed")
}

func (m *model) renderMCPSheet(width int) string {
	p, st := m.mcpPanel, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	if p.page != "" {
		if s, ok := m.mcpPageServer(); ok {
			b.WriteString(m.renderMCPPage(s, width))
			return b.String()
		}
	}
	b.WriteString("  " + st.bold.Render(i18n.T("MCP servers")) + "\n")
	switch {
	case p.loading:
		b.WriteString("  " + st.dim.Render(i18n.T("Checking servers…")) + "\n")
	case p.err != "":
		b.WriteString(errorRows(st, p.err, width))
	default:
		b.WriteString("  " + st.dim.Render(i18n.N(len(m.mcpStatus), "%d server", "%d servers")) + "\n")
	}
	b.WriteString("\n")
	if len(m.mcpStatus) == 0 && !p.loading && p.err == "" {
		b.WriteString("  " + st.dim.Render(i18n.T("No MCP servers. Add one: onlybash mcp add NAME -- COMMAND, or a .mcp.json in the project.")) + "\n")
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
					title = i18n.Look(g.title)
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
		if s.State == mcp.StateBlocked || s.State == mcp.StateFailed && (!s.OAuth || s.SignedIn) {
			text += i18n.T(" · enter shows why")
		}
		if len(s.Unset) > 0 {
			text += i18n.T(" · not set: ") + strings.Join(s.Unset, ", ")
		}
		if len(s.HeldBack) > 0 {
			text += i18n.T(" · held back: ") + strings.Join(s.HeldBack, ", ")
		}
		b.WriteString(st.hit(hitEnter, i, on) + prefix + glyph + " " + name + "   " + st.dim.Render(text) + "\n")
	}
	b.WriteString("\n  " + st.dim.Render(i18n.T("Learn more: docs/skills-and-mcp.md")) + "\n")
	hint := i18n.T("↑/↓ to navigate · enter to view · esc to close")
	if p.err != "" {
		hint = i18n.Look(retryHint)
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}

func (m *model) renderMCPPage(s mcp.Status, width int) string {
	p, st := m.mcpPanel, m.styles
	var b textBuilder
	b.WriteString("  " + st.bold.Render(s.Name) + "\n")
	b.WriteString("  " + st.dim.Render(i18n.T("MCP server")) + "\n\n")
	if p.tools {
		b.WriteString("  " + st.bold.Render(i18n.T("Tools")) + "\n")
		for _, t := range s.Tools {
			b.WriteString("    " + truncate(mcp.ToolName(s.Name, t), max(10, width-6)) + "\n")
		}
		b.WriteString("\n  " + st.dim.Render(i18n.T("esc to go back")) + "\n")
		return b.String()
	}
	glyph, text := mcpStateCell(st, s)
	status := glyph + " " + stateWord(s.State)
	switch s.State {
	case mcp.StateConnected:
		status = glyph + " " + i18n.T("connected")
	case mcp.StateIdle:
		status = glyph + " " + i18n.F("approved, %s", text)
	}
	target := i18n.T("Command:")
	if s.Transport != "stdio" {
		target = "URL:"
	}
	source := strings.TrimSuffix(i18n.T("Config:"), ":") // “Config” alone is the tab of settings
	rows := [][2]string{
		{i18n.T("Status"), status},
		{i18n.T("Scope"), string(s.Scope)},
	}
	if s.OAuth {
		auth := st.yellow.Render(i18n.T("sign-in required")) + st.dim.Render(i18n.F(" · run: onlybash mcp login %s", s.Name))
		if s.SignedIn {
			auth = st.green.Render("✔ " + i18n.T("signed in"))
		}
		rows = append(rows, [2]string{i18n.T("Auth"), auth})
	}
	if s.Source != "" {
		rows = append(rows, [2]string{source, s.Source})
	}
	rows = append(rows, [2]string{strings.TrimSuffix(target, ":"), s.Target})
	if s.Cwd != "" {
		rows = append(rows, [2]string{i18n.T("Folder"), s.Cwd})
	}
	if s.Server != "" {
		rows = append(rows, [2]string{i18n.T("Server"), s.Server})
	}
	if s.Protocol != "" {
		rows = append(rows, [2]string{i18n.T("Protocol"), "MCP " + s.Protocol})
	}
	if n := len(s.Resources); n > 0 {
		text += " · " + i18n.N(n, "%d resource", "%d resources")
	}
	if n := len(s.Prompts); n > 0 {
		text += " · " + i18n.N(n, "%d prompt", "%d prompts")
	}
	if n := len(s.Skills); n > 0 {
		text += " · " + i18n.N(n, "%d skill", "%d skills")
	}
	rows = append(rows, [2]string{i18n.T("Capabilities"), text})
	if note := mcp.UnpinnedNote(s.Unpinned); note != "" {
		rows = append(rows, [2]string{i18n.T("Warning"), previewOneLine(note)})
	}
	for _, l := range m.kv(rows) {
		b.WriteString("  " + ansi.Truncate(l, max(10, width-3), "…") + "\n")
	}
	for _, note := range []string{mcp.UnsetNote(s.Unset), mcp.HeldBackNote(s.HeldBack), s.TimeoutNote} {
		if note == "" {
			continue
		}
		b.WriteString("\n")
		for _, l := range wrapText(i18n.T("Warning: ")+note, max(20, width-4)) {
			b.WriteString("  " + st.yellow.Render(l) + "\n")
		}
	}
	if len(s.ToolProblems) > 0 {
		b.WriteString("\n")
		for i, p := range s.ToolProblems {
			if i == maxToolProblems {
				b.WriteString("  " + st.yellow.Render(i18n.F("and %d more: onlybash mcp get %s", len(s.ToolProblems)-i, s.Name)) + "\n")
				break
			}
			for _, l := range wrapText(i18n.T("Tool ")+p, max(20, width-4)) {
				b.WriteString("  " + st.yellow.Render(l) + "\n")
			}
		}
	}
	title, text := i18n.T("Runs for its headers:"), s.HeadersHelper
	if s.Whole != "" { // nothing of what an approval covers is cut off
		title, text = i18n.T("You would approve:"), s.Whole
	}
	if text != "" {
		b.WriteString("\n  " + title + "\n")
		for _, para := range strings.Split(text, "\n") {
			for _, l := range commandLines(shownText(para), max(10, width-6)) {
				b.WriteString("    " + l + "\n")
			}
		}
	}
	if s.Error != "" {
		label := i18n.T("Error: ")
		if s.State == mcp.StateBlocked {
			label = i18n.T("Not started: ")
		}
		b.WriteString("\n" + errorRows(st, label+s.Error, width))
		if s.Retrying {
			b.WriteString("  " + st.dim.Render(i18n.T("OnlyBash keeps trying in the background. Disable stops that.")) + "\n")
		} else if s.State == mcp.StateFailed && (!s.OAuth || s.SignedIn) {
			b.WriteString("  " + st.dim.Render(i18n.T("Correct the server's entry or start what it needs, then Reconnect.")) + "\n")
		}
	}
	if p.loading {
		b.WriteString("\n  " + st.dim.Render(firstNonEmptyStr(p.busy, i18n.T("Checking servers…"))) + "\n")
	} else if p.err != "" {
		b.WriteString("\n" + errorRows(st, p.err, width))
	}
	b.WriteString("\n")
	for i, a := range mcpActions(s) {
		b.WriteString(st.hit(hitEnter, i, i == p.action))
		if i == p.action {
			b.WriteString("  " + st.cyan.Render("❯ "+i18n.Look(a)) + "\n")
		} else {
			b.WriteString("    " + i18n.Look(a) + "\n")
		}
	}
	b.WriteString("\n  " + st.dim.Render(i18n.T("↑/↓ to navigate · enter to select · esc to go back")) + "\n")
	return b.String()
}

// mcpAuthMsg reports a finished MCP sign-in or sign-out in the TUI process.
type mcpAuthMsg struct {
	name   string
	signIn bool
	scope  string
	secret bool // the client secret went too
	err    error
}

// mcpSignIn runs the OAuth browser flow in the TUI process (the daemon has no
// browser), so the operator approves in their own browser; then it reloads the
// server's state.
func (m *model) mcpSignIn(s mcp.Status) tea.Cmd {
	if m.signInElsewhere(s.Name, false) {
		return nil
	}
	cfg, ok := config.MCPEntry(projectDir(&m.opts), s.Name)
	if !ok {
		m.mcpPanel.err = i18n.F("This project's settings here do not define %s. Sign in where it is defined: onlybash mcp login %s", s.Name, s.Name)
		return nil
	}
	home := config.Home()
	oauthCfg := cfg.SignIn(home, s.Name)
	serverURL := cfg.URL
	m.mcpPanel.loading, m.mcpPanel.busy, m.mcpPanel.err = true, i18n.T("Waiting for you to sign in in the browser…"), ""
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		tok, err := mcp.Login(ctx, home, s.Name, oauthCfg, serverURL, func(u string) { _ = openInBrowser(u) })
		return mcpAuthMsg{name: s.Name, signIn: true, scope: tok.Scope, err: err}
	}
}

// mcpSignOut forgets a server's stored OAuth token and reloads its state.
func (m *model) mcpSignOut(s mcp.Status) tea.Cmd {
	if m.signInElsewhere(s.Name, true) {
		return nil
	}
	home := config.Home()
	cfg, _ := config.MCPEntry(projectDir(&m.opts), s.Name)
	return func() tea.Msg {
		secret := mcp.HasClientSecret(home, s.Name, &cfg)
		_, err := mcp.Logout(home, s.Name)
		return mcpAuthMsg{name: s.Name, signIn: false, secret: secret, err: err}
	}
}

// mcpAuthErrText says why a sign-in or sign-out failed. The error is the MCP
// server's or the browser flow's, not the daemon's.
func mcpAuthErrText(msg mcpAuthMsg, again string) string {
	if !msg.signIn {
		return i18n.F("Could not sign out of %s: %s", msg.name, msg.err.Error())
	}
	why := msg.err.Error()
	var ue *url.Error
	switch {
	case errors.As(msg.err, &ue):
		why = i18n.F("its server is not answering (%s)", rootCause(msg.err))
	case errors.Is(msg.err, context.DeadlineExceeded):
		why = i18n.T("nobody finished it in the browser within 5 minutes")
	}
	return i18n.F("Could not sign in to %s: %s.", msg.name, why) + again
}
