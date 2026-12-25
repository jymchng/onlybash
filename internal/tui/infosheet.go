package tui

// The Settings sheet behind /status, /usage and /config, after Claude
// Code's (research/claude-code-agent-ux/screenshots/cc-65..68): a panel in
// the prompt box's place with tabs
//
//	Settings  Status   Config   Usage   Stats
//
// switched with ←/→ and closed with esc. /goal with no condition uses the
// same sheet with a single "Goal" page.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

var settingsTabs = []string{"Status", "Config", "Usage", "Stats"}

type infoSheet struct {
	help    bool
	tabs    []string
	tab     int
	scroll  int
	log     *changelogView // the Changelog tab
	export  *exportView    // the Export tab
	sandbox *sandboxView   // the Sandbox tab
	cut     []string       // instruction files the model gets in part, or large ones
	notes   string         // that auto memory is over its limit
}

// openInfo opens the sheet on a tab: one of settingsTabs, or "Goal".
func (m *model) openInfo(tab string) {
	if tab == "Goal" || tab == "Goals" {
		m.info = &infoSheet{tabs: []string{tab}}
		m.menuOpen, m.mentionOpen = false, false
		return
	}
	s := &infoSheet{tabs: settingsTabs}
	for i, t := range settingsTabs {
		if t == tab {
			s.tab = i
		}
	}
	m.styleShown = m.styleRow()
	if !m.opts.RemoteServer {
		loaded, _, _, _ := m.projectInstructions(projectDir(&m.opts)) // /memory says an error
		for _, l := range loaded {
			if text := l.Problem(); text != "" && l.Why != memory.ImportMissing {
				s.cut = append(s.cut, termtext.Printable(l.File.Path()+": "+text))
			}
		}
	}
	if !m.opts.RemoteServer {
		s.notes = NotesOverLimit(projectDir(&m.opts))
	}
	m.info = s
	m.menuOpen, m.mentionOpen = false, false
}

func (m *model) handleInfoKey(msg tea.KeyMsg) tea.Cmd {
	s := m.info
	if msg.String() == "shift+tab" {
		// The footer's permission cycle stays available while a sheet is
		// open, including the goal-max Goals tab.
		return m.cyclePermission()
	}
	if s.sandbox != nil {
		m.handleSandboxKey(msg)
		return nil
	}
	if s.export != nil {
		return m.handleExportKey(msg)
	}
	if s.log != nil {
		m.handleChangelogKey(msg)
		return nil
	}
	if s.tabs[s.tab] == "Goals" {
		if cmd, ok := m.handleGoalsKey(msg); ok {
			return cmd
		}
	}
	onUsage := !s.help && s.tabs[s.tab] == "Usage"
	if days := spendingKeys[msg.String()]; onUsage && (days != 0 || msg.String() == "r") {
		return m.loadSpending(days)
	}
	switch msg.String() {
	case "o":
		if s.tabs[s.tab] == "Config" { // the list, and the command to choose with
			m.info = nil
			m.outputStyleCommand("")
			m.input.SetValue("/output-style ")
		}
	case "s", "r":
		if s.tabs[s.tab] == "Config" {
			return m.toggleAside(msg.String())
		}
	case "t":
		if s.tabs[s.tab] == "Config" {
			m.toggleThinking()
		}
	case "enter":
		if s.tabs[s.tab] == "Config" {
			return m.toggleEditorMode()
		}
	case "q":
		if !s.help {
			m.info = nil
		}
	case "esc", "ctrl+c":
		m.info = nil
	case "left":
		s.tab = (s.tab + len(s.tabs) - 1) % len(s.tabs)
		s.scroll = 0
	case "right", "tab":
		s.tab = (s.tab + 1) % len(s.tabs)
		s.scroll = 0
	case "down":
		if s.help {
			s.scroll = min(s.scroll+1, max(0, len(m.helpCommands())-1))
		} else {
			s.scroll++
		}
	case "up":
		if s.scroll > 0 {
			s.scroll--
		}
	}
	if !onUsage && m.info != nil && s.tabs[s.tab] == "Usage" {
		return m.loadSpending(0)
	}
	return nil
}

