package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

func TestOutputStyleInTheApp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	dir := t.TempDir()
	t.Chdir(dir)
	m := newModel(plainOpts())
	m.opts.Workspace, m.width, m.height = dir, 100, 40
	off := false
	config.UseFlag(&config.Settings{OutputStyle: "Learning", WebTools: &off})
	defer config.UseFlag(nil)
	m.opts.Settings = `{"outputStyle":"Learning","webTools":false}`
	said := func() string { return stripANSI(m.history[len(m.history)-1]) }

	m.openInfo("Status")
	if s := stripANSI(m.renderInfoSheet(100)); !strings.Contains(s, "Output style:") || !strings.Contains(s, "Learning") {
		t.Errorf("%s", s)
	}
	m.execCommandArgs("/output-style", "nope")
	if !strings.Contains(said(), "no output style nope") {
		t.Errorf("%s", said())
	}
	m.execCommandArgs("/output-style", "concise")
	if !strings.Contains(said(), "set to Concise") || m.opts.Settings != `{"webTools":false}` {
		t.Errorf("%s", said())
	}

	key := func(k tea.KeyMsg) { m.handleInfoKey(k) }
	m.openInfo("Config")
	m.View()
	key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("output")})
	key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.info != nil || !strings.Contains(said(), "✔ Concise") || m.input.Value() != "/output-style " {
		t.Errorf("%v %q %s", m.info, m.input.Value(), said())
	}
	if s, _ := config.ActiveOutputStyle(dir, nil); s.Name != "Concise" {
		t.Errorf("%s", s.Name)
	}
	m.opts.RemoteServer = true
	if m.execCommandArgs("/output-style", "concise"); !strings.Contains(said(), "on the computer the session runs on") {
		t.Errorf("%s", said())
	}
	if _, err := os.Stat(filepath.Join(dir, ".onlybash", "settings.local.json")); err != nil {
		t.Error(err)
	}
}
