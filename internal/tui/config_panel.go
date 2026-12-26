package tui

// The Config tab of the Settings sheet: a row for each setting that people
// change, with a search. What a row saves goes through setOne, as
// /config key=value does.

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

type configRow struct {
	key, label string
	now        string
	values     []string // what Enter goes through
	command    string   // or the command that chooses
	by         string   // what counts more than the user's own file
	fixed      bool     // it is the organization's
	here       bool     // this window's, also when the server is another one
}

type configView struct {
	_         [0]func()
	rows      []configRow
	sel       int // in shown
	query     string
	searching bool
	note      string // what the last change did
}

var switchValues = []string{"on", "off"}

// configRows reads the settings for the rows.
func (m *model) configRows() ([]configRow, error) {
	s, err := config.LoadSettings()
	if err != nil {
		return nil, err
	}
	var rows []configRow
	add := func(r configRow) {
		if r.key != "" {
			if at, ok := config.OverriddenBy(r.key); ok {
				r.by, r.fixed = termtext.Printable(settingsSourceName(at)), at == config.ManagedSettingsPath()
			}
		}
		rows = append(rows, r)
	}
	onOff := func(key, label string, b *bool, def, here bool) {
		now := "off"
		if b != nil && *b || b == nil && def {
			now = "on"
		}
		add(configRow{key: key, label: label, now: now, values: switchValues, here: here})
	}
	or := func(v, def string) string {
		if v == "" || v == "0" {
			return def + " (default)"
		}
		return termtext.Printable(v)
	}
	perm := ""
	if s.Permissions != nil {
		perm = s.Permissions.DefaultMode
	}
	yes, no := true, false
	is := func(on bool) *bool {
		if on {
			return &yes
		}
		return &no
	}
	confined, network := sandbox.Describe(s.Executor, s.Sandbox.ModeName(), s.SandboxNetworkOn())
	themeValues := []string{"auto"}
	for i := range themes {
		themeValues = append(themeValues, themes[i].name)
	}

	onOff("autoCompact", "Auto-compact", s.AutoCompact, true, false)
	add(configRow{key: "autoCompactTokens", label: "Auto-compact window", now: or(fmt.Sprint(s.AutoCompactTokens), "auto"), command: "/autocompact"})
	onOff("spinnerTipsEnabled", "Show tips", s.SpinnerTipsEnabled, true, true)
	onOff("prefersReducedMotion", "Reduce motion", is(m.opts.ReduceMotion), false, true)
	add(configRow{label: "Thinking", now: m.thinkingState(), values: switchValues, here: true})
	onOff("promptSuggestionEnabled", "Prompt suggestions", is(m.opts.Suggestions), false, true)
	onOff("awaySummaryEnabled", "Session recap", is(m.opts.Recap), true, true)
	onOff("autoContinueAtUsageLimit", "Continue automatically at usage limit", s.AutoContinueAtUsageLimit, true, true)
	onOff("fileSnapshots", "Rewind code (snapshots)", s.FileSnapshots, true, false)
	add(configRow{key: "permissions.defaultMode", label: "Default permission mode", now: or(perm, "auto"), values: []string{"auto", "default", "acceptEdits", "plan", "dontAsk"}})
	modelNow := "the provider's default"
	if s.Model != "" {
		modelNow = termtext.Printable(s.Model)
	}
	add(configRow{key: "model", label: "Model", now: modelNow, command: "/model"})
	add(configRow{key: "outputStyle", label: "Output style", now: m.styleShown[1], command: "/output-style"})
	add(configRow{key: "theme", label: "Theme", now: or(s.Theme, "dark"), values: themeValues, here: true})
	add(configRow{key: "editorMode", label: "Editor mode", now: m.editorMode(), values: []string{"normal", "vim"}, here: true})
	add(configRow{key: "preferredNotifChannel", label: "Local notifications", now: or(s.PreferredNotifChannel, "auto"), values: config.NotifChannels, here: true})
	onOff("terminalProgressBarEnabled", "Terminal progress bar", s.TerminalProgressBarEnabled, true, true)
	onOff("showTurnDuration", "Show turn duration", s.ShowTurnDuration, true, true)
	onOff("respectGitignore", "Respect .gitignore in file picker", s.RespectGitignore, true, true)
	onOff("copyFullResponse", "Skip the /copy picker", s.CopyFullResponse, false, true)
	onOff("promptCaching", "Prompt caching", s.PromptCaching, true, false)
	add(configRow{key: "promptCacheTTL", label: "Prompt cache TTL", now: or(s.PromptCacheTTL, "5m"), values: []string{"5m", "1h"}})
	add(configRow{key: "maxOutputTokens", label: "Max output tokens", now: or(fmt.Sprint(s.MaxOutputTokens), "128000")})
	add(configRow{key: "provider", label: "Provider", now: or(s.Provider, "auto")})
	add(configRow{key: "mode", label: "Autonomy mode", now: or(s.Mode, "autonomous")})
	add(configRow{key: "executor", label: "Executor", now: or(s.Executor, "local")})
	add(configRow{label: "Sandbox", now: confined, command: "/sandbox"})
	add(configRow{label: "Network", now: network, command: "/sandbox"})
	add(configRow{key: "transport", label: "Transport", now: or(s.Transport, "memory")})
	add(configRow{key: "daemonIdleMinutes", label: "Daemon idle minutes", now: or(fmt.Sprint(s.DaemonIdleMinutes), "30")})
	add(configRow{key: "logLevel", label: "Log level", now: or(s.LogLevel, "info"), values: []string{"debug", "info", "warn", "error"}})
	add(configRow{label: "MCP servers (user)", now: fmt.Sprint(len(s.MCPServers)), command: "/mcp"})
	add(configRow{label: "Skill overrides", now: fmt.Sprint(len(s.SkillOverrides)), command: "/skills"})
	return rows, nil
}