func (m *model) renderInfoSheet(width int) string {
	s, st := m.info, m.styles
	if s.help {
		return m.renderHelpSheet(width)
	}
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	if len(s.tabs) == 1 {
		title := s.tabs[0]
		if title == "Goals" {
			title = "Goal-max"
		}
		if title == "Goal" && m.goal != nil {
			b.WriteString("  " + st.bold.Render("Goal "+m.goal.status()) + "\n")
		} else {
			b.WriteString("  " + st.bold.Render(title) + "\n\n")
		}
	} else {
		bar := "  " + st.bold.Render("Settings") + "  "
		for i, t := range s.tabs {
			bar += tabLabel(st, t, i == s.tab) + " "
		}
		b.WriteString(bar + "\n\n")
	}
	var lines []string
	switch s.tabs[s.tab] {
	case "Goal":
		lines = m.goalTab(width)
	case "Goals":
		lines = m.goalsTab(width)
	case "Status":
		lines = m.statusTab()
	case "Config":
		lines = m.configTab()
	case "Usage":
		lines = m.usageTab(width)
	case "Stats":
		lines = m.statsTab()
	case "Export":
		lines = m.exportTab(width)
	case "Sandbox":
		lines = m.sandboxTab()
	case "Changelog":
		lines = m.changelogTab(width)
	}
	lines = strings.Split(layoutText(strings.Join(lines, "\n"), max(10, width-4)), "\n")
	room := max(5, m.height-10)
	if s.scroll > max(0, len(lines)-room) {
		s.scroll = max(0, len(lines)-room)
	}
	more := 0
	if len(lines) > s.scroll+room {
		more = len(lines) - s.scroll - room
		lines = lines[s.scroll : s.scroll+room]
	} else {
		lines = lines[s.scroll:]
	}
	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}
	if more > 0 {
		b.WriteString("  " + st.dim.Render(fmt.Sprintf("↓ %d more", more)) + "\n")
	}
	hint := "←/→ to switch · esc to close"
	if s.tabs[s.tab] == "Config" {
		hint = "enter to change Editor mode · t for Thinking · o for Output style · " + hint
	}
	if s.tabs[s.tab] == "Usage" && m.spending != nil { // here, as the list is longer than the window
		hint = spendingHint + " · " + hint
	}
	if len(s.tabs) == 1 {
		hint = "esc to close"
		if s.tabs[0] == "Goals" && m.flow != nil && m.flow.goals != nil {
			hint = goalsHint
		}
		if s.sandbox != nil {
			hint = "↑/↓ to select · enter to choose · esc to cancel"
		}
		if s.export != nil {
			hint = s.export.hint()
		}
		if s.log != nil {
			hint = s.log.hint()
		}
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}

// kv renders aligned "Label:  value" rows.
func (m *model) kv(rows [][2]string) []string {
	w := 0
	for _, r := range rows {
		w = max(w, lipgloss.Width(r[0])+1)
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r[0] == "" {
			out = append(out, r[1])
			continue
		}
		label := r[0] + ":"
		out = append(out, m.styles.bold.Render(label)+strings.Repeat(" ", w-lipgloss.Width(label)+2)+r[1])
	}
	return out
}

// kvRows is kv for the window's width: a long value goes on below its start,
// or below its label where the window leaves it too little room.
func (m *model) kvRows(rows [][2]string) []string {
	width := m.contentWidth() - 4
	label := 0
	for _, r := range rows {
		label = max(label, lipgloss.Width(r[0])+3)
	}
	var out []string
	for i, line := range m.kv(rows) {
		name, value := rows[i][0], rows[i][1]
		if width <= 0 || name == "" || lipgloss.Width(line) <= width {
			out = append(out, line)
			continue
		}
		indent, room := label, width-label
		if room < 16 {
			indent, room = 2, max(1, width-2)
			out = append(out, m.styles.bold.Render(name+":"))
		} else {
			line = m.styles.bold.Render(name+":") + strings.Repeat(" ", label-lipgloss.Width(name)-1)
		}
		for j, l := range strings.Split(ansi.Wrap(value, room, "/"), "\n") {
			if j > 0 || indent == 2 {
				line = strings.Repeat(" ", indent)
			}
			out = append(out, line+l)
		}
	}
	return out
}

