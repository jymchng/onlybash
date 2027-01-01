package tui

// Skills and MCP servers in the TUI, after Claude Code:
//
//   - every user-invocable skill is a slash command (/<name> [args]); the
//     line is sent as the turn and the runtime expands it to the skill;
//   - /skills lists the skills, /mcp the MCP servers and their state;
//     /mcp approve|deny SERVER decides on a project (.mcp.json) server;
//   - at start-up a dim notice names servers that failed or need approval
//     ("1 MCP server failed · /mcp"), as Claude Code's does.
//
// The client sends its working directory as the task's project_dir so the
// per-user daemon gives runs this project's skills and servers.

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// projectDirKey mirrors server.ProjectDirKey (the TUI does not import the
// server package).
const projectDirKey = "project_dir"

// projectDir is the absolute working directory sent with tasks.
func projectDir(o *Options) string {
	if o.Workspace == "" {
		return ""
	}
	if abs, err := filepath.Abs(o.Workspace); err == nil {
		return abs
	}
	return o.Workspace
}

// taskMetadata is the metadata every submitted task carries.
// TaskMetadata is the per-task settings this client sends with its tasks,
// for the CLI's goal-max print mode (PRD-026).
func TaskMetadata(o *Options) map[string]string { return taskMetadata(o) }

func taskMetadata(o *Options) map[string]string {
	// Nothing in this client decides queued approvals: what needs
	// permission is asked here (the TUI) or refused with the reason (print
	// mode), never parked in a queue.
	md := map[string]string{"no_approval_queue": "true"}
	if dir := projectDir(o); dir != "" {
		md[projectDirKey] = dir
	}
	if o.DontAskPlan && o.Permission == core.PermPlan {
		md["dont_ask_plan"] = "true" // runtime.DontAskPlanKey
	}
	// Claude Code's --system-prompt and --append-system-prompt.
	if o.PrintResult {
		// Nobody wakes a print-mode run later: it waits for its
		// background agents before it answers.
		md["await_background_agents"] = "true"
		md[core.MetaEndUnread] = "true"
		md[runtime.WaitCeilingKey] = strconv.FormatInt(printWait().Milliseconds(), 10)
		if o.InputFormat != "stream-json" {
			md["one_prompt"] = "true" // runtime.OnePromptKey
		}
	}
	if o.SystemPrompt != "" {
		md["system_prompt"] = o.SystemPrompt
	}
	if o.AppendSystemPrompt != "" {
		md["append_system_prompt"] = o.AppendSystemPrompt
	}
	if o.Agents != "" {
		md["agents"] = o.Agents
	}
	if o.MainAgent != "" {
		md[core.MetaMainAgent] = o.MainAgent
	}
	if goal := o.message().goal; goal != "" {
		md[core.MetaGoal] = goal
	}
	if o.JSONSchema != "" {
		md["json_schema"] = o.JSONSchema
	}
	if o.SettingSources != "" {
		md["setting_sources"] = o.SettingSources
	}
	if o.Settings != "" {
		md["settings"] = o.Settings
	}
	if o.PermissionPromptTool != "" {
		md["permission_prompt_tool"] = o.PermissionPromptTool
	}
	if o.PrintResult && strings.HasSuffix(o.OutputFormat, "json") {
		md[core.MetaDescribe] = "true"
	}
	if o.Suggestions || o.Recap {
		md[core.MetaAside] = "true"
	}
	if o.PipedInput {
		md["piped_input"] = "true"
	}
	if o.MentionsOff {
		md[core.MetaMentionsOff] = "true"
	}
	if o.SkipCriticalRm {
		md["skip_critical_rm"] = "true"
	}
	if o.SkipMountedRm {
		md["skip_mounted_rm"] = "true"
	}
	if o.Restricted {
		md[runtime.RestrictedKey] = "true"
	}
	if o.SafeMode {
		md["safe_mode"] = "true"
	}
	if o.Betas != "" {
		md["betas"] = o.Betas
	}
	if o.AppendSubagentPrompt != "" {
		md["append_subagent_system_prompt"] = o.AppendSubagentPrompt
	}
	if o.ExcludeDynamicSections {
		md["exclude_dynamic_system_prompt_sections"] = "true" // runtime.MovedSectionsKey
	}
	if o.Setup != "" {
		md["setup"] = o.Setup
	}
	if o.NoPrompt {
		md["no_prompt"] = "true"
	}
	if o.SetupOnly {
		md["setup_only"] = "true"
	}
	if o.HookEvents {
		md["hook_events"] = "true"
	}
	if o.HostAnswers {
		md[core.MetaPromptHost] = "true"
	}
	if o.RefusePrompts {
		md["permission_prompts"] = "none"
	}
	if o.Bare {
		md["bare"] = "true"
	}
	if o.RequireHooks {
		md["require_hooks"] = "true"
	}
	if o.MCPConfig != "" {
		md["mcp_config"] = o.MCPConfig
	}
	if o.StrictMCPConfig {
		md["strict_mcp_config"] = "true"
	}
	if len(o.PluginDirs) > 0 {
		md["plugin_dirs"] = strings.Join(o.PluginDirs, "\n")
	}
	if o.Channels != "" {
		md["channels"] = o.Channels
	}
	if o.DisableSlashCommands {
		md["disable_skills"] = "true"
	}
	o.PutEffort(md)
	if o.NoThinking {
		md["thinking"] = "off"
	} else if _, said := o.screen().ThinkingNow(); said {
		md["thinking"] = "on"
	}
	if o.NoPersistence {
		md["no_session_persistence"] = "true"
		md["no_spending"] = "true" // apart: stream-json input takes the other out
	}
	if o.Tools != "" {
		md["tools"] = o.Tools
	}
	if o.NewSession {
		md["new_session_id"] = "true"
	}
	if len(o.AddDirs) > 0 {
		md["add_dirs"] = strings.Join(o.AddDirs, "\n")
	}
	if o.FallbackModel != "" {
		md["fallback_model"] = o.FallbackModel
	}
	if len(o.AllowedTools) > 0 {
		md["allowed_tools"] = strings.Join(o.AllowedTools, "\n")
	}
	if len(o.DisallowedTools) > 0 {
		md["disallowed_tools"] = strings.Join(o.DisallowedTools, "\n")
	}
	for k, v := range o.kept().limits {
		md[k] = v
	}
	if len(md) == 0 {
		return nil
	}
	return md
}