// shown are the rows that the search finds: first the names that start with it.
func (v *configView) shown() []*configRow {
	q := strings.ToLower(strings.TrimSpace(v.query))
	var first, rest []*configRow
	for i := range v.rows {
		r := &v.rows[i]
		words := r.key + " " + r.command + " " + strings.Join(r.values, " ")
		if r.key == "model" {
			words += " effort"
		}
		switch label := strings.ToLower(r.label); {
		case strings.HasPrefix(label, q):
			first = append(first, r)
		case strings.Contains(label+" "+strings.ToLower(words), q):
			rest = append(rest, r)
		}
	}
	return append(first, rest...)
}

func (v *configView) row() *configRow {
	shown := v.shown()
	if len(shown) == 0 {
		return nil
	}
	v.sel = max(0, min(v.sel, len(shown)-1))
	return shown[v.sel]
}

// handleConfigKey is a key on the Config tab; false leaves it to the sheet.
func (m *model) handleConfigKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	v := m.info.config
	if v == nil {
		return nil, false // the settings could not be read
	}
	r, key := v.row(), msg.String()
	page := m.configRoom() - 1
	typed := (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt
	switch {
	case typed && (v.searching || key != " " && key != "q"):
		if v.searching || key != "/" {
			v.query += string(msg.Runes)
		}
		v.searching, v.sel = true, 0
	case key == "backspace" && v.searching:
		_, n := utf8.DecodeLastRuneInString(v.query)
		v.query, v.sel = v.query[:len(v.query)-n], 0
	case key == "esc" && v.searching:
		v.searching, v.query, v.sel = false, "", 0
	case key == "up":
		v.sel--
	case key == "down":
		v.sel++
	case key == "pgup":
		v.sel -= page
	case key == "pgdown":
		v.sel += page
	case key == "home":
		v.sel = 0
	case key == "end":
		v.sel = len(v.rows)
	case r != nil && (key == "enter" || key == " "):
		return m.changeConfig(r, 1), true
	case r != nil && len(r.values) > 2 && (key == "left" || key == "right"):
		step := 1
		if key == "left" {
			step = -1
		}
		return m.changeConfig(r, step), true
	default:
		return nil, false
	}
	v.row() // keeps the selection in the list
	return nil, true
}

// changeConfig gives a row its next value, or opens what chooses it.
func (m *model) changeConfig(r *configRow, step int) tea.Cmd {
	v := m.info.config
	switch {
	case r.fixed:
		v.note = r.label + " is set by your organization (" + r.by + ")."
		return nil
	case m.opts.RemoteServer && !r.here && r.command != "/model":
		v.note = "This session's server has settings of its own: change them there."
		return nil
	case r.command == "/output-style": // the list, and the command to choose with
		m.info = nil
		m.outputStyleCommand("")
		m.input.SetValue("/output-style ")
		m.input.CursorEnd()
		return nil
	case r.command != "":
		m.info = nil
		return m.execCommandArgs(r.command, "")
	case r.label == "Thinking":
		m.toggleThinking()
		v.note = m.toast
	case len(r.values) == 0:
		if m.hasDraft() {
			v.note = "Change it with /config " + r.key + "=…; your prompt has a text now."
			return nil
		}
		m.info = nil
		m.input.SetValue("/config " + r.key + "=")
		m.input.CursorEnd()
		return nil
	default:
		now, _, _ := strings.Cut(r.now, " (")
		at := slices.Index(r.values, now)
		if at < 0 && step < 0 {
			at = 0
		}
		next := r.values[(at+step+len(r.values))%len(r.values)]
		if len(r.values) == 2 && r.values[0] == "on" {
			next = map[string]string{"on": "true", "off": "false"}[next]
		}
		text, err := m.setOne(configPair{r.key, next})
		if err != nil {
			text = r.label + " is not saved. " + m.errText(err, "/config")
		}
		v.note = text
	}
	cmd := m.configChanged()
	if rows, err := m.configRows(); err == nil {
		v.rows = rows
	}
	return cmd
}