func (m *model) statusTab() []string {
	o := m.opts
	cwd := projectDir(&o)
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	server := ""
	if o.Client != nil {
		server = o.Client.BaseURL()
	}
	// The conversation on screen: a session opened from the agents hub is
	// its own, so /status names it (and its directory and agent), not the
	// main conversation's.
	session, agentID, kind := m.sessionID, o.AgentID, "interactive"
	if e := m.viewedEntry(); e != nil && e.SessionID != "" {
		session, agentID = e.SessionID, e.AgentID
		if e.Directory != "" {
			cwd = e.Directory
		}
		if e.HubSession || m.opts.AgentHub {
			kind = "background job · attached"
		}
	}
	if session == "" {
		session = "(starts with the first message)"
	}
	mode := string(o.Mode)
	if mode == "" {
		mode = "autonomous"
	}
	var sources []string
	for _, p := range config.SettingsPaths() {
		if _, err := os.Stat(p); err == nil {
			sources = append(sources, settingsSourceName(p))
		}
	}
	if len(sources) == 0 {
		sources = []string{"defaults only"}
	}
	// The model the conversation on screen runs on: a viewed session keeps
	// its own /model choice, which is not the launch default.
	shownModel := o.Model
	shownProvider := m.provider
	if e := m.viewedEntry(); e != nil && e.Model != "" {
		shownModel = e.Model
		shownProvider = firstNonEmptyStr(e.Provider, shownProvider)
	}
	rows := [][2]string{
		{"Version", versionLabel(o.Version)},
		{"Session ID", session},
		{"Session kind", kind},
		{"cwd", cwd},
		{"Server", server},
		{"Control socket", m.controlSocketLabel(session)},
		{"Login", loginLabel()},
		{"Agent", agentID},
		{"Model", shownModel},
		{"Effort", m.effortFor(shownProvider, shownModel).String()},
		{"Mode", mode},
		m.styleShown,
		{"MCP servers", mcpSummary(m.mcpStatus)},
		{"Skills", fmt.Sprintf("%d · /skills", len(ownSkills(m.skillList)))},
		{"Setting sources", strings.Join(sources, ", ")},
	}
	if o.MainAgent != "" && m.viewedEntry() == nil {
		rows = append(rows, [2]string{"Runs as", "@" + o.MainAgent})
	}
	if g, remote := m.shownGoal(); g != nil {
		rows = append(rows, [2]string{"Goal", g.cond})
	} else if remote != nil {
		rows = append(rows, [2]string{"Goal", remote.Condition})
	}
	if m.info != nil {
		if m.info.notes != "" {
			rows = append(rows, [2]string{"Auto memory", m.info.notes})
		}
		for _, text := range m.info.cut {
			rows = append(rows, [2]string{"Instructions", text})
		}
	}
	return m.kvRows(rows)
}

// infoError is a tab that could not be read.
func (m *model) infoError(text string) []string {
	rows := wrapText(text, max(20, m.contentWidth()-4))
	for i := range rows {
		rows[i] = m.styles.red.Render(rows[i])
	}
	return rows
}

func settingsSourceName(p string) string {
	switch {
	case p == config.SettingsPath():
		return "User settings"
	case p == config.ManagedSettingsPath():
		return "Managed settings"
	case strings.HasSuffix(p, config.LocalSettingsFile):
		return "Project local settings"
	}
	return "Project settings"
}

func mcpSummary(st []mcp.Status) string {
	if len(st) == 0 {
		return "none · /mcp"
	}
	counts := map[string]int{}
	for _, s := range st {
		counts[string(s.State)]++
	}
	var parts []string
	if n := counts[string(mcp.StateConnected)]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d connected", n))
	}
	if n := counts[string(mcp.StateFailed)]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", n))
	}
	if n := counts[string(mcp.StateNeedsApproval)]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d need approval", n))
	}
	if n := counts[string(mcp.StateBlocked)]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d blocked", n))
	}
	if len(parts) == 0 {
		parts = append(parts, plural(len(st), "server", "servers"))
	}
	return strings.Join(parts, ", ") + " · /mcp"
}

func (m *model) configTab() []string {
	s, err := config.LoadSettings()
	if err != nil {
		return m.infoError(m.errText(err, "/config"))
	}
	onOff := func(b *bool, def bool) string {
		v := def
		if b != nil {
			v = *b
		}
		if v {
			return "on"
		}
		return "off"
	}
	orDefault := func(v, def string) string {
		if v == "" {
			return def + " (default)"
		}
		return v
	}
	num := func(n int, def string) string {
		if n == 0 {
			return def + " (default)"
		}
		return fmt.Sprint(n)
	}
	perm := ""
	if s.Permissions != nil {
		perm = s.Permissions.DefaultMode
	}
	confined, network := sandbox.Describe(s.Executor, s.Sandbox.ModeName(), s.SandboxNetworkOn())
	rows := [][2]string{
		{"Editor mode", m.editorMode()},
		{"Thinking", m.thinkingState()},
		{"Reduce motion", onOff(&m.opts.ReduceMotion, false)},
		m.styleShown,
		m.asideState("s"),
		m.asideState("r"),
		{"Provider", orDefault(s.Provider, "auto")},
		{"Model", orDefault(s.Model, "provider default")},
		{"Default permission mode", orDefault(perm, "auto")},
		{"Autonomy mode", orDefault(s.Mode, "autonomous")},
		{"Auto-compact", onOff(s.AutoCompact, true)},
		{"Auto-compact at tokens", num(s.AutoCompactTokens, "auto")},
		{"Max output tokens", num(s.MaxOutputTokens, "128000")},
		{"Prompt caching", onOff(s.PromptCaching, true)},
		{"Prompt cache TTL", orDefault(s.PromptCacheTTL, "5m")},
		{"Executor", orDefault(s.Executor, "local")},
		{"Sandbox", confined},
		{"Network", network},
		{"Transport", orDefault(s.Transport, "memory")},
		{"Daemon idle minutes", num(s.DaemonIdleMinutes, "30")},
		{"Log level", orDefault(s.LogLevel, "info")},
		{"MCP servers (user)", fmt.Sprint(len(s.MCPServers))},
		{"Skill overrides", fmt.Sprint(len(s.SkillOverrides))},
	}
	out := m.kvRows(rows)
	return append(out, "", m.styles.dim.Render("Change with: onlybash config set <key> <value>"))
}

