package tui

import (
	"fmt"
	"github.com/jymchng/onlybash/internal/config"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
)

// palette is a theme's colours for the styles buildThemedStyles builds.
// userBg is the background band behind the person's own messages, as in
// Claude Code; onAccent is text on the accent colour. Every colour can be read
// on the theme's background (TestThemeContrast), so outside the ANSI themes
// they are fixed ones, 16 to 255: a terminal defines the first 16 itself.
type palette struct{ goal, accent, dim, cyan, green, yellow, red, userBg, onAccent string }

// themes are /theme's choices, named as Claude Code names its own.
// Daltonized themes swap red and green for orange and blue; ANSI themes
// use the terminal's own 16 colours.
var themes = []struct {
	name, label string
	p           palette
}{
	{"dark", "Dark mode", palette{"75", "205", "245", "37", "42", "214", "203", "236", "16"}},
	{"light", "Light mode", palette{"25", "126", "242", "23", "28", "130", "160", "254", "231"}},
	{"dark-daltonized", "Dark mode (colorblind-friendly)", palette{"75", "205", "245", "37", "39", "220", "208", "236", "16"}},
	{"light-daltonized", "Light mode (colorblind-friendly)", palette{"25", "126", "242", "23", "25", "58", "130", "254", "231"}},
	{"dark-ansi", "Dark mode (ANSI colors only)", palette{"12", "13", "8", "6", "2", "3", "1", "0", "0"}},
	{"light-ansi", "Light mode (ANSI colors only)", palette{"4", "5", "8", "6", "2", "3", "1", "7", "0"}},
}

var activeTheme atomic.Int32 // index into themes

// SetTheme makes name the theme of styles built from now on. It reports
// whether name is a theme.
func SetTheme(name string) bool {
	for i, t := range themes {
		if t.name == name {
			activeTheme.Store(int32(i))
			return true
		}
	}
	return false
}

// themeName is the active theme's name.
func themeName() string { return themes[activeTheme.Load()].name }

// themedCache holds each theme's style set, built on first use. Theme
// palettes never change, so a set is valid for the process's lifetime;
// switching theme (SetTheme) selects another slot.
var themedCache = make([]atomic.Pointer[styles], len(themes))

// themedStyles is the active theme's cached style set.
func themedStyles() *styles {
	i := activeTheme.Load()
	if st := themedCache[i].Load(); st != nil {
		return st
	}
	st := buildThemedStyles(themes[i].p)
	themedCache[i].CompareAndSwap(nil, st)
	return themedCache[i].Load()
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
		find:      coloured(p.onAccent, p.accent),
		findOther: coloured("", p.userBg),
	}
}

// themeCommand runs /theme [name]: it lists the themes, marking the one in
// use, or switches to one and saves it as "theme" in the user settings.
func (m *model) themeCommand(args string) {
	name := strings.ToLower(strings.TrimSpace(args))
	command := strings.TrimSpace("/theme " + args)
	if name == "" {
		var b strings.Builder
		b.WriteString("Themes (choose one with /theme <name>):")
		for _, t := range themes {
			mark := "  "
			if t.name == themeName() {
				mark = "✔ "
			}
			fmt.Fprintf(&b, "\n%s%-17s %s", mark, t.name, t.label)
		}
		m.sessionReply(command, b.String(), false)
		return
	}
	if !SetTheme(name) {
		m.sessionReply(command, fmt.Sprintf("Unknown theme %q. /theme lists them.", name), true)
		return
	}
	m.styles = newStyles(m.opts.Plain)
	text := "Theme set to " + name + "."
	if err := saveTheme(name); err != nil {
		text += " Not saved. " + m.errText(err, command)
	}
	m.sessionReply(command, text, false)
}

// saveTheme keeps the theme for later sessions.
var saveTheme = func(name string) error { return config.SetSetting("theme", name) }
