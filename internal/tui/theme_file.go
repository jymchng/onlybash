package tui

// Themes of your own, as Claude Code's documentation describes them, and the
// theme that follows the terminal's background.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// themeFile is a theme from a file.
type themeFile struct {
	label string
	p     palette
	more  [len(moreTokens)]string // the colours of moreTokens
}

// themeDirs are the folders of theme files. OnlyBash's own goes first.
func themeDirs() []string {
	dirs := []string{filepath.Join(config.Home(), "themes")}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".claude", "themes"))
	}
	return dirs
}

func themeFiles() (slugs []string) {
	for _, dir := range themeDirs() {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, f := range files {
			if slug := strings.TrimSuffix(filepath.Base(f), ".json"); !slices.Contains(slugs, slug) {
				slugs = append(slugs, slug)
			}
		}
	}
	for slug := range pluginThemes() {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	return slugs
}

func pluginThemes() map[string]string {
	dir, _ := os.Getwd()
	return config.PluginThemes(dir)
}

// readTheme reads a theme's file.
func readTheme(slug string) ([]byte, error) {
	if slug == "" || filepath.Base(slug) != slug {
		return nil, errs.Errorf("no theme %q", slug)
	}
	var data []byte
	var err error
	dirs := themeDirs()
	if strings.Contains(slug, ":") {
		file, ok := pluginThemes()[slug]
		if !ok {
			return nil, errs.Errorf("no plugin that is on has the theme %q", slug)
		}
		dirs = nil
		data, err = os.ReadFile(file)
	}
	for _, dir := range dirs {
		if data, err = os.ReadFile(filepath.Join(dir, slug+".json")); err == nil {
			break
		}
	}
	return data, err
}

// loadTheme is a theme from its file. Tokens and colours it does not know are
// ignored, as Claude Code does.
func loadTheme(slug string) (*themeFile, error) {
	data, err := readTheme(slug)
	if err != nil {
		return nil, err
	}
	return parseTheme(slug, data)
}

func parseTheme(slug string, data []byte) (*themeFile, error) {
	var f struct {
		Name, Base string
		Overrides  map[string]any
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	t := &themeFile{label: firstNonEmptyStr(termtext.Printable(f.Name), slug), p: themes[0].p}
	for i := range themes {
		if themes[i].name == f.Base {
			t.p = themes[i].p
		}
	}
	for i, token := range themeTokens {
		value, _ := f.Overrides[token.name].(string)
		if c := themeColour(value); c != "" {
			*t.colour(i) = c
		}
	}
	return t, nil
}

var ansiNames = []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"}

// themeColour is a colour of a theme file as lipgloss takes it, "" for none:
// #rrggbb, #rgb, rgb(r,g,b), ansi256(n) or ansi:name.
func themeColour(s string) string {
	s = strings.TrimSpace(s)
	if hex, ok := strings.CutPrefix(s, "#"); ok {
		if _, err := strconv.ParseUint(hex, 16, 32); err == nil && (len(hex) == 3 || len(hex) == 6) {
			return s
		}
		return ""
	}
	if name, ok := strings.CutPrefix(s, "ansi:"); ok {
		base, bright := strings.CutSuffix(name, "Bright")
		if i := slices.Index(ansiNames, base); i >= 0 {
			if bright {
				i += 8
			}
			return strconv.Itoa(i)
		}
		return ""
	}
	kind, rest, _ := strings.Cut(strings.TrimSuffix(s, ")"), "(")
	var n []any
	for _, part := range strings.Split(rest, ",") {
		v, err := strconv.ParseUint(strings.TrimSpace(part), 10, 8)
		if err != nil {
			return ""
		}
		n = append(n, v)
	}
	switch {
	case kind == "rgb" && len(n) == 3:
		return fmt.Sprintf("#%02x%02x%02x", n...)
	case kind == "ansi256" && len(n) == 1:
		return fmt.Sprint(n[0])
	}
	return ""
}

// backgroundMsg is the terminal's answer about its background.
type backgroundMsg struct{ light bool }

// askBackground asks the terminal for its background when the theme follows
// it. The answer comes with the keys (escapeReader).
func (m *model) askBackground() tea.Cmd {
	if themeName() != "auto" || m.opts.Plain || m.opts.Out == nil {
		return nil
	}
	out := m.opts.Out
	return func() tea.Msg {
		_, _ = io.WriteString(out, "\x1b]11;?\x1b\\")
		return nil
	}
}

// movingTheme reports whether the theme can change without a command.
func movingTheme() bool {
	name := themeName()
	return name == "auto" || strings.HasPrefix(name, "custom:")
}

// followTheme has the terminal say when the window gets the focus: then the
// theme is read again. A file is also looked at meanwhile (watchTheme).
func (m *model) followTheme() tea.Cmd {
	if !movingTheme() || m.opts.Plain {
		return nil
	}
	return tea.Batch(tea.EnableReportFocus, m.watchTheme())
}

// nextBackground waits for an answer.
func (m *model) nextBackground() tea.Cmd {
	if m.keysIn == nil {
		return nil
	}
	c := m.keysIn.background
	return func() tea.Msg { return backgroundMsg{<-c} }
}

// reloadTheme reads the theme again: its file, or the terminal's background,
// may be another by now.
func (m *model) reloadTheme() {
	if movingTheme() {
		SetTheme(themeName()) // a file that is broken now leaves the theme as it is
		m.styles = newStyles(m.opts.Plain)
	}
}

// backgroundReply reads the terminal's answer: ESC ]11;rgb:rrrr/gggg/bbbb and
// an end. ok is false for anything else.
func backgroundReply(seq []byte) (light, ok bool) {
	body, ok := strings.CutPrefix(string(seq), "\x1b]11;")
	if !ok {
		return false, false
	}
	body = strings.TrimRight(body, "\x07\x1b\\")
	_, body, _ = strings.Cut(body, ":") // rgb: or rgba:
	parts := strings.Split(body, "/")
	if len(parts) < 3 {
		return false, false
	}
	var v [3]float64
	for i := range v {
		n, err := strconv.ParseUint(parts[i], 16, 16)
		if err != nil {
			return false, false
		}
		v[i] = float64(n) / float64(uint64(1)<<(4*len(parts[i]))-1)
	}
	return 0.299*v[0]+0.587*v[1]+0.114*v[2] > 0.5, true
}