// skillsLoadedMsg carries GET /v1/skills.
type skillsLoadedMsg struct {
	agents []agentdefs.Definition // GET /v1/agent-definitions, for "@"
	list   *client.SkillList
	err    error
	show   bool // render the list (/skills)
	// plugins is set when they were not read before (/reload-plugins).
	plugins *seenPlugins
}

// mcpLoadedMsg carries GET /v1/mcp.
type mcpLoadedMsg struct {
	list    *client.MCPList
	err     error
	show    bool // render the list (/mcp)
	startup bool // the start-up check: only problems are mentioned
	panel   bool // for the /mcp panel, which may be closed by now
}

// loadSkills fetches the skills for this project.
func (m *model) loadSkills(show bool) tea.Cmd {
	c, dir, own, session, more := m.opts.Client, projectDir(&m.opts), m.opts.Agents, m.sessionID, m.opts.folders()
	if c == nil || m.opts.SafeMode && !show {
		return nil
	}
	unseen := m.pluginsSeen == nil
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := c.ListSkills(ctx, dir, session, more)
		msg := skillsLoadedMsg{list: list, err: err, show: show}
		if unseen {
			stamp := config.PluginStamp(dir)
			if on, _, perr := config.PluginList(dir); perr == nil {
				msg.plugins = &seenPlugins{stamp, seePlugins(on)}
			}
		}
		// An older daemon has no such route: no agents to offer then.
		if defs, derr := c.ListAgentDefinitions(ctx, dir, more); derr == nil {
			msg.agents = agentdefs.ParseJSON(own).Over(agentdefs.Set{Definitions: defs.Definitions}).Definitions
		}
		return msg
	}
}

// loadMCP fetches the MCP servers' state; the daemon connects each server.
func (m *model) loadMCP(show, startup bool) tea.Cmd {
	return m.fetchMCP(show, startup, (*client.Client).ListMCP)
}

// reconnectMCP is loadMCP after connecting again to a server, or to all that
// failed.
func (m *model) reconnectMCP(server string) tea.Cmd {
	return m.fetchMCP(true, false, func(c *client.Client, ctx context.Context, dir string, plugged ...string) (*client.MCPList, error) {
		return c.ReconnectMCP(ctx, dir, server, plugged...)
	})
}