// configChanged has this window take over what /config saved.
func (m *model) configChanged() tea.Cmd {
	if s, err := config.LoadSettings(); err == nil {
		m.opts.Screen = s
		m.opts.ReduceMotion = s.PrefersReducedMotion != nil && *s.PrefersReducedMotion
		m.progressBar = progressTerminal(os.Getenv) && !turnedOff(s.TerminalProgressBarEnabled)
	}
	return tea.Batch(m.refreshStatusLine(), m.askBackground(), m.followTheme(), m.readAsides())
}

// envCounts names the variable that counts more than a setting, if it is set.
func envCounts(key string) string {
	name := map[string]string{"promptSuggestionEnabled": envvar.PromptSuggestion, "awaySummaryEnabled": envvar.AwaySummary}[key]
	if name == "" || !envvar.Set(name) {
		return ""
	}
	return name
}

// configRoom is how many rows fit.
func (m *model) configRoom() int {
	room := max(3, m.height-15)
	if m.contentWidth() < configNarrow {
		room = max(2, room/2)
	}
	return room
}

// configNarrow is the width below which a value goes under its name.
const configNarrow = 70

func (m *model) configTab(width int) []string {
	v, st := m.info.config, m.styles
	if v == nil {
		rows, err := m.configRows()
		if err != nil {
			return m.infoError(m.errText(err, "/config"))
		}
		v = &configView{rows: rows}
		m.info.config = v
	}
	shown := v.shown()
	v.row()
	var out []string
	if v.searching {
		out = append(out, st.dim.Render("Search: ")+termtext.Printable(v.query)+"▏", "")
	}
	if len(shown) == 0 {
		out = append(out, st.dim.Render("No setting has that name. /config --help lists all keys."))
	}
	wide := 0
	for i := range v.rows {
		wide = max(wide, lipgloss.Width(v.rows[i].label))
	}
	from, to := window(v.sel, len(shown), m.configRoom())
	if from > 0 {
		out = append(out, st.dim.Render(fmt.Sprintf("  ↑ %d more", from)))
	}
	for i := from; i < to; i++ {
		r := shown[i]
		mark, label, now := "  ", r.label+":", r.now
		if len(r.values) > 2 {
			now = "‹ " + now + " ›"
		}
		switch {
		case r.fixed:
			now += st.dim.Render(" · set by your organization")
		case r.by != "":
			now += st.dim.Render(" · " + r.by + " counts more")
		case envCounts(r.key) != "":
			now += st.dim.Render(" · " + envCounts(r.key) + " counts more")
		}
		pad := strings.Repeat(" ", max(0, wide+1-lipgloss.Width(label)))
		if i == v.sel {
			mark, label = st.cyan.Render("❯")+" ", st.cyan.Render(label)
		}
		if width+4 < configNarrow {
			out = append(out, mark+label, ansi.Truncate("    "+now, width, "…"))
		} else {
			out = append(out, ansi.Truncate(mark+label+pad+"  "+now, width, "…"))
		}
	}
	if to < len(shown) {
		out = append(out, st.dim.Render(fmt.Sprintf("  ↓ %d more", len(shown)-to)))
	}
	if v.note != "" {
		out = append(out, "", st.dim.Render(v.note))
	}
	return out
}

// configHint names the keys for the selected row.
func (v *configView) hint() string {
	if v == nil {
		return "tab to switch · esc to close"
	}
	do := "enter to change"
	if r := v.row(); r != nil && len(r.values) > 2 {
		do = "enter or ←/→ to change"
	} else if r != nil && len(r.values) == 0 {
		do = "enter to choose"
	}
	if v.searching {
		return do + " · esc to end the search"
	}
	return do + " · type to search · tab to switch · esc to close"
}
