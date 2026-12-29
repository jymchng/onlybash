package tui

// The Config tab of the Settings sheet: a row for each setting that people
// change, with a search. What a row saves goes through setOne, as
// /config key=value does.

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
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

type configList []configRow

// add appends a row. Its arguments are no struct: that takes 6 KB more.
//
//go:noinline
func (l *configList) add(key, label, now, command string, values []string, here bool) {
	*l = append(*l, configRow{})
	r := &(*l)[len(*l)-1]
	r.key, r.label, r.now, r.command, r.values, r.here = key, label, now, command, values, here
	if at, ok := config.OverriddenBy(key); ok && key != "" {
		r.by, r.fixed = termtext.Printable(settingsSourceName(at)), at == config.ManagedSettingsPath()
	}
}

//go:noinline
func (l *configList) onOff(key, label string, b *bool, def, here bool) {
	now := "off"
	if b != nil && *b || b == nil && def {
		now = "on"
	}
	l.add(key, label, now, "", switchValues, here)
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
// shownOr is the value of a setting, or its default.
//
//go:noinline
func shownOr(v, def string) string {
	if v == "" || v == "0" {
		return def + " (default)"
	}
	return termtext.Printable(v)
}

func (m *model) configRows() ([]configRow, error) {
	s, err := config.LoadSettings()
	if err != nil {
		return nil, err
	}
	var rows configList
	perm := ""
	if s.Permissions != nil {
		perm = s.Permissions.DefaultMode
	}
	confined, network := sandbox.Describe(s.Executor, s.Sandbox.ModeName(), s.SandboxNetworkOn())
	themeValues := []string{"auto"}
	for i := range themes {
		themeValues = append(themeValues, themes[i].name)
	}

	rows.onOff("autoCompact", "Auto-compact", s.AutoCompact, true, false)
	rows.add("autoCompactTokens", "Auto-compact window", shownOr(strconv.Itoa(s.AutoCompactTokens), "auto"), "/autocompact", nil, false)
	rows.onOff("idleCompaction", "Idle compaction", s.IdleCompaction, true, true)
	rows.onOff("spinnerTipsEnabled", "Show tips", s.SpinnerTipsEnabled, true, true)
	rows.onOff("prefersReducedMotion", "Reduce motion", &m.opts.ReduceMotion, false, true)
	rows.add("alwaysThinkingEnabled", "Thinking mode", m.thinkingState(), "", switchValues, true)
	rows.onOff("promptSuggestionEnabled", "Prompt suggestions", &m.opts.Suggestions, false, true)
	rows.onOff("awaySummaryEnabled", "Session recap", &m.opts.Recap, true, true)
	rows.onOff("autoContinueAtUsageLimit", "Continue automatically at usage limit", s.AutoContinueAtUsageLimit, true, true)
	rows.add("askUserQuestionTimeout", "Question auto-continue timeout", shownOr(s.AskUserQuestionTimeout, "never"), "", []string{"never", "60s", "5m", "10m"}, true)
	rows.onOff("useAutoModeDuringPlan", "Use auto mode during plan", s.UseAutoModeDuringPlan, true, false)
	rows.onOff("fileSnapshots", "Rewind code (snapshots)", s.FileSnapshots, true, false)
	rows.add("permissions.defaultMode", "Default permission mode", shownOr(perm, "auto"), "", []string{"auto", "default", "acceptEdits", "plan", "dontAsk"}, false)
	modelNow := "the provider's default"
	if s.Model != "" {
		modelNow = termtext.Printable(s.Model)
	}
	rows.onOff("enableWorkflows", "Dynamic workflows", s.EnableWorkflows, true, false)
	rows.add("model", "Model", modelNow, "/model", nil, false)
	rows.add("outputStyle", "Output style", m.styleShown[1], "/output-style", nil, false)
	rows.add("theme", "Theme", shownOr(s.Theme, "dark"), "", themeValues, true)
	rows.add("interfaceLanguage", "Interface language", shownOr(s.InterfaceLanguage, "en"), "", config.InterfaceLanguages(), true)
	rows.add("editorMode", "Editor mode", m.editorMode(), "", []string{"normal", "vim"}, true)
	rows.onOff("externalEditorContext", "Show last response in external editor", s.ExternalEditorContext, false, true)
	rows.add("preferredNotifChannel", "Local notifications", shownOr(s.PreferredNotifChannel, "auto"), "", config.NotifChannels, true)
	rows.onOff("showNotificationPreviews", "Show previews in local notifications", s.ShowNotificationPreviews, true, true)
	rows.onOff("terminalProgressBarEnabled", "Terminal progress bar", s.TerminalProgressBarEnabled, true, true)
	rows.onOff("showTurnDuration", "Show turn duration", s.ShowTurnDuration, true, true)
	rows.onOff("autoScrollEnabled", "Auto-scroll", s.AutoScrollEnabled, true, true)
	rows.onOff("verbose", "Verbose output", s.Verbose, false, true)
	rows.onOff("respectGitignore", "Respect .gitignore in file picker", s.RespectGitignore, true, true)
	rows.onOff("copyOnSelect", "Copy on select", s.CopyOnSelect, true, true)
	rows.onOff("copyFullResponse", "Skip the /copy picker", s.CopyFullResponse, false, true)
	rows.onOff("promptCaching", "Prompt caching", s.PromptCaching, true, false)
	rows.add("promptCacheTTL", "Prompt cache TTL", shownOr(s.PromptCacheTTL, "5m"), "", []string{"5m", "1h"}, false)
	rows.add("maxOutputTokens", "Max output tokens", shownOr(strconv.Itoa(s.MaxOutputTokens), "128000"), "", nil, false)
	rows.add("provider", "Provider", shownOr(s.Provider, "auto"), "", nil, false)
	rows.add("mode", "Autonomy mode", shownOr(s.Mode, "autonomous"), "", nil, false)
	rows.add("executor", "Executor", shownOr(s.Executor, "local"), "", nil, false)
	rows.add("", "Sandbox", confined, "/sandbox", nil, false)
	rows.add("", "Network", network, "/sandbox", nil, false)
	rows.add("transport", "Transport", shownOr(s.Transport, "memory"), "", nil, false)
	rows.add("daemonIdleMinutes", "Daemon idle minutes", shownOr(strconv.Itoa(s.DaemonIdleMinutes), "30"), "", nil, false)
	rows.add("logLevel", "Log level", shownOr(s.LogLevel, "info"), "", []string{"debug", "info", "warn", "error"}, false)
	rows.add("", "MCP servers (user)", strconv.Itoa(len(s.MCPServers)), "/mcp", nil, false)
	rows.add("", "Skill overrides", strconv.Itoa(len(s.SkillOverrides)), "/skills", nil, false)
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
	case r.key == "alwaysThinkingEnabled" && !m.thinkingStops():
		v.note = i18n.Look(noThinkingSwitch)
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
		codeOff.Store(syntaxOff(&m.opts))
		useLanguage(&m.opts)
		m.setProseWidth()
		if s.ViewMode == "" && !m.opts.Verbose && m.opts.ScreenReader == "" {
			m.expandTools = s.Verbose != nil && *s.Verbose
		}
		m.followMotion()
		m.startExtras()
		m.progressBar = progressTerminal(os.Getenv) && !turnedOff(s.TerminalProgressBarEnabled)
	}
	return tea.Batch(m.refreshStatusLine(), m.askBackground(), m.followTheme(), m.readAsides())
}

// envCounts names the variable that counts more than a setting, if it is set.
func envCounts(key string) string {
	name := map[string]string{"promptSuggestionEnabled": envvar.PromptSuggestion, "awaySummaryEnabled": envvar.AwaySummary, "alwaysThinkingEnabled": envvar.MaxThinkingTokens}[key]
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
		out = append(out, st.hit(hitMove, 0, false)+st.dim.Render(fmt.Sprintf("  ↑ %d more", from)))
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
		hit := st.hit(hitEnter, i, i == v.sel)
		mark = hit + mark
		if width+4 < configNarrow {
			out = append(out, mark+label, hit+ansi.Truncate("    "+now, width, "…"))
		} else {
			out = append(out, ansi.Truncate(mark+label+pad+"  "+now, width, "…"))
		}
	}
	if to < len(shown) {
		out = append(out, st.hit(hitMove, len(shown)-1, false)+st.dim.Render(fmt.Sprintf("  ↓ %d more", len(shown)-to)))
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
