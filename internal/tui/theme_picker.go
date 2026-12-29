package tui

// /theme without a name: the themes, each shown while it is marked, and the
// switch for the colours of code.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

type themePicker struct {
	names []string
	rows  []string // name and label
	sel   int
	was   string
	edit  *themeEditor // open on a theme of your own
}

func (p *themePicker) add(name, label string) {
	if name == themeName() {
		p.sel = len(p.names)
	}
	p.names = append(p.names, name)
	p.rows = append(p.rows, name+strings.Repeat(" ", max(1, 18-len(name)))+label)
}

// themeList are the themes there are, the one in use marked.
func (m *model) themeList() *themePicker {
	p := &themePicker{was: themeName()}
	p.add("auto", i18n.T("Follows your terminal's background"))
	for i := range themes {
		p.add(themes[i].name, i18n.Look(themes[i].label))
	}
	for _, slug := range themeFiles() {
		if t, err := loadTheme(slug); err != nil {
			p.add("custom:"+slug, m.errText(err, "/theme"))
		} else {
			p.add("custom:"+slug, t.label)
		}
	}
	return p
}

// showTheme draws with a theme, when there is one of that name.
//
//go:noinline
func (m *model) showTheme(name string) bool {
	ok := SetTheme(name)
	if ok {
		m.styles = newStyles(m.opts.Plain)
	}
	return ok
}

func (m *model) handleThemeKey(msg tea.KeyMsg) tea.Cmd {
	p := m.themes
	if p.edit != nil {
		return m.handleThemeEditKey(msg)
	}
	switch msg.String() {
	case "ctrl+e":
		if slug, ok := strings.CutPrefix(p.names[p.sel], "custom:"); ok {
			m.editTheme(slug)
		}
		return nil
	case "up":
		p.sel = max(0, p.sel-1)
	case "down":
		p.sel = min(len(p.names)-1, p.sel+1)
	case "ctrl+t":
		off := "true"
		if codeOff.Load() {
			off = "false"
		}
		return m.configSet("syntaxHighlightingDisabled=" + off)
	case "enter":
		if p.names[p.sel] == newTheme {
			m.showTheme(p.was) // the new one starts from it
			p.edit = &themeEditor{naming: true}
			return nil
		}
		m.themes = nil
		return m.themeCommand(p.names[p.sel])
	case "esc", "ctrl+c":
		m.themes = nil
		m.showTheme(p.was)
		return nil
	}
	m.showTheme(p.names[p.sel])
	return nil
}

func (m *model) renderThemePicker(width int) string {
	if m.themes.edit != nil {
		return m.renderThemeEditor(width)
	}
	p, text := m.themes, "\n  "+i18n.T("Syntax highlighting on · ctrl+t to switch it")
	if codeOff.Load() {
		text = "\n  " + i18n.T("Syntax highlighting off · ctrl+t to switch it")
	}
	var b textBuilder
	b.WriteString(m.styles.dim.Render(strings.Repeat("▔", width)) + "\n")
	line := cutLines(&b, "  ", max(10, width-4))
	line(i18n.T("Theme") + "\n")
	room := max(3, m.height-12)
	for i := max(0, min(p.sel-room/2, len(p.rows)-room)); i < len(p.rows) && room > 0; i++ {
		r := "  " + p.rows[i]
		if i == p.sel {
			r = m.styles.cyan.Render("❯ " + p.rows[i])
		}
		line(m.styles.hit(hitEnter, i, i == p.sel) + r)
		room--
	}
	line(text)
	keys := i18n.T("↑/↓ to look · enter to keep · esc to cancel")
	if strings.HasPrefix(p.names[p.sel], "custom:") {
		keys = i18n.T("↑/↓ to look · enter to keep · ctrl+e to edit · esc to cancel")
	} else if p.names[p.sel] == newTheme {
		keys = i18n.T("enter to name it · esc to cancel")
	}
	line(keys)
	return b.String()
}
