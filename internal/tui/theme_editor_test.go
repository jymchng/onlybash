package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/core"
)

// themeHome is a home with a folder of themes for each agent.
func themeHome(t *testing.T) (own, claude string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	orig := saveTheme
	t.Cleanup(func() { saveTheme = orig; SetTheme("dark"); watchedTheme.Store(nil) })
	saveTheme = func(string) error { return nil }
	SetTheme("dark")
	own, claude = filepath.Join(home, ".onlybash", "themes"), filepath.Join(home, ".claude", "themes")
	for _, d := range []string{own, claude} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return own, claude
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func accentIs(t *testing.T, what, want string) {
	t.Helper()
	if got := themedStyles().accent.lipgloss().GetForeground(); got != lipgloss.Color(want) {
		t.Errorf("%s: the accent is %v, want %s", what, got, want)
	}
}

// The last row of /theme makes a theme, whose colours are seen as they are
// typed and kept in OnlyBash's folder.
func TestNewCustomTheme(t *testing.T) {
	own, _ := themeHome(t)
	m := newModel(colourOpts())
	m.width, m.height = 100, 60
	SetTheme("light")
	m.themeCommand("")
	for range len(m.themes.names) {
		m = pressKeys(t, m, kDown)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "❯ New custom theme…") {
		t.Fatalf("no row for a new one:\n%s", v)
	}
	m = pressKeys(t, m, kEnter, keyRunes("My Night!"), kEnter)
	file := filepath.Join(own, "my-night.json")
	if f := readJSON(t, file); f["name"] != "My Night!" || f["base"] != "light" {
		t.Fatalf("%v", f)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "❯ claude") || !strings.Contains(v, "promptBorder") || !strings.Contains(v, "base") {
		t.Fatalf("the colours are not listed:\n%s", v)
	}
	m = pressKeys(t, m, kEnter, keyRunes("#123456"))
	accentIs(t, "typed", "#123456")
	if f := readJSON(t, file); len(f["overrides"].(map[string]any)) != 0 {
		t.Errorf("kept before enter: %v", f)
	}
	m = pressKeys(t, m, kEsc)
	accentIs(t, "after esc", "126")
	m = pressKeys(t, m, kEnter, keyRunes("loud"), kEnter)
	if v := stripANSI(m.View()); !strings.Contains(v, "Not a colour") {
		t.Errorf("a word was taken:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlU}, keyRunes("ansi:red"), kEnter)
	accentIs(t, "kept", "1")
	m = pressKeys(t, m, kEsc) // the list, on the new theme
	if v := stripANSI(m.View()); !strings.Contains(v, "❯ custom:my-night") {
		t.Errorf("not on the new theme:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	if themeName() != "custom:my-night" || m.themes != nil {
		t.Errorf("the theme is %s", themeName())
	}
	// The same name again is refused, and esc leaves everything.
	m.themeCommand("")
	for range len(m.themes.names) {
		m = pressKeys(t, m, kDown)
	}
	m = pressKeys(t, m, kEnter, keyRunes("my night"), kEnter)
	if v := stripANSI(m.View()); !strings.Contains(v, "already") {
		t.Errorf("the name was taken twice:\n%s", v)
	}
	m = pressKeys(t, m, kEsc, kEsc)
	accentIs(t, "left", "1")
}

// Ctrl+E changes a theme; one of Claude Code's folder is changed in a copy,
// with what means nothing here still in it.
func TestEditCustomTheme(t *testing.T) {
	own, claude := themeHome(t)
	theirs := filepath.Join(claude, "dracula.json")
	const text = `{"name":"Dracula","base":"dark","overrides":{"claude":"#bd93f9","fastMode":"#111111"},"x":1}`
	if err := os.WriteFile(theirs, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(colourOpts())
	m.width, m.height = 60, 60
	m.themeCommand("custom:dracula")
	m.themeCommand("")
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlE}, kDown, kRight, kDown, tea.KeyMsg{Type: tea.KeyBackspace})
	f := readJSON(t, filepath.Join(own, "dracula.json"))
	over := f["overrides"].(map[string]any)
	if _, there := over["claude"]; !there || f["base"] != "dark" || over["fastMode"] != "#111111" || f["x"] != 1.0 {
		t.Errorf("%v", f)
	}
	m = pressKeys(t, m, kUp, tea.KeyMsg{Type: tea.KeyBackspace}, kUp, kRight)
	accentIs(t, "without the colour, from light", "126")
	if f = readJSON(t, filepath.Join(own, "dracula.json")); f["base"] != "light" || len(f["overrides"].(map[string]any)) != 1 {
		t.Errorf("%v", f)
	}
	if b, _ := os.ReadFile(theirs); string(b) != text {
		t.Errorf("Claude Code's file was changed: %s", b)
	}
	for _, l := range strings.Split(stripANSI(m.View()), "\n") {
		if n := lipgloss.Width(l); n > 60 {
			t.Errorf("%d columns: %s", n, l)
		}
	}
}

// Claude Code's names for the prompt's lines, the modes and changed lines have
// a colour of their own when a theme sets them.
func TestThemeAccents(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	own, _ := themeHome(t)
	if err := os.WriteFile(filepath.Join(own, "a.json"), []byte(`{"overrides":{"promptBorder":"#010203","planMode":"#040506","autoAccept":"#070809","bashBorder":"#0a0b0c","diffAdded":"#0d0e0f","diffRemoved":"#101112"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !SetTheme("custom:a") {
		t.Fatal("no theme")
	}
	o := colourOpts()
	m := newModel(o)
	m.styles = newStyles(false)
	frame := func(shell bool) string {
		return renderInputFrame(&o, []string{"x"}, 40, footerState{ShellMode: shell}, "")
	}
	for what, c := range map[string][2]string{
		"promptBorder": {frame(false), "38;2;1;2;3"},
		"planMode":     {permStyle(themedStyles(), core.PermPlan).Render("x"), "38;2;4;5;6"},
		"autoAccept":   {permStyle(themedStyles(), core.PermAcceptEdits).Render("x"), "38;2;7;8;9"},
		"bashBorder":   {frame(true), "38;2;10;11;12"},
		"diffAdded":    {m.diffLine(&diffFile{lines: []string{"+x"}}, 0), "48;2;13;14;15"},
		"diffRemoved":  {m.diffLine(&diffFile{lines: []string{"-x"}}, 0), "48;2;16;17;18"},
	} {
		if !strings.Contains(c[0], c[1]) {
			t.Errorf("%s: no %s in %q", what, c[1], c[0])
		}
	}
}

// A file changed in an editor counts while OnlyBash runs.
func TestThemeFileIsWatched(t *testing.T) {
	own, _ := themeHome(t)
	file := filepath.Join(own, "a.json")
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"overrides":{"claude":"#111111"}}`)
	SetTheme("custom:a")
	m := newModel(colourOpts())
	if m.watchTheme() == nil {
		t.Fatal("the file is not watched")
	}
	if m.watchTheme() != nil {
		t.Error("it is watched twice")
	}
	write(`{"overrides":{"claude":"#222222"} }`)
	m = update(t, m, themeTickMsg{watchedTheme.Load()})
	accentIs(t, "changed", "#222222")
	old := watchedTheme.Load()
	SetTheme("dark")
	m = update(t, m, themeTickMsg{old})
	if watchedTheme.Load() != nil {
		t.Error("still watched under a built-in theme")
	}
}
