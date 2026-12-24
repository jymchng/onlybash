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
// Claude Code.
type palette struct{ goal, accent, dim, cyan, green, yellow, red, userBg string }

// themes are /theme's choices, named as Claude Code names its own.
// Daltonized themes swap red and green for orange and blue; ANSI themes
// use the terminal's own 16 colours.
var themes = []struct {
	name, label string
	p           palette
}{
	{"dark", "Dark mode", palette{"12", "205", "241", "37", "42", "214", "203", "236"}},
	{"light", "Light mode", palette{"25", "162", "244", "30", "28", "130", "160", "254"}},
	{"dark-daltonized", "Dark mode (colorblind-friendly)", palette{"12", "205", "241", "37", "39", "220", "208", "236"}},
	{"light-daltonized", "Light mode (colorblind-friendly)", palette{"25", "162", "244", "30", "25", "136", "166", "254"}},
	{"dark-ansi", "Dark mode (ANSI colors only)", palette{"12", "13", "8", "6", "2", "3", "1", "0"}},
	{"light-ansi", "Light mode (ANSI colors only)", palette{"4", "5", "8", "6", "2", "3", "1", "7"}},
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

// buildThemedStyles constructs a theme's style set.
func buildThemedStyles(p palette) *styles {
	color := func(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }
	fg := func(c string) style { return styleOf(color(c)) }
	return &styles{
		goal: fg(p.goal), accent: fg(p.accent), dim: fg(p.dim), body: styleOf(lipgloss.NewStyle()),
		cyan: fg(p.cyan), green: fg(p.green), yellow: fg(p.yellow), red: fg(p.red),
		bold:      styleOf(lipgloss.NewStyle().Bold(true)),
		user:      styleOf(lipgloss.NewStyle().Background(lipgloss.Color(p.userBg))),
		userFg:    styleOf(color(p.accent).Background(lipgloss.Color(p.userBg))),
		find:      styleOf(lipgloss.NewStyle().Background(lipgloss.Color(p.accent)).Foreground(lipgloss.Color("0"))),
		findOther: styleOf(lipgloss.NewStyle().Background(lipgloss.Color(p.userBg))),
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