func (m *model) usageTab(width int) []string {
	st := m.styles
	barW := min(50, max(10, width-30))
	fill := m.ctxPercent * barW / 100
	bar := st.accent.Render(strings.Repeat("█", fill)) + st.dim.Render(strings.Repeat("░", barW-fill))
	out := []string{
		st.bold.Render("Context window"),
		bar + "  " + fmt.Sprintf("%d%% used", m.ctxPercent),
		st.dim.Render("/compact frees it · /autocompact sets when it happens by itself"),
		"",
		st.bold.Render("Session"),
	}
	wall := time.Duration(0)
	if !m.launched.IsZero() {
		wall = time.Since(m.launched).Round(time.Second)
	}
	out = append(out, m.kvRows([][2]string{
		{"Estimated cost", costText(m.sessCost)},
		{"Total duration (API)", shortDuration(m.sessAPI.Round(time.Second))},
		{"Total duration (wall)", shortDuration(wall)},
		{"Turns", fmt.Sprint(m.sessTurns)},
		{"Usage", humanTokens(m.sessTokens) + " tokens"},
		{"Prompt cache", promptCacheText(m.promptIn, m.promptCacheRead, m.promptCacheWrite)},
	})...)
	if m.spending != nil {
		out = append(append(out, ""), m.spendingTab()...)
	}
	return out
}

func (m *model) statsTab() []string {
	if len(m.sessTools) == 0 {
		return []string{m.styles.dim.Render("No tool calls yet in this session.")}
	}
	names := make([]string, 0, len(m.sessTools))
	for n := range m.sessTools {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if m.sessTools[names[i]] != m.sessTools[names[j]] {
			return m.sessTools[names[i]] > m.sessTools[names[j]]
		}
		return names[i] < names[j]
	})
	rows := [][2]string{{"", m.styles.bold.Render("Tool calls this session")}}
	for _, n := range names {
		rows = append(rows, [2]string{toolDisplayName(n), fmt.Sprint(m.sessTools[n])})
	}
	return m.kvRows(rows)
}

// costText is a session's spend, or why there is none: prices come from
// settings (modelPricing) or the provider's /models list, never from code.
func costText(c float64) string {
	if c > 0 {
		return fmt.Sprintf("$%.4f", c)
	}
	return "unknown (no price for this model: set modelPricing)"
}

// sessionSocketMsg carries a session's control-socket address.
type sessionSocketMsg struct{ session, addr string }

// statusSession is the session /status describes: the one on screen.
func (m *model) statusSession() string {
	if e := m.viewedEntry(); e != nil && e.SessionID != "" {
		return e.SessionID
	}
	return m.sessionID
}

// fetchControlSocket asks the daemon for the shown session's control-socket
// address (GET /v1/sessions/{id} → control_socket).
func (m *model) fetchControlSocket() tea.Cmd {
	id, c := m.statusSession(), m.opts.Client
	if id == "" || c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		sess, err := c.GetSession(ctx, id)
		if err != nil {
			return sessionSocketMsg{session: id, addr: "not known: the server did not answer"}
		}
		if sess.ControlSocket == "" && sess.ControlSocketError != "" {
			return sessionSocketMsg{session: id, addr: "unavailable: " + sess.ControlSocketError}
		}
		return sessionSocketMsg{session: id, addr: sess.ControlSocket}
	}
}

// controlSocketLabel is the /status row: the uds: address other agents
// (onlybash msg, Codex, Claude Code) use to reach this session.
func (m *model) controlSocketLabel(session string) string {
	if session == "" || session == "(starts with the first message)" {
		return "(opens with the session)"
	}
	addr, ok := m.sockets[session]
	switch {
	case !ok:
		return "…"
	case addr == "":
		return "none (no control socket on this server)"
	}
	return addr
}

// promptCacheText is the share of prompt tokens read from the provider's
// cache, e.g. "92% read from cache · 1.2M read · 40k written" (PRD-044).
func promptCacheText(in, read, write int64) string {
	total := in + read + write
	if total <= 0 {
		return "no requests yet"
	}
	if read == 0 && write == 0 {
		return "not reported by this provider"
	}
	return fmt.Sprintf("%d%% read from cache · %s read · %s written", read*100/total, humanTokens(read), humanTokens(write))
}
