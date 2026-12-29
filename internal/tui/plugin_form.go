package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/startedby"
)

// pluginForm asks for the options of plugins, one at a time.
type pluginForm struct {
	ids     []string // the plugin of each option
	options []plugins.Option
	at      int
	text    []rune
	problem string
	values  map[string]map[string]any
	done    func(map[string]map[string]any) tea.Cmd
}

// pluginConfigure opens the options of an installed plugin.
func (m *model) pluginConfigure(s *pluginSheet, name string) tea.Cmd {
	id, err := config.ResolvePluginID(name)
	var options []plugins.Option
	if err == nil {
		options, err = config.PluginOptions(id)
	}
	if err != nil || len(options) == 0 {
		s.busy = i18n.T("Reading…")
		return m.pluginAction(s, func(context.Context) (string, error) { return i18n.F("%s asks for nothing", id), err })
	}
	f := &pluginForm{options: options}
	for range options {
		f.ids = append(f.ids, id)
	}
	return m.openPluginForm(s, f, func(values map[string]map[string]any) tea.Cmd {
		s.busy = i18n.T("Saving…")
		return m.pluginAction(s, func(ctx context.Context) (string, error) {
			if startedby.Agent() {
				return "", startedby.Refusal()
			}
			return i18n.F("Saved the options of %s", id), config.SetPluginOptions(ctx, id, options, values[id])
		})
	})
}

// askPluginOptions asks for what approved plugins have no value for yet.
func (m *model) askPluginOptions(s *pluginSheet, b *plugins.Bundle, done func(map[string]map[string]any) tea.Cmd) tea.Cmd {
	f := &pluginForm{}
	for _, g := range b.Plugins {
		for _, o := range config.OpenOptions(g) {
			f.ids, f.options = append(f.ids, g.ID), append(f.options, o)
		}
	}
	return m.openPluginForm(s, f, done)
}

func (m *model) openPluginForm(s *pluginSheet, f *pluginForm, done func(map[string]map[string]any) tea.Cmd) tea.Cmd {
	f.values, f.done = map[string]map[string]any{}, done
	if len(f.options) == 0 {
		return done(f.values)
	}
	s.form = f
	return nil
}

func (m *model) pluginFormKey(msg tea.KeyMsg) tea.Cmd {
	s := m.pluginPanel
	f := s.form
	next := func() tea.Cmd {
		f.text, f.problem = nil, ""
		if f.at++; f.at < len(f.options) {
			return nil
		}
		s.form = nil
		return f.done(f.values)
	}
	switch msg.String() {
	case "esc", "ctrl+c": // the rest stays as it is
		f.at = len(f.options)
		return next()
	case "enter":
		o := &f.options[f.at]
		if strings.TrimSpace(string(f.text)) == "" {
			return next()
		}
		v, err := o.Parse(string(f.text))
		if err != nil {
			f.problem = i18n.T("That does not work: ") + err.Error()
			return nil
		}
		id := f.ids[f.at]
		if f.values[id] == nil {
			f.values[id] = map[string]any{}
		}
		f.values[id][o.Key] = v
		return next()
	case "backspace":
		f.text = f.text[:max(0, len(f.text)-1)]
	case "ctrl+u":
		f.text = nil
	default:
		if (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt {
			for _, r := range msg.Runes {
				if r >= ' ' {
					f.text = append(f.text, r)
				}
			}
		}
	}
	return nil
}

func (f *pluginForm) render(b *textBuilder, st *styles, width int) {
	o := &f.options[f.at]
	b.WriteString("  " + st.bold.Render(i18n.F("Options of %s", f.ids[f.at])) + "  " + st.dim.Render(i18n.F("%d of %d", f.at+1, len(f.options))) + "\n\n")
	b.WriteString("  " + truncate(o.Title, max(10, width-4)) + "\n")
	for _, text := range []string{o.Description, o.Hint()} {
		if text == "" {
			continue
		}
		for _, l := range wrapText(text, max(20, width-4)) {
			b.WriteString("  " + st.dim.Render(l) + "\n")
		}
	}
	shown := string(f.text)
	if o.Sensitive {
		shown = strings.Repeat("•", len(f.text))
	}
	lines := hardWrap(shown+"▏", max(20, width-6))
	for i, l := range lines {
		mark := "  "
		if i == 0 {
			mark = st.cyan.Render("❯") + " "
		}
		b.WriteString("\n  " + mark + l)
	}
	b.WriteString("\n")
	if f.problem != "" {
		b.WriteString("\n  " + st.red.Render(truncate(f.problem, max(10, width-4))) + "\n")
	}
}