func (m *model) fetchMCP(show, startup bool, fetch func(*client.Client, context.Context, string, ...string) (*client.MCPList, error)) tea.Cmd {
	c, dir, panel, plugged := m.opts.Client, projectDir(&m.opts), m.mcpPanel != nil, m.opts.PluginDirs
	if c == nil {
		return nil
	}
	if m.opts.StrictMCPConfig {
		plugged = nil // the conversation does without them
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		list, err := fetch(c, ctx, dir, plugged...)
		return mcpLoadedMsg{list: list, err: err, show: show, startup: startup, panel: panel}
	}
}

// skillCommands are the slash-menu rows for user-invocable skills.
func skillCommands(list []skills.Skill) []slashCommand {
	var out []slashCommand
	for _, s := range list {
		if !s.UserInvocable || !s.Enabled() || s.Scope == skills.ScopeBundled && hasCommand(slashCommands, "/"+s.Name) {
			continue // /statusline and /doctor of the terminal start theirs
		}
		desc := strings.Join(strings.Fields(s.Description), " ")
		c := slashCommand{Name: "/" + s.Name, Description: desc + " (" + cmp.Or(fromAdded(s.Added), string(s.Scope)) + ")", Skill: true, Hint: s.ArgumentHint}
		if c.Replaces = s.Scope == skills.ScopeProject && (fullCommandName(c.Name) != c.Name || hasCommand(slashCommands, c.Name)); c.Replaces {
			c.Description = i18n.T("Replaces the built-in one · ") + c.Description // first: a narrow menu cuts the end
		}
		out = append(out, c)
	}
	return out
}

// allSkills are the skills with those of MCP servers. A plugin's skill goes
// before a server's of the same name.
func (m *model) allSkills() []skills.Skill {
	list := slices.Clone(m.skillList)
	for i := range m.mcpStatus {
		for _, k := range m.mcpStatus[i].Skills {
			if _, taken := skills.Find(list, k.Name); !taken {
				list = append(list, k)
			}
		}
	}
	return list
}

// setCommands puts the skills and the prompts of MCP servers in the / menu.
func (m *model) setCommands() {
	m.skillCmds = skillCommands(m.allSkills())
	for i := range m.mcpStatus {
		s := &m.mcpStatus[i]
		for j := range s.Prompts {
			shown, other := mcp.CommandNames(s.Name, s.Prompts[j].Name)
			if !hasCommand(m.skillCmds, "/"+shown) { // a plugin's skill goes first
				m.skillCmds = append(m.skillCmds, slashCommand{Name: "/" + shown, Aliases: []string{"/" + other}, Skill: true,
					Description: strings.TrimSpace(s.Prompts[j].Description + " (MCP)"), Hint: s.Prompts[j].Hint()})
			}
		}
	}
}

// applySkills records a skills fetch.
func (m *model) applySkills(msg skillsLoadedMsg) {
	if m.pluginsSeen == nil {
		m.pluginsSeen = msg.plugins
	}
	if msg.err != nil {
		if s := m.skillsPanel; msg.show && s != nil {
			s.loading, s.err = false, m.errText(msg.err, "")
		}
		if s := m.pluginPanel; s != nil {
			s.summary = i18n.T("Could not read the skills. ") + m.errText(msg.err, "/skill-doctor")
		}
		return
	}
	m.agentDefs = msg.agents
	m.skillList = msg.list.Skills
	m.setCommands()
	m.showCosts(msg.list.Uses)
	if msg.show && m.skillsPanel != nil { // not closed meanwhile
		m.openSkillsSheet(m.allSkills(), msg.list.Problems)
		m.skillsPanel.locked = msg.list.Locked
	}
}

// applyMCP records an MCP fetch.
func (m *model) applyMCP(msg mcpLoadedMsg) {
	if p := m.mcpPanel; p != nil && msg.show {
		p.loading, p.busy, p.err = false, "", ""
		if msg.err != nil {
			p.err = m.errText(msg.err, "")
		} else if msg.list.Error != "" {
			p.err = msg.list.Error
		}
	}
	if msg.panel && m.mcpPanel == nil {
		msg.show = false
	}
	if msg.err != nil {
		if msg.show && m.mcpPanel == nil {
			m.history = append(m.history, m.errorLine(i18n.T("Could not read the MCP servers. ")+m.errText(msg.err, "/mcp")))
		}
		return
	}
	m.mcpStatus = msg.list.Servers
	m.setCommands()
	switch {
	case msg.show && m.mcpPanel != nil:
		// The panel draws the fresh state.
	case msg.show:
		m.history = append(m.history, renderMCPList(m.styles, msg.list, flowWidth))
	case msg.startup && !mcpStarting(msg.list.Servers):
		if n := mcpNotice(msg.list.Servers); n != "" {
			m.history = append(m.history, m.styles.dim.Render("  "+n)+"\n\n")
		}
	}
}

