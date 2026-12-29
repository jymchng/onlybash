package tui

import (
	"strings"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// palette is a theme's colours for the styles buildThemedStyles builds.
// userBg is the background band behind the person's own messages, as in
// Claude Code; onAccent is text on the accent colour. Every colour can be read
// on the theme's background (TestThemeContrast), so outside the ANSI themes
// they are fixed ones, 16 to 255: a terminal defines the first 16 itself.
type palette struct{ goal, accent, dim, cyan, green, yellow, red, userBg, onAccent string }

type themeEntry struct {
	name, label string
	p           palette
}

// themes are /theme's choices, named as Claude Code names its own.
// Daltonized themes swap red and green for orange and blue; ANSI themes
// use the terminal's own 16 colours. The contrast themes are OnlyBash's own.
var themes = []themeEntry{
	{"dark", i18n.Mark("Dark mode"), palette{"75", "205", "245", "37", "42", "214", "203", "236", "16"}},
	{"light", i18n.Mark("Light mode"), palette{"25", "126", "242", "23", "28", "130", "160", "254", "231"}},
	{"dark-daltonized", i18n.Mark("Dark mode (colorblind-friendly)"), palette{"75", "205", "245", "37", "39", "220", "208", "236", "16"}},
	{"light-daltonized", i18n.Mark("Light mode (colorblind-friendly)"), palette{"25", "126", "242", "23", "25", "58", "130", "254", "231"}},
	{"dark-contrast", i18n.Mark("Dark mode (high contrast)"), palette{"117", "219", "252", "123", "120", "226", "210", "236", "16"}},
	{"light-contrast", i18n.Mark("Light mode (high contrast)"), palette{"18", "90", "238", "23", "22", "58", "124", "255", "231"}},
	{"dark-ansi", i18n.Mark("Dark mode (ANSI colors only)"), palette{"12", "13", "8", "6", "2", "3", "1", "0", "0"}},
	{"light-ansi", i18n.Mark("Light mode (ANSI colors only)"), palette{"4", "5", "8", "6", "2", "3", "1", "7", "0"}},
}

// themeChoice is a theme as it was chosen: by its name, "auto", or
// "custom:<slug>" for a file.
type themeChoice struct {
	name string
	st   *styles
}

var (
	activeTheme atomic.Pointer[themeChoice] // nil: the first of themes
	// themeStyles holds the built-in themes' styles, built on first use.
	themeStyles = make([]atomic.Pointer[styles], len(themes))
	// lightTerminal says that the terminal has a light background, for auto.
	lightTerminal atomic.Bool
)

// SetTheme makes name the theme of styles built from now on. It reports
// whether name is a theme.
func SetTheme(name string) bool {
	st := findTheme(name)
	if st == nil {
		return false
	}
	activeTheme.Store(&themeChoice{name, st})
	return true
}

func findTheme(name string) *styles {
	if name == "auto" {
		if name = "dark"; lightTerminal.Load() {
			name = "light"
		}
	}
	if slug, ok := strings.CutPrefix(name, "custom:"); ok {
		t, err := loadTheme(slug)
		if err != nil {
			return nil
		}
		return t.styles()
	}
	for i := range themes {
		if themes[i].name == name {
			if themeStyles[i].Load() == nil {
				themeStyles[i].CompareAndSwap(nil, buildThemedStyles(themes[i].p))
			}
			return themeStyles[i].Load()
		}
	}
	return nil
}

// themeName is the active theme's name.
//
//go:noinline
func themeName() string {
	if c := activeTheme.Load(); c != nil {
		return c.name
	}
	return themes[0].name
}

// themedStyles is the active theme's style set.
func themedStyles() *styles {
	if c := activeTheme.Load(); c != nil {
		return c.st
	}
	return findTheme(themes[0].name)
}

// coloured is a style of a text and a background colour, "" for none.
//
//go:noinline
func coloured(fg, bg string) style {
	s := lipgloss.NewStyle()
	if fg != "" {
		s = s.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		s = s.Background(lipgloss.Color(bg))
	}
	return style{&s}
}

// buildThemedStyles constructs a theme's style set.
func buildThemedStyles(p palette) *styles {
	return &styles{
		goal: coloured(p.goal, ""), accent: coloured(p.accent, ""), dim: coloured(p.dim, ""), body: coloured("", ""),
		cyan: coloured(p.cyan, ""), green: coloured(p.green, ""), yellow: coloured(p.yellow, ""), red: coloured(p.red, ""),
		bold:      styleOf(lipgloss.NewStyle().Bold(true)),
		user:      coloured("", p.userBg),
		userFg:    coloured(p.accent, p.userBg),
		userSent:  coloured(p.dim, p.userBg),
		find:      coloured(p.onAccent, p.accent),
		findOther: coloured("", p.userBg),
	}
}

// themeCommand runs /theme [name]: it lists the themes, marking the one in
// use, or switches to one and saves it as "theme" in the user settings.
func (m *model) themeCommand(args string) tea.Cmd {
	name := strings.TrimSpace(args)
	if !strings.HasPrefix(name, "custom:") {
		name = strings.ToLower(name)
	}
	command := strings.TrimSpace("/theme " + args)
	if name == "" {
		p := m.themeList()
		if !m.opts.Plain && !m.opts.RemoteServer {
			p.addNew()
			m.themes = p
			return nil
		}
		list, row := "\n  "+strings.Join(p.rows, "\n  "), "\n  "+p.rows[p.sel]
		m.sessionReply(command, i18n.T("Themes (choose one with /theme <name>):")+strings.Replace(list, row, "\n✔ "+row[3:], 1), false)
		return nil
	}
	if !m.showTheme(name) {
		m.sessionReply(command, i18n.F("Unknown theme %q. /theme lists them.", name), true)
		return nil
	}
	text := i18n.F("Theme set to %s.", name)
	if err := saveTheme(name); err != nil {
		text += i18n.T(" Not saved. ") + m.errText(err, command)
	}
	m.sessionReply(command, text, false)
	return tea.Batch(m.askBackground(), m.followTheme())
}

// saveTheme keeps the theme for later sessions.
var saveTheme = func(name string) error { return config.SetSetting("theme", name) }
