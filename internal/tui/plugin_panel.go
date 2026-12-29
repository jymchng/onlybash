package tui

// The /plugin panel (PRD-069), in the prompt box's place like /skills: its
// tabs (plugin_tabs.go), and the review a person reads before a plugin is
// installed or updated. Everything is done on this machine's files; the
// daemon reads them at the start of the next run.

import (
	"context"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/startedby"
)

type pluginSheet struct {
	list    []config.PluginStatus
	markets map[string]string
	cursor  int
	note    string // the last outcome
	failed  bool
	partial bool // a file of the list could not be read: ctrl+r reads again
	unread  bool // the list could not be read, so it is not known to be empty

	// busy says what is being fetched; cancel stops it.
	busy   string
	cancel context.CancelFunc

	// staged is the plugin under review, with what it needs.
	staged  *plugins.Bundle
	scope   string
	offset  int
	seenEnd bool // the last line of the review was on screen

	// The tabs (plugin_tabs.go).
	shops   []config.PluginMarket
	tab     int
	query   string
	page    string // the plugin or marketplace whose details are open
	ask     string // what the details page asks back: "remove", "uninstall"
	menu    int    // the line of the details page or of the review
	showOff bool   // the disabled plugins are unfolded
	adding  bool   // text is the source of a new marketplace
	text    []rune

	// costs are the skills on the Stats tab (skill_doctor.go), nil until read;
	// summary is what stands above them.
	costs   []skills.Cost
	from    []string // where each comes from
	summary string

	// form asks for option values (plugin_form.go).
	form *pluginForm
}

// pluginStagedMsg carries a fetched plugin to review.
type pluginStagedMsg struct {
	sheet  *pluginSheet
	staged *plugins.Bundle
	scope  string
	err    error
}

// pluginDoneMsg carries the list after an action ("" note: just the list).
type pluginDoneMsg struct {
	sheet   *pluginSheet
	list    []config.PluginStatus
	markets map[string]string
	shops   []config.PluginMarket
	note    string
	err     error
	listErr error // why the list could not be read
}

var pluginHelp = i18n.Mark("Usage: /plugin [install SOURCE | configure NAME | enable NAME | disable NAME | update NAME | uninstall NAME | marketplace add SOURCE | marketplace update NAME | marketplace remove NAME]")

// pluginCommand runs /plugin [action NAME].
func (m *model) pluginCommand(args string) tea.Cmd {
	f := strings.Fields(args)
	markets := len(f) > 0 && (f[0] == "marketplace" || f[0] == "market")
	tab := tabInstalled
	switch {
	case markets:
		tab, f = tabMarkets, f[1:]
		if len(f) == 1 && f[0] == "list" {
			f = nil
		}
	case len(f) == 0 || len(f) == 1 && f[0] == "install":
		tab, f = tabDiscover, nil
	case len(f) == 1 && f[0] == "stats":
		tab, f = tabStats, nil
	case len(f) == 1 && (f[0] == "list" || f[0] == "manage"):
		f = nil
	case f[0] == "install":
		tab = tabDiscover
	}
	if len(f) != 0 && len(f) != 2 {
		m.sessionReply("/plugin "+args, i18n.Look(pluginHelp), true)
		return nil
	}
	s := &pluginSheet{tab: tab}
	m.pluginPanel = s
	m.menuOpen, m.mentionOpen = false, false
	if len(f) == 0 {
		s.busy = i18n.T("Reading…")
		return m.pluginAction(s, func(context.Context) (string, error) { return "", nil })
	}
	if markets {
		switch f[0] {
		case "add":
			return m.pluginMarketAdd(s, f[1])
		case "update":
			return m.pluginMarketUpdate(s, f[1])
		case "remove", "rm":
			return m.pluginMarketRemove(s, f[1])
		}
		m.pluginPanel = nil
		m.sessionReply("/plugin "+args, i18n.Look(pluginHelp), true)
		return nil
	}
	switch name := f[1]; f[0] {
	case "install":
		return m.pluginStage(s, name, config.PluginScopeUser, false)
	case "update":
		return m.pluginStage(s, name, "", true)
	case "configure":
		return m.pluginConfigure(s, name)
	case "enable", "disable":
		return m.pluginSwitch(s, name, f[0] == "enable")
	case "uninstall":
		dir := projectDir(&m.opts)
		s.busy = i18n.T("Uninstalling…")
		return m.pluginAction(s, func(ctx context.Context) (string, error) {
			id, err := config.ResolvePluginID(name)
			if err != nil {
				return "", err
			}
			_, err = config.UninstallPlugin(ctx, dir, config.PluginScope(dir, id), id, false)
			return i18n.F("Uninstalled %s", id), err
		})
	}
	m.pluginPanel = nil
	m.sessionReply("/plugin "+args, i18n.Look(pluginHelp), true)
	return nil
}