func mcpStarting(st []mcp.Status) bool {
	return slices.ContainsFunc(st, func(s mcp.Status) bool { return s.State == mcp.StateStarting })
}

// mcpAgain asks once more after a while when a server was still starting: its
// state, and what it offers, come without being asked for.
func (m *model) mcpAgain(msg mcpLoadedMsg) tea.Cmd {
	if msg.err != nil || !mcpStarting(msg.list.Servers) {
		return nil
	}
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return bgMsg(func(m *model) tea.Cmd { return m.loadMCP(false, msg.startup) })
	})
}

// mcpNotice is the start-up line for servers that need attention.
func mcpNotice(st []mcp.Status) string {
	var failed, pending int
	for _, s := range st {
		switch s.State {
		case mcp.StateFailed:
			failed++
		case mcp.StateNeedsApproval:
			pending++
		}
	}
	var parts []string
	if failed > 0 {
		parts = append(parts, i18n.N(failed, "%d MCP server failed", "%d MCP servers failed"))
	}
	if pending > 0 {
		parts = append(parts, i18n.N(pending, "%d project MCP server needs approval", "%d project MCP servers need approval"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " · ") + " · /mcp"
}

// renderMCPList renders /mcp.
func renderMCPList(st *styles, list *client.MCPList, width int) string {
	var b textBuilder
	b.WriteString("  " + st.bold.Render(i18n.T("MCP Servers")) + "\n")
	if list.Error != "" {
		b.WriteString("  " + st.red.Render(list.Error) + "\n")
	}
	if len(list.Servers) == 0 {
		b.WriteString(st.dim.Render(i18n.T("  No MCP servers. Add one with: onlybash mcp add NAME COMMAND [ARGS...]")) + "\n")
	}
	nameW := 0
	for _, s := range list.Servers {
		nameW = max(nameW, len(s.Name))
	}
	for _, s := range list.Servers {
		name := s.Name + strings.Repeat(" ", nameW-len(s.Name))
		var state string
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
			state = st.green.Render("✔ "+i18n.T("connected")) + st.dim.Render(" · "+label)
		case mcp.StateNeedsApproval:
			state = st.yellow.Render(i18n.T("needs approval")) + st.dim.Render(" · /mcp approve "+s.Name)
			if s.Error != "" {
				state += st.dim.Render(" · " + previewOneLine(s.Error))
			}
		case mcp.StateStarting:
			state = st.dim.Render(i18n.T("starting…"))
		case mcp.StateDisabled:
			state = st.dim.Render(i18n.T("disabled"))
		case mcp.StateIdle:
			state = st.green.Render(i18n.T("approved")) + st.dim.Render(" · "+i18n.T("starts with its agent"))
		case mcp.StateBlocked:
			state = st.red.Render(truncate("✘ "+s.Error, max(10, width-nameW-20)))
		default:
			if s.OAuth && !s.SignedIn {
				state = st.yellow.Render(i18n.T("sign-in required")) + st.dim.Render(" · onlybash mcp login "+s.Name)
			} else {
				text := i18n.F("failed: %s", s.Error)
				if s.Retrying {
					text = i18n.F("failed, retrying: %s", s.Error)
				}
				state = st.red.Render(truncate("✘ "+text, max(10, width-nameW-20)))
			}
		}
		b.WriteString("  " + name + "  " + st.dim.Render(fmt.Sprintf("%-7s", s.Scope)) + "  " + state + "\n")
		if len(s.Unset) > 0 {
			b.WriteString("    " + st.yellow.Render(i18n.T("not set: ")+strings.Join(s.Unset, ", ")) + "\n")
		}
		if len(s.HeldBack) > 0 {
			b.WriteString("    " + st.yellow.Render(i18n.T("held back: ")+strings.Join(s.HeldBack, ", ")) + "\n")
		}
	}
	return b.String() + "\n"
}

const mcpHint = "[reconnect|enable|disable SERVER|all] [approve|deny SERVER]"

// switchMCP runs /mcp reconnect|enable|disable SERVER|all.
func (m *model) switchMCP(verb, name string) tea.Cmd {
	known := name == "all"
	var problems []string
	for _, s := range m.mcpStatus {
		if name != "all" && name != s.Name {
			continue
		}
		known = true
		if s.State == mcp.StateBlocked {
			problems = append(problems, mcp.ErrBlocked(s.Name, s.Error).Error())
			continue
		}
		on := verb == "enable"
		if verb == "reconnect" || on != (s.State == mcp.StateDisabled || s.State == mcp.StateNeedsApproval) {
			continue
		}
		var err error
		switch {
		case s.Scope != mcp.ScopeProject:
			err = config.SwitchMCP(projectDir(&m.opts), s.Name, on)
		case on: // the person decides on each, having seen what it runs
			err = errs.Errorf("%s comes with the project: look at it in /mcp, then /mcp approve %s", s.Name, s.Name)
		default:
			err = config.ApproveProjectMCP(projectDir(&m.opts), s.Name, false, "")
		}
		if err != nil {
			problems = append(problems, m.errText(err, ""))
		}
	}
	if !known {
		problems = append(problems, i18n.F("No MCP server is called %s.", name))
	}
	if len(problems) > 0 {
		m.history = append(m.history, m.errorLine(strings.Join(problems, "\n")))
		if !known {
			return nil
		}
	}
	if verb == "reconnect" {
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("Connecting again…"))+"\n")
		return m.reconnectMCP(name)
	}
	return m.loadMCP(true, false)
}

