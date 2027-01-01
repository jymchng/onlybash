package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// Every row of the Config tab is changed once (card #531): the value is in the
// person's own file, the row shows it, and what counts at once is in force in
// this window. A row that opens something else opens it.
func TestEveryConfigRowIsSavedAndCounts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Setenv("TERM_PROGRAM", "ghostty") // it shows progress
	t.Setenv("TERM_PROGRAM_VERSION", "1.2.0")
	t.Setenv("TMUX", "")
	t.Setenv("STY", "")
	t.Chdir(t.TempDir())
	language, theme := i18n.Current(), themeName()
	t.Cleanup(func() { i18n.Use(language); SetTheme(theme) })
	saved := func() map[string]any {
		var all map[string]any
		data, _ := os.ReadFile(filepath.Join(home, "settings.json"))
		_ = json.Unmarshal(data, &all)
		return all
	}
	// What the window goes by, where that is no field of its settings.
	inForce := map[string]func(m *model) any{
		"promptSuggestionEnabled":    func(m *model) any { return m.opts.Suggestions },
		"awaySummaryEnabled":         func(m *model) any { return m.opts.Recap },
		"prefersReducedMotion":       func(m *model) any { return m.opts.ReduceMotion },
		"verbose":                    func(m *model) any { return m.expandTools },
		"terminalProgressBarEnabled": func(m *model) any { return m.progressBar },
		"interfaceLanguage":          func(*model) any { return i18n.Current() },
		"theme":                      func(*model) any { return themeName() },
		"editorMode":                 func(m *model) any { return m.editorMode() },
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	rows, err := m.configRows()
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		_ = os.Remove(filepath.Join(home, "settings.json"))
		i18n.Use(language)
		m := newModel(plainOpts())
		m.width, m.height = 100, 40
		m.configChanged()
		m.openInfo("Config")
		m.renderInfoSheet(100)
		m.info.config.sel = i
		r := *m.info.config.row()
		window := func() any {
			if f := inForce[r.key]; f != nil {
				return f(&m)
			}
			data, _ := json.Marshal(m.opts.screen())
			var all map[string]any
			_ = json.Unmarshal(data, &all)
			return all[r.key]
		}
		before := window()
		pressInfo(&m, "enter")
		switch {
		case r.command != "":
			if (m.info != nil && m.info.config != nil && m.info.tabs[m.info.tab] == "Config") || len(saved()) > 0 {
				t.Errorf("%s: %s does not open", r.label, r.command)
			}
		case len(r.values) == 0:
			if got := m.input.Value(); m.info != nil || got != "/config "+r.key+"=" {
				t.Errorf("%s: the prompt has %q", r.label, got)
			}
		case r.key == "alwaysThinkingEnabled": // this model has no such switch
			if m.info.config.note != i18n.Look(noThinkingSwitch) {
				t.Errorf("%s: %q", r.label, m.info.config.note)
			}
		default:
			var value any = saved()
			for _, part := range strings.Split(r.key, ".") {
				at, _ := value.(map[string]any)
				value = at[part]
			}
			if value == nil {
				t.Errorf("%s: not in the person's file: %v", r.key, saved())
				continue
			}
			m.renderInfoSheet(100)
			if now := m.info.config.row(); now.key != r.key || now.now == r.now {
				t.Errorf("%s: the row still shows %q", r.key, now.now)
			}
			note := m.info.config.note
			atOnce := inForce[r.key] != nil || slices.Contains(configAtOnce, r.key)
			later := strings.Contains(note, "/restart-daemon") || strings.Contains(note, "from the next one") || strings.Contains(note, "nächsten")
			if atOnce == later || strings.Contains(note, "/restart-daemon") != config.NeedsRestart(r.key) {
				t.Errorf("%s: at once %t, and it says %q", r.key, atOnce, note)
			}
			if atOnce && window() == before {
				t.Errorf("%s: %v in this window, as before", r.key, before)
			}
		}
	}
}

// The value that a row calls the default is the one that counts.
func TestConfigRowNamesTheRealIdleMinutes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Setenv("ONLYBASH_DAEMON_IDLE_MINUTES", "")
	t.Chdir(t.TempDir())
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	rows, err := m.configRows()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if want := strconv.Itoa(int(c.DaemonIdle.Minutes())); r.key == "daemonIdleMinutes" && !strings.HasPrefix(r.now, want) {
			t.Errorf("the row says %q, and the daemon waits %s minutes", r.now, want)
		}
	}
}