// pluginAction runs work off the UI loop, then reads the list again.
func (m *model) pluginAction(s *pluginSheet, work func(context.Context) (string, error)) tea.Cmd {
	dir := projectDir(&m.opts)
	return func() tea.Msg {
		note, err := work(context.Background())
		list, markets, lerr := config.PluginList(dir)
		shops, serr := config.PluginMarkets()
		if lerr == nil {
			lerr = serr
		}
		return pluginDoneMsg{sheet: s, list: list, markets: markets, shops: shops, note: note, err: err, listErr: lerr}
	}
}

func (m *model) pluginSwitch(s *pluginSheet, name string, on bool) tea.Cmd {
	dir := projectDir(&m.opts)
	s.busy = i18n.T("Saving…")
	return m.pluginAction(s, func(ctx context.Context) (string, error) {
		id, err := config.ResolvePluginID(name)
		if err != nil {
			return "", err
		}
		said := i18n.F("Disabled %s", id)
		if on {
			said = i18n.F("Enabled %s", id)
		}
		return said, config.SetPluginEnabled(ctx, dir, config.PluginScope(dir, id), id, on)
	})
}

// pluginStage fetches a plugin for review.
func (m *model) pluginStage(s *pluginSheet, name, scope string, update bool) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	s.busy, s.cancel = i18n.F("Fetching %s…", plugins.Clean(name)), cancel
	dir := projectDir(&m.opts)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	return func() tea.Msg {
		defer cancel()
		store := config.PluginStore()
		if !update {
			id, err := config.ResolvePluginOffer(name)
			if err != nil {
				return pluginStagedMsg{sheet: s, err: err}
			}
			g, err := config.PreparePlugins(ctx, id, dir)
			return pluginStagedMsg{sheet: s, staged: g, scope: scope, err: err}
		}
		id, err := config.ResolvePluginID(name)
		if err != nil {
			return pluginStagedMsg{sheet: s, err: err}
		}
		g, err := store.PrepareUpdate(ctx, id)
		if err != nil {
			return pluginStagedMsg{sheet: s, err: err}
		}
		return pluginStagedMsg{sheet: s, staged: &plugins.Bundle{Plugins: []*plugins.Staged{g}}}
	}
}

// applyPluginStaged opens the review, unless the panel was closed meanwhile.
func (m *model) applyPluginStaged(msg pluginStagedMsg) tea.Cmd {
	s := m.pluginPanel
	if s != msg.sheet {
		if msg.staged != nil {
			msg.staged.Discard()
		}
		return nil
	}
	s.busy, s.cancel = "", nil
	switch {
	case msg.err != nil:
		s.busy = i18n.T("Reading…")
		return m.pluginAction(s, func(context.Context) (string, error) { return "", msg.err })
	case msg.scope == "" && msg.staged.Plugins[0].Unchanged:
		note := i18n.F("%s is up to date", msg.staged.Names())
		msg.staged.Discard()
		s.busy = i18n.T("Reading…")
		return m.pluginAction(s, func(context.Context) (string, error) { return note, nil })
	}
	s.staged, s.scope, s.offset, s.seenEnd, s.menu = msg.staged, msg.scope, 0, false, 0
	if _, scopes := m.pluginInstallChoices(s); msg.scope == config.PluginScopeProject && len(scopes) > 2 {
		s.menu = 1
	}
	return nil
}

func (m *model) applyPluginDone(msg pluginDoneMsg) tea.Cmd {
	if s := m.pluginPanel; s == msg.sheet && s != nil {
		s.busy, s.cancel, s.unread = "", nil, msg.listErr != nil && len(msg.list) == 0
		if msg.listErr == nil || len(msg.list) > 0 {
			s.list, s.markets, s.shops = msg.list, msg.markets, msg.shops
		}
		s.note, s.failed, s.partial = msg.note, msg.err != nil, msg.listErr != nil
		if msg.err != nil {
			s.note = m.errText(msg.err, "")
		}
		if msg.listErr != nil {
			s.note = strings.TrimSpace(s.note + "\n" + i18n.T("Could not read every plugin setting. ") + m.errText(msg.listErr, ""))
			s.failed = true
		}
	}
	m.pluginsSeen = nil        // read again by /reload-plugins
	return m.loadSkills(false) // the slash menu follows the plugins
}

func (m *model) handlePluginKey(msg tea.KeyMsg) tea.Cmd {
	s, key := m.pluginPanel, msg.String()
	leave := key == "esc" || key == "ctrl+c"
	if s.busy != "" {
		if leave {
			if s.cancel != nil {
				s.cancel()
			}
			m.pluginPanel = nil
		}
		return nil
	}
	if s.form != nil {
		return m.pluginFormKey(msg)
	}
	if s.staged != nil {
		lines, _ := s.review(m.contentWidth())
		rows := m.reviewRows()
		last := max(0, len(lines)-rows)
		_, scopes := m.pluginInstallChoices(s)
		read := s.seenEnd || s.offset >= last // what it runs has all been on screen
		switch key {
		case "up", "k":
			if read && s.menu > 0 {
				s.menu--
			} else {
				s.offset = max(0, s.offset-1)
			}
		case "down", "j":
			if s.offset >= last {
				s.menu = min(len(scopes)-1, s.menu+1)
			} else {
				s.offset++
			}
		case "pgup":
			s.offset = max(0, s.offset-rows)
		case "pgdown", " ":
			s.offset = min(last, s.offset+rows)
		case "y", "enter":
			if !read {
				return nil
			}
			if scopes[s.menu] == "back" {
				leave = key == "enter"
				break
			}
			return m.pluginApprove(s, scopes[s.menu])
		}
		s.seenEnd = s.seenEnd || s.offset >= last
		if leave || key == "n" {
			g := s.staged
			s.staged, s.busy = nil, i18n.T("Reading…")
			return m.pluginAction(s, func(context.Context) (string, error) {
				g.Discard()
				return i18n.T("Nothing was installed"), nil
			})
		}
		return nil
	}
	return m.pluginTabKey(s, msg)
}

