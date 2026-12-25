package tui

// The /plugin panel (PRD-069), in the prompt box's place like /skills: the
// installed plugins with their state, and the review a person reads before
// one is installed or updated. Everything is done on this machine's files;
// the daemon reads them at the start of the next run.
//
//	  Plugins
//	  2 plugins
//
//	  ❯ ✔ fmt@team 1.2.0     user · 2 skills · 1 MCP server
//	    ◯ lint@local         disabled
//
//	  ↑/↓ to navigate · space to switch on or off · u to update · esc to close

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/skills"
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
	note    string
	err     error
	listErr error // why the list could not be read
}

const pluginHelp = "Usage: /plugin [install SOURCE | configure NAME | enable NAME | disable NAME | update NAME | uninstall NAME]. Marketplaces: onlybash plugin marketplace"

// pluginCommand runs /plugin [action NAME].
func (m *model) pluginCommand(args string) tea.Cmd {
	f := strings.Fields(args)
	if len(f) != 0 && len(f) != 2 && !(len(f) == 1 && f[0] == "list") {
		m.sessionReply("/plugin "+args, pluginHelp, true)
		return nil
	}
	s := &pluginSheet{}
	m.pluginPanel = s
	m.menuOpen, m.mentionOpen = false, false
	if len(f) < 2 {
		s.busy = "Reading…"
		return m.pluginAction(s, func(context.Context) (string, error) { return "", nil })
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
		s.busy = "Uninstalling…"
		return m.pluginAction(s, func(ctx context.Context) (string, error) {
			id, err := config.ResolvePluginID(name)
			if err != nil {
				return "", err
			}
			_, err = config.UninstallPlugin(ctx, dir, config.PluginScope(dir, id), id, false)
			return "Uninstalled " + id, err
		})
	}
	m.pluginPanel = nil
	m.sessionReply("/plugin "+args, pluginHelp, true)
	return nil
}

// pluginAction runs work off the UI loop, then reads the list again.
func (m *model) pluginAction(s *pluginSheet, work func(context.Context) (string, error)) tea.Cmd {
	dir := projectDir(&m.opts)
	return func() tea.Msg {
		note, err := work(context.Background())
		list, markets, lerr := config.PluginList(dir)
		return pluginDoneMsg{sheet: s, list: list, markets: markets, note: note, err: err, listErr: lerr}
	}
}

func (m *model) pluginSwitch(s *pluginSheet, name string, on bool) tea.Cmd {
	dir := projectDir(&m.opts)
	s.busy = "Saving…"
	return m.pluginAction(s, func(ctx context.Context) (string, error) {
		id, err := config.ResolvePluginID(name)
		if err != nil {
			return "", err
		}
		verb := "Disabled "
		if on {
			verb = "Enabled "
		}
		return verb + id, config.SetPluginEnabled(ctx, dir, config.PluginScope(dir, id), id, on)
	})
}

// pluginStage fetches a plugin for review.
func (m *model) pluginStage(s *pluginSheet, name, scope string, update bool) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	s.busy, s.cancel = "Fetching "+plugins.Clean(name)+"…", cancel
	dir := projectDir(&m.opts)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	return func() tea.Msg {
		defer cancel()
		store := config.PluginStore()
		if !update {
			g, err := config.PreparePlugins(ctx, name, dir)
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
		s.busy = "Reading…"
		return m.pluginAction(s, func(context.Context) (string, error) { return "", msg.err })
	case msg.scope == "" && msg.staged.Plugins[0].Unchanged:
		note := msg.staged.Names() + " is up to date"
		msg.staged.Discard()
		s.busy = "Reading…"
		return m.pluginAction(s, func(context.Context) (string, error) { return note, nil })
	}
	s.staged, s.scope, s.offset, s.seenEnd = msg.staged, msg.scope, 0, false
	return nil
}

func (m *model) applyPluginDone(msg pluginDoneMsg) tea.Cmd {
	if s := m.pluginPanel; s == msg.sheet && s != nil {
		s.busy, s.unread = "", msg.listErr != nil && len(msg.list) == 0
		if msg.listErr == nil || len(msg.list) > 0 {
			s.list, s.markets = msg.list, msg.markets
		}
		s.note, s.failed, s.partial = msg.note, msg.err != nil, msg.listErr != nil
		if msg.err != nil {
			s.note = m.errText(msg.err, "")
		}
		if msg.listErr != nil {
			s.note = strings.TrimSpace(s.note + "\nCould not read every plugin setting. " + m.errText(msg.listErr, ""))
			s.failed = true
		}
		s.cursor = min(s.cursor, max(0, len(s.list)-1))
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
		lines, rows := s.review(m.contentWidth()), m.pluginRows()
		last := max(0, len(lines)-rows)
		switch key {
		case "up", "k":
			s.offset = max(0, s.offset-1)
		case "down", "j":
			s.offset = min(last, s.offset+1)
		case "pgup":
			s.offset = max(0, s.offset-rows)
		case "pgdown", " ":
			s.offset = min(last, s.offset+rows)
		case "y":
			if !s.seenEnd && s.offset < last {
				return nil // what it runs has not all been on screen
			}
			g, scope, dir := s.staged, s.scope, projectDir(&m.opts)
			s.staged = nil
			return m.askPluginOptions(s, g, func(values map[string]map[string]any) tea.Cmd {
				s.busy = "Installing…"
				return m.pluginAction(s, func(ctx context.Context) (string, error) {
					if scope == "" {
						one := g.Plugins[0]
						if err := config.UpdatePlugin(ctx, one); err != nil {
							return "", err
						}
						return "Updated " + one.ID, config.SetPluginOptions(ctx, one.ID, one.Plugin.Options, values[one.ID])
					}
					return "Installed " + g.Names(), config.InstallPlugins(ctx, g, scope, dir, values)
				})
			})
		}
		s.seenEnd = s.seenEnd || s.offset >= last
		if leave || key == "n" {
			g := s.staged
			s.staged, s.busy = nil, "Reading…"
			return m.pluginAction(s, func(context.Context) (string, error) {
				g.Discard()
				return "Nothing was installed", nil
			})
		}
		return nil
	}
	switch {
	case leave || key == "q":
		m.pluginPanel = nil
	case key == "up" || key == "k":
		s.cursor = max(0, s.cursor-1)
	case key == "down" || key == "j":
		s.cursor = min(max(0, len(s.list)-1), s.cursor+1)
	case s.cursor >= len(s.list):
	case key == " " || key == "enter":
		p := s.list[s.cursor]
		if !p.Installed { // the project suggests it: read it first
			return m.pluginStage(s, p.ID, config.PluginScopeProject, false)
		}
		return m.pluginSwitch(s, p.ID, !p.Enabled)
	case key == "c" && len(s.list[s.cursor].Options) > 0:
		return m.pluginConfigure(s, s.list[s.cursor].ID)
	case key == "u" && s.list[s.cursor].Installed:
		return m.pluginStage(s, s.list[s.cursor].ID, "", true)
	}
	return nil
}

