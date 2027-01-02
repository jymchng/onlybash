package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /add-dir without a folder asks for it, as Claude Code does (card #538).
func TestAddDirAsks(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"alpha/inner", "alps", "beta"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "alfile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.opts.Workspace = filepath.Join(root, "beta")
	// The screen in one line: a long folder, as on a Mac, goes on the next one.
	screen := func() string { return strings.Join(strings.Fields(stripANSI(m.View())), "") }
	shows := func(when string, yes []string, no ...string) {
		t.Helper()
		v := screen()
		for _, w := range yes {
			if !strings.Contains(v, strings.Join(strings.Fields(w), "")) {
				t.Errorf("%s: no %q in\n%s", when, w, stripANSI(m.View()))
			}
		}
		for _, w := range no {
			if strings.Contains(v, strings.Join(strings.Fields(w), "")) {
				t.Errorf("%s: %q in\n%s", when, w, stripANSI(m.View()))
			}
		}
	}
	typed := func(text string) { m = typeText(t, update(t, m, keyMsg("ctrl+u")), text) }
	from := root + string(filepath.Separator)

	m.addDirCommand("")
	shows("at first", []string{"Add directory to workspace", "> ../other-project", "enter to add · esc to cancel"}, "Usage", "tab to complete")
	m = update(t, m, keyMsg("enter"))
	shows("enter on nothing", []string{"Give a directory path."})
	typed(from + "al")
	shows("typed", []string{"❯ alpha/", "alps/", "tab to complete"}, "Give a", "alfile", "beta/")
	m = update(t, m, keyMsg("down"), keyMsg("down"))
	shows("down", []string{"❯ alps/"})
	m = update(t, m, keyMsg("up"), keyMsg("tab"))
	shows("tab", []string{"alpha/ ❯ inner/"}, "alps/")
	if len(m.opts.AddDirs) != 0 {
		t.Fatalf("added before enter: %v", m.opts.AddDirs)
	}
	for text, want := range map[string]string{from + "nowhere": "There is no folder", from + "alfile": "is not a folder", from + "beta": "is already a working directory"} {
		typed(text)
		m = update(t, m, keyMsg("enter"))
		shows(text, []string{want, "Add directory to workspace"})
	}
	typed(from + "alpha/")
	m = update(t, m, keyMsg("enter"))
	if len(m.opts.AddDirs) != 1 || m.opts.AddDirs[0] != filepath.Join(root, "alpha") || m.permPanel != nil {
		t.Errorf("enter: %v", m.opts.AddDirs)
	}
	shows("added", []string{"❯ /add-dir", "as a working directory for this session."}, "Add directory to")

	for _, key := range []string{"esc", "ctrl+c"} {
		m.history = nil
		m.addDirCommand("")
		typed(from + "alps")
		m = update(t, m, keyMsg(key))
		if len(m.opts.AddDirs) != 1 || m.permPanel != nil {
			t.Errorf("%s: %v", key, m.opts.AddDirs)
		}
		shows(key, []string{"Did not add a working directory."}, "Add directory to")
	}
}

// Nothing on the form is wider than a small window.
func TestAddDirFormIsNotCut(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 40, 40
	m.addDirCommand("")
	m = typeText(t, m, "/"+strings.Repeat("a long folder name/", 5))
	m = update(t, m, keyMsg("enter"))
	for _, l := range strings.Split(stripANSI(m.renderPermissionsSheet(40)), "\n") {
		if n := len([]rune(l)); n > 40 {
			t.Errorf("%d: %q", n, l)
		}
	}
}