// pluginApprove installs or updates what was just read.
func (m *model) pluginApprove(s *pluginSheet, scope string) tea.Cmd {
	g, dir := s.staged, projectDir(&m.opts)
	s.staged = nil
	return m.askPluginOptions(s, g, func(values map[string]map[string]any) tea.Cmd {
		s.goTab(tabInstalled)
		s.busy = i18n.T("Installing…")
		return m.pluginAction(s, func(ctx context.Context) (string, error) {
			if startedby.Agent() {
				g.Discard()
				return "", startedby.Refusal()
			}
			if scope == "" {
				one := g.Plugins[0]
				if err := config.UpdatePlugin(ctx, one); err != nil {
					return "", err
				}
				return "✔ " + i18n.F("Updated %s. It counts from your next message.", one.ID), config.SetPluginOptions(ctx, one.ID, one.Plugin.Options, values[one.ID])
			}
			return "✔ " + i18n.F("Installed %s. It is active from your next message.", g.Names()), config.InstallPlugins(ctx, g, scope, dir, values)
		})
	})
}

// reviewRows leaves room for the choices below the review.
func (m *model) reviewRows() int { return max(5, m.pluginRows()-6) }

func (m *model) pluginRows() int { return max(5, m.height-10) }

func (s *pluginSheet) review(width int) ([]string, tongue) {
	var out []string
	text, in := inFull(pluginPageChrome, s.staged.TextIn)
	for _, l := range text {
		if l == "" {
			out = append(out, "")
			continue
		}
		out = append(out, hardWrap(l, max(20, width-4))...)
	}
	return out, in
}

// hardWrap breaks a line at width cells wherever that falls, so every
// character of a long command is on screen exactly as written.
func hardWrap(s string, width int) []string {
	indent := s[:len(s)-len(strings.TrimLeft(s, " "))]
	var out []string
	line, w := "", 0
	for _, r := range s {
		n := lipgloss.Width(string(r))
		if w+n > width {
			out = append(out, line)
			line, w = indent, len(indent)
		}
		line, w = line+string(r), w+n
	}
	return append(out, line)
}

func (m *model) renderPluginSheet(width int) string {
	s, st := m.pluginPanel, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	hint := ""
	switch {
	case s.busy != "":
		m.renderPluginTabBar(&b, s, width)
		b.WriteString("  " + st.dim.Render(s.busy) + "\n")
		hint = i18n.T("esc to cancel")
	case s.form != nil:
		s.form.render(&b, st, width)
		hint = i18n.T("enter to save and go on · esc to stop")
	case s.staged != nil:
		lines, in := s.review(m.contentWidth())
		title := "Install this plugin?"
		if s.scope == "" {
			title = "Update this plugin?"
		}
		b.WriteString("  " + st.bold.Render(in.say(title)) + "\n\n")
		rows := m.reviewRows()
		end := min(len(lines), s.offset+rows)
		for _, l := range lines[min(s.offset, end):end] {
			b.WriteString("  " + l + "\n")
		}
		if end < len(lines) && !s.seenEnd {
			hint = in.sayf("↓ or space for %d more lines, then you can approve · esc to go back", len(lines)-end)
			break
		}
		b.WriteString("\n  " + st.yellow.Render(truncate(in.say("⚠ Make sure you trust a plugin before you install it: it runs with your rights."), max(20, width-4))) + "\n\n")
		labels, _ := m.pluginInstallChoices(s)
		for i := range labels {
			labels[i] = in.say(labels[i])
		}
		writeChoices(&b, st, width, s.menu, labels)
		hint = in.say("↑/↓ to navigate · enter to select · esc to go back")
	default:
		m.renderPluginTabBar(&b, s, width)
		hint = m.renderPluginTab(&b, s, width)
	}
	if s.partial && s.busy == "" && s.staged == nil && s.form == nil && !s.adding && s.page == "" {
		hint = i18n.T("↑/↓ to navigate · ") + i18n.Look(retryHint)
	}
	if s.note != "" && s.busy == "" && s.staged == nil && s.form == nil {
		text := st.dim.Render
		if s.failed {
			text = st.red.Render
		}
		b.WriteString("\n")
		for _, part := range strings.Split(s.note, "\n") {
			for _, l := range wrapText(part, max(20, width-4)) {
				b.WriteString("  " + text(l) + "\n")
			}
		}
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}
