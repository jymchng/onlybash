package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/plugins"
)

// seenPlugin is what /reload-plugins compares.
type seenPlugin struct {
	on                     bool
	version, hash, options string
}

// seenPlugins are the plugins as they were read last, and the stamp of their
// files from just before that.
type seenPlugins struct {
	stamp string
	byID  map[string]seenPlugin
}

func (s *seenPlugins) plugins() map[string]seenPlugin {
	if s == nil {
		return nil
	}
	return s.byID
}

func seePlugins(list []config.PluginStatus) map[string]seenPlugin {
	out := map[string]seenPlugin{}
	for _, p := range list {
		if p.Installed {
			out[p.ID] = seenPlugin{p.Enabled || p.HooksOn, p.Version, p.Hash, fmt.Sprint(p.Options)}
		}
	}
	return out
}

// pluginsReloadedMsg carries what /reload-plugins read, or pluginsElsewhere.
type pluginsReloadedMsg struct {
	list      []config.PluginStatus
	err       error
	stamp     string
	elsewhere bool
}

// reloadPluginsCommand runs /reload-plugins. The daemon reads the plugins for
// every turn; this says what changed and refreshes what the terminal shows.
func (m *model) reloadPluginsCommand() tea.Cmd {
	dir := projectDir(&m.opts)
	return func() tea.Msg {
		stamp := config.PluginStamp(dir)
		list, _, err := config.PluginList(dir)
		return pluginsReloadedMsg{list: list, err: err, stamp: stamp}
	}
}

// pluginsElsewhere looks, with each prompt, whether another terminal or an
// editor changed the plugins. The turn has them already: the terminal says so,
// and loads their skills and servers for its menus.
func (m *model) pluginsElsewhere() tea.Cmd {
	if m.opts.SafeMode || m.opts.Bare {
		return nil
	}
	dir, was := projectDir(&m.opts), ""
	if m.pluginsSeen != nil {
		was = m.pluginsSeen.stamp
	}
	return func() tea.Msg {
		stamp := config.PluginStamp(dir)
		if stamp == was {
			return nil
		}
		list, _, err := config.PluginList(dir)
		return pluginsReloadedMsg{list: list, err: err, stamp: stamp, elsewhere: true}
	}
}

func (m *model) applyPluginsReloaded(msg pluginsReloadedMsg) tea.Cmd {
	if msg.elsewhere {
		return m.applyPluginsElsewhere(msg)
	}
	if msg.err != nil {
		m.sessionReply("/reload-plugins", m.errText(msg.err, "/reload-plugins"), true)
		return nil
	}
	now := seePlugins(msg.list)
	m.sessionReply("/reload-plugins", pluginChanges(m.pluginsSeen.plugins(), now, msg.list), false)
	m.pluginsSeen = &seenPlugins{msg.stamp, now}
	return tea.Batch(m.loadSkills(false), m.loadMCP(false, false))
}

func (m *model) applyPluginsElsewhere(msg pluginsReloadedMsg) tea.Cmd {
	if msg.err != nil {
		m.pluginsSeen = &seenPlugins{msg.stamp, m.pluginsSeen.plugins()} // said once
		m.hookNote(i18n.T("The plugins could not be read. ") + m.errText(msg.err, "/reload-plugins"))
		return nil
	}
	before, now := m.pluginsSeen.plugins(), seePlugins(msg.list)
	m.pluginsSeen = &seenPlugins{msg.stamp, now}
	lines, _ := pluginDiff(before, now)
	if before == nil || len(lines) == 0 {
		return nil // the first look, or another setting
	}
	for i := range msg.list {
		if p := &msg.list[i]; before[p.ID] != now[p.ID] {
			lines = append(lines, pluginProblems(p)...)
		}
	}
	m.flushAnswer()
	text := wrapPrompt(i18n.T("Plugins changed outside this conversation. It has them from this prompt on:")+"\n"+strings.Join(lines, "\n"), m.contentWidth()-2)
	m.history = append(m.history, m.styles.dim.Render("  "+text)+"\n\n")
	return tea.Batch(m.loadSkills(false), m.loadMCP(false, false))
}

// pluginChanges says what is different, and what is wrong; before is nil when
// nothing was read yet.
func pluginChanges(before, now map[string]seenPlugin, list []config.PluginStatus) string {
	lines, on := pluginDiff(before, now)
	if len(lines) == 0 && before != nil {
		lines = append(lines, i18n.T("Nothing changed."))
	}
	for i := range list {
		lines = append(lines, pluginProblems(&list[i])...)
	}
	return strings.TrimSpace(strings.Join(append([]string{i18n.N(len(now), "Reloaded: %d plugin, %d on. Changes count from the next prompt.", "Reloaded: %d plugins, %d on. Changes count from the next prompt.", len(now), on)}, lines...), "\n"))
}

func pluginProblems(p *config.PluginStatus) (lines []string) {
	for _, x := range p.Problems {
		lines = append(lines, "⚠ "+plugins.Clean(p.ID)+": "+x)
	}
	return lines
}

// pluginDiff says what is different, and how many plugins are on now.
func pluginDiff(before, now map[string]seenPlugin) (lines []string, on int) {
	for id, p := range now {
		name, old := plugins.Clean(id), before[id]
		_, had := before[id]
		if p.on {
			on++
		}
		switch {
		case before == nil:
		case !had && p.on:
			lines = append(lines, "+ "+i18n.F("%s installed (on)", name))
		case !had:
			lines = append(lines, "+ "+i18n.F("%s installed (off)", name))
		case old.on != p.on && p.on:
			lines = append(lines, "  "+i18n.F("%s switched on", name))
		case old.on != p.on:
			lines = append(lines, "  "+i18n.F("%s switched off", name))
		}
		if !had {
			continue
		}
		switch {
		case old.version != p.version:
			lines = append(lines, "  "+i18n.F("%s updated: %s → %s", name, orNone(old.version), orNone(p.version)))
		case old.hash != p.hash:
			lines = append(lines, "  "+i18n.F("%s updated", name))
		}
		if old.options != p.options {
			lines = append(lines, "  "+i18n.F("%s has other option values", name))
		}
	}
	for id := range before {
		if _, ok := now[id]; !ok {
			lines = append(lines, "- "+i18n.F("%s uninstalled", plugins.Clean(id)))
		}
	}
	sort.Strings(lines)
	return lines, on
}

func orNone(v string) string {
	if v == "" {
		return i18n.T("no version")
	}
	return plugins.Clean(v)
}