func (m *model) pluginRows() int { return max(5, m.height-10) }

func (s *pluginSheet) review(width int) []string {
	var out []string
	for _, l := range s.staged.Text() {
		if l == "" {
			out = append(out, "")
			continue
		}
		out = append(out, hardWrap(l, max(20, width-4))...)
	}
	return out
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
		b.WriteString("  " + st.bold.Render("Plugins") + "\n\n  " + st.dim.Render(s.busy) + "\n")
		hint = "esc to cancel"
	case s.form != nil:
		s.form.render(&b, st, width)
		hint = "enter to save and go on · esc to stop"
	case s.staged != nil:
		title := "Install this plugin?"
		if s.scope == "" {
			title = "Update this plugin?"
		}
		b.WriteString("  " + st.bold.Render(title) + "\n\n")
		lines, rows := s.review(m.contentWidth()), m.pluginRows()
		end := min(len(lines), s.offset+rows)
		for _, l := range lines[min(s.offset, end):end] {
			b.WriteString("  " + l + "\n")
		}
		hint = "It runs with your rights · y to approve · n to refuse"
		if end < len(lines) && !s.seenEnd {
			hint = fmt.Sprintf("↓ or space for %d more lines, then you can approve · n to refuse", len(lines)-end)
		}
	default:
		b.WriteString("  " + st.bold.Render("Plugins") + "\n")
		if !s.unread {
			b.WriteString("  " + st.dim.Render(plural(len(s.list), "plugin", "plugins")) + "\n\n")
		}
		if len(s.list) == 0 && !s.unread {
			b.WriteString("  " + st.dim.Render("No plugins. /plugin install ./folder, owner/repo or name@marketplace") + "\n")
		}
		rows := m.pluginRows()
		first := max(0, s.cursor-rows+1)
		for i := first; i < len(s.list) && i < first+rows; i++ {
			p := s.list[i]
			name := strings.TrimSpace(p.ID + " " + p.Version)
			prefix := "    "
			if i == s.cursor {
				prefix, name = "  "+st.cyan.Render("❯")+" ", st.cyan.Render(name)
			}
			mark := st.dim.Render("◯")
			if p.Enabled {
				mark = st.green.Render("✔")
			}
			meta := []string{p.Reason}
			if !p.Installed {
				meta = []string{"suggested by this project · enter to review it"}
			}
			if n := len(p.Skills); n > 0 {
				meta = append(meta, plural(n, "skill", "skills"))
			}
			if n := len(p.Servers); n > 0 {
				meta = append(meta, plural(n, "MCP server", "MCP servers"))
			}
			b.WriteString(prefix + mark + " " + name + "   " + st.dim.Render(truncate(strings.Join(meta, " · "), max(10, width-len(p.ID)-14))) + "\n")
			open := 0
			for _, o := range p.Options {
				if o.Missing {
					open++
				}
			}
			if open > 0 {
				b.WriteString("      " + st.yellow.Render("⚠ "+plural(open, "option", "options")+" to fill in: c") + "\n")
			}
			for _, x := range p.Problems {
				b.WriteString("      " + st.yellow.Render(truncate("⚠ "+x, max(10, width-8))) + "\n")
			}
		}
		if n := len(s.markets); n > 0 {
			b.WriteString("\n  " + st.dim.Render("This project suggests "+plural(n, "marketplace", "marketplaces")+": onlybash plugin list") + "\n")
		}
		hint = "↑/↓ to navigate · space to switch on or off · u to update · esc to close"
		if s.cursor < len(s.list) && len(s.list[s.cursor].Options) > 0 {
			hint = "space to switch on or off · c for its options · u to update · esc to close"
		}
	}
	if s.partial && s.busy == "" && s.staged == nil && s.form == nil {
		hint = "↑/↓ to navigate · " + retryHint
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

// pluginDirSkills are the skills of --plugin-dir folders, for the slash menu;
// the daemon loads the same folders for the run.
func (m *model) pluginDirSkills() []skills.Skill {
	if len(m.opts.PluginDirs) == 0 {
		return nil
	}
	list, _ := config.DirPlugins(context.Background(), m.opts.PluginDirs, projectDir(&m.opts))
	return config.PluginSkills(list)
}
