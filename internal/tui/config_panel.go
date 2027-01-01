package tui

// The Config tab of the Settings sheet: a row for each setting that people
// change, with a search. What a row saves goes through setOne, as
// /config key=value does.

import (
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
		return def + i18n.T(" (default)")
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

	rows.onOff("autoCompact", i18n.Mark("Auto-compact"), s.AutoCompact, true, false)
	rows.add("autoCompactTokens", i18n.Mark("Auto-compact window"), shownOr(strconv.Itoa(s.AutoCompactTokens), "auto"), "/autocompact", nil, false)
	rows.onOff("idleCompaction", i18n.Mark("Idle compaction"), s.IdleCompaction, true, true)
	rows.onOff("spinnerTipsEnabled", i18n.Mark("Show tips"), s.SpinnerTipsEnabled, true, true)
	rows.onOff("prefersReducedMotion", i18n.Mark("Reduce motion"), &m.opts.ReduceMotion, false, true)
	rows.add("alwaysThinkingEnabled", i18n.Mark("Thinking mode"), m.thinkingState(), "", switchValues, true)
	rows.onOff("promptSuggestionEnabled", i18n.Mark("Prompt suggestions"), &m.opts.Suggestions, false, true)
	rows.onOff("awaySummaryEnabled", i18n.Mark("Session recap"), &m.opts.Recap, true, true)
	rows.onOff("autoContinueAtUsageLimit", i18n.Mark("Continue automatically at usage limit"), s.AutoContinueAtUsageLimit, true, true)
	rows.add("askUserQuestionTimeout", i18n.Mark("Question auto-continue timeout"), shownOr(s.AskUserQuestionTimeout, "never"), "", []string{"never", "60s", "5m", "10m"}, true)
	rows.onOff("useAutoModeDuringPlan", i18n.Mark("Use auto mode during plan"), s.UseAutoModeDuringPlan, true, false)
	rows.onOff("fileSnapshots", i18n.Mark("Rewind code (snapshots)"), s.FileSnapshots, true, false)
	rows.add("permissions.defaultMode", i18n.Mark("Default permission mode"), shownOr(perm, "auto"), "", []string{"auto", "default", "acceptEdits", "plan", "dontAsk"}, false)
	modelNow := i18n.T("the provider's default")
	if s.Model != "" {
		modelNow = termtext.Printable(s.Model)
	}
	rows.onOff("enableWorkflows", i18n.Mark("Dynamic workflows"), s.EnableWorkflows, true, false)
	rows.add("model", i18n.Mark("Model"), modelNow, "/model", nil, false)
	rows.add("outputStyle", i18n.Mark("Output style"), m.styleShown[1], "/output-style", nil, false)
	rows.add("theme", i18n.Mark("Theme"), shownOr(s.Theme, "dark"), "", themeValues, true)
	rows.add("interfaceLanguage", i18n.Mark("Interface language"), shownOr(s.InterfaceLanguage, "en"), "", config.InterfaceLanguages(), true)
	rows.add("editorMode", i18n.Mark("Editor mode"), m.editorMode(), "", []string{"normal", "vim"}, true)
	rows.onOff("externalEditorContext", i18n.Mark("Show last response in external editor"), s.ExternalEditorContext, false, true)
	rows.add("preferredNotifChannel", i18n.Mark("Local notifications"), shownOr(s.PreferredNotifChannel, "auto"), "", config.NotifChannels, true)
	rows.onOff("showNotificationPreviews", i18n.Mark("Show previews in local notifications"), s.ShowNotificationPreviews, true, true)
	rows.onOff("terminalProgressBarEnabled", i18n.Mark("Terminal progress bar"), s.TerminalProgressBarEnabled, true, true)
	rows.onOff("showTurnDuration", i18n.Mark("Show turn duration"), s.ShowTurnDuration, true, true)
	rows.onOff("autoScrollEnabled", i18n.Mark("Auto-scroll"), s.AutoScrollEnabled, true, true)
	rows.onOff("verbose", i18n.Mark("Verbose output"), s.Verbose, false, true)
	rows.onOff("respectGitignore", i18n.Mark("Respect .gitignore in file picker"), s.RespectGitignore, true, true)
	rows.onOff("copyOnSelect", i18n.Mark("Copy on select"), s.CopyOnSelect, true, true)
	rows.onOff("copyFullResponse", i18n.Mark("Skip the /copy picker"), s.CopyFullResponse, false, true)
	rows.onOff("promptCaching", i18n.Mark("Prompt caching"), s.PromptCaching, true, false)
	rows.add("promptCacheTTL", i18n.Mark("Prompt cache TTL"), shownOr(s.PromptCacheTTL, "5m"), "", []string{"5m", "1h"}, false)
	rows.add("maxOutputTokens", i18n.Mark("Max output tokens"), shownOr(strconv.Itoa(s.MaxOutputTokens), "128000"), "", nil, false)
	rows.add("provider", i18n.Mark("Provider"), shownOr(s.Provider, "auto"), "", nil, false)
	rows.add("mode", i18n.Mark("Autonomy mode"), shownOr(s.Mode, "autonomous"), "", nil, false)
	rows.add("executor", i18n.Mark("Executor"), shownOr(s.Executor, "local"), "", nil, false)
	rows.add("", i18n.Mark("Sandbox"), confined, "/sandbox", nil, false)
	rows.add("", i18n.Mark("Network"), network, "/sandbox", nil, false)
	rows.add("transport", i18n.Mark("Transport"), shownOr(s.Transport, "memory"), "", nil, false)
	rows.add("daemonIdleMinutes", i18n.Mark("Daemon idle minutes"), shownOr(strconv.Itoa(s.DaemonIdleMinutes), "60"), "", nil, false)
	rows.add("logLevel", i18n.Mark("Log level"), shownOr(s.LogLevel, "info"), "", []string{"debug", "info", "warn", "error"}, false)
	rows.add("", i18n.Mark("MCP servers (user)"), strconv.Itoa(len(s.MCPServers)), "/mcp", nil, false)
	rows.add("", i18n.Mark("Skill overrides"), strconv.Itoa(len(s.SkillOverrides)), "/skills", nil, false)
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
		if i18n.Current() != "en" {
			words += " " + r.label // the documentation says it in English
		}
		switch label := strings.ToLower(i18n.Look(r.label)); {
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
			v.query += typedLine(msg.Runes)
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
		v.note = i18n.F("%s is set by your organization (%s).", i18n.Look(r.label), r.by)
		return nil
	case m.opts.RemoteServer && !r.here && r.command != "/model":
		v.note = i18n.T("This session's server has settings of its own: change them there.")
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
			v.note = i18n.F("Change it with /config %s=…; your prompt has a text now.", r.key)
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
			text = i18n.F("%s is not saved. ", i18n.Look(r.label)) + m.errText(err, "/config")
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
		out = append(out, st.dim.Render(i18n.T("Search: "))+termtext.Printable(v.query)+"▏", "")
	}
	if len(shown) == 0 {
		out = append(out, st.dim.Render(i18n.T("No setting has that name. /config --help lists all keys.")))
	}
	wide := 0
	for i := range v.rows {
		wide = max(wide, lipgloss.Width(i18n.Look(v.rows[i].label)))
	}
	from, to := window(v.sel, len(shown), m.configRoom())
	if from > 0 {
		out = append(out, st.hit(hitMove, 0, false)+st.dim.Render(i18n.F("  ↑ %d more", from)))
	}
	for i := from; i < to; i++ {
		r := shown[i]
		mark, label, now := "  ", i18n.Look(r.label)+":", r.now
		if len(r.values) > 2 {
			now = "‹ " + now + " ›"
		}
		switch {
		case r.fixed:
			now += st.dim.Render(i18n.T(" · set by your organization"))
		case r.by != "":
			now += st.dim.Render(i18n.F(" · %s counts more", r.by))
		case envCounts(r.key) != "":
			now += st.dim.Render(i18n.F(" · %s counts more", envCounts(r.key)))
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
		out = append(out, st.hit(hitMove, len(shown)-1, false)+st.dim.Render(i18n.F("  ↓ %d more", len(shown)-to)))
	}
	if v.note != "" {
		out = append(out, "", st.dim.Render(v.note))
	}
	return out
}

// configHint names the keys for the selected row.
func (v *configView) hint() string {
	if v == nil {
		return i18n.T("tab to switch · esc to close")
	}
	do := i18n.T("enter to change")
	if r := v.row(); r != nil && len(r.values) > 2 {
		do = i18n.T("enter or ←/→ to change")
	} else if r != nil && len(r.values) == 0 {
		do = i18n.T("enter to choose")
	}
	if v.searching {
		return do + i18n.T(" · esc to end the search")
	}
	return do + i18n.T(" · type to search · tab to switch · esc to close")
}
