package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestThemeFiles(t *testing.T) {
	own, home := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", own)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	orig := saveTheme
	t.Cleanup(func() { saveTheme = orig; SetTheme("dark") })
	var saved string
	saveTheme = func(name string) error { saved = name; return nil }
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "themes", name+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	claude := filepath.Join(home, ".claude")
	write(claude, "Dracula", `{"name":"My Dracula","base":"light","overrides":{"claude":"#bd93f9","error":"rgb(255, 85, 85)","success":"ansi256(120)","warning":"ansi:cyanBright","inactive":"loud","diffAdded":"#000","suggestion":7}}`)
	write(own, "broken", `{`)

	m := newModel(colourOpts())
	m.width = 100
	m.themeCommand("custom:Dracula")
	if saved != "custom:Dracula" || themeName() != saved {
		t.Fatalf("saved %q active %q", saved, themeName())
	}
	check := func(what string, st style, want string) {
		t.Helper()
		if got := st.lipgloss().GetForeground(); got != lipgloss.Color(want) {
			t.Errorf("%s is %v, want %s", what, got, want)
		}
	}
	if m.followTheme() == nil {
		t.Error("the terminal is not asked to report the focus")
	}
	st := themedStyles()
	check("claude", st.accent, "#bd93f9")
	check("error", st.red, "#ff5555")
	check("success", st.green, "120")
	check("warning", st.yellow, "14")
	check("inactive, not a colour", st.dim, "242")
	check("suggestion, not a string", st.cyan, "23")

	m.themeCommand("")
	m.height = 60
	list := stripANSI(m.View())
	m.themes = nil
	for _, want := range []string{"❯ custom:Dracula", "My Dracula", "custom:broken", "auto"} {
		if !strings.Contains(list, want) {
			t.Errorf("no %q in the list:\n%s", want, list)
		}
	}
	for _, name := range []string{"custom:broken", "custom:none", "custom:", "custom:../themes/Dracula"} {
		if SetTheme(name) {
			t.Errorf("%s was taken", name)
		}
	}

	// The window gets the focus: the file is read again, one that broke is not.
	write(claude, "Dracula", `{"overrides":{"claude":"#123"}}`)
	m = update(t, m, tea.FocusMsg{})
	check("changed file", themedStyles().accent, "#123")
	write(claude, "Dracula", `{`)
	m = update(t, m, tea.FocusMsg{})
	check("broken file", themedStyles().accent, "#123")
}

func TestThemeColour(t *testing.T) {
	for in, want := range map[string]string{
		"#abc": "#abc", "#A1b2C3": "#A1b2C3", "#ab": "", "#ggg": "", "#+ab": "", "rgb(1,2,3)": "#010203", "rgb(1,2)": "", "rgb(1,2,300)": "",
		"ansi256(7)": "7", "ansi256(256)": "", "ansi:red": "1", "ansi:whiteBright": "15", "ansi:pink": "", "red": "", "": "",
	} {
		if got := themeColour(in); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
}

// The terminal's answer is taken out of the keys and changes the theme.
func TestAutoTheme(t *testing.T) {
	t.Cleanup(func() { SetTheme("dark"); lightTerminal.Store(false) })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	er := newEscapeReader(r)
	er.background = make(chan bool, 1)
	if _, err := w.WriteString("a\x1b]11;rgb:ffff/ffff/dddd\x1b\\b\x1b[A"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, err := er.Read(buf)
	if err != nil || string(buf[:n]) != "ab\x1b[A" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}

	lightTerminal.Store(false)
	SetTheme("auto")
	m := newModel(colourOpts())
	m.background = er.background
	if themedStyles() != findTheme("dark") {
		t.Fatal("not dark at first")
	}
	m = update(t, m, m.nextBackground()())
	if themedStyles() != findTheme("light") || themeName() != "auto" {
		t.Fatal("the light background changed nothing")
	}
	for seq, want := range map[string]bool{"\x1b]11;rgb:0000/0000/0000\a": false, "\x1b]11;rgb:f/f/f\a": true, "\x1b]11;rgba:ee/ee/ee/ff\a": true, "\x1b]11;?\a": false} {
		if light, ok := backgroundReply([]byte(seq)); ok != (seq != "\x1b]11;?\a") || light != want {
			t.Errorf("%q: light %v, ok %v", seq, light, ok)
		}
	}
}

func colourOpts() Options {
	o := plainOpts()
	o.Plain = false
	return o
}