// mcpCommand runs /mcp and its words (mcpHint).
func (m *model) mcpCommand(args string) tea.Cmd {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return m.openMCPSheet()
	}
	if fields[0] == "approve" && len(fields) == 2 {
		// The page says what an approval lets run, and has the answer; Back is
		// chosen there, so that an Enter too many approves nothing.
		i := slices.IndexFunc(m.mcpStatus, func(s mcp.Status) bool { return s.Name == fields[1] })
		if i < 0 {
			m.history = append(m.history, m.errorLine(i18n.F("No MCP server is called %s.", fields[1])))
			return nil
		}
		m.mcpPanel = &mcpSheet{page: fields[1], action: len(mcpActions(m.mcpStatus[i])) - 1}
		m.menuOpen, m.mentionOpen = false, false
		return nil
	}
	if fields[0] == "deny" && len(fields) == 2 {
		dir := projectDir(&m.opts)
		if dir == "" {
			m.history = append(m.history, m.errorLine(i18n.T("The current folder cannot be read. Start onlybash in the project, then decide.")))
			return nil
		}
		shown := ""
		for _, s := range m.mcpStatus {
			if s.Name == fields[1] {
				shown = s.ApprovalHash
			}
		}
		if err := config.ApproveProjectMCP(dir, fields[1], false, shown); err != nil {
			m.history = append(m.history, m.errorLine(i18n.T("Not saved. ")+m.errText(err, "/mcp "+args)))
			return nil
		}
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.F("Refused project MCP server %q", fields[1]))+"\n")
		return m.loadMCP(true, false)
	}
	if slices.Contains([]string{"reconnect", "enable", "disable"}, fields[0]) && len(fields) == 2 {
		return m.switchMCP(fields[0], fields[1])
	}
	m.history = append(m.history, m.styles.red.Render(i18n.F("  usage: %s", "/mcp "+mcpHint))+"\n\n")
	return nil
}

// runSkill sends "/<skill> args" as the turn; the runtime expands it.
func (m *model) runSkill(name, args string) tea.Cmd {
	if m.running {
		m.history = append(m.history, m.styles.dim.Render(i18n.T("  wait for the turn to finish"))+"\n\n")
		return nil
	}
	text := strings.TrimSpace(name + " " + args)
	own := slices.ContainsFunc(m.skillCmds, func(c slashCommand) bool { return c.Name == name && c.Replaces })
	if own && !m.toldOnce[name] {
		if m.toldOnce == nil {
			m.toldOnce = map[string]bool{}
		}
		m.toldOnce[name] = true
		m.sessionReply(text, i18n.F("This is the project's own %s, in place of the built-in one. /skills can switch it off.", name), false)
	} else {
		m.addSent(text)
	}
	m.startTurn()
	return m.submitTyped(text)
}
