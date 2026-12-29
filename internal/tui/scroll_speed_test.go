package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/envvar"
)

func TestScrollSpeed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv(envvar.ScrollSpeed, "")
	m := newModel(plainOpts())
	m.width, m.height = 60, 24
	for i := range 200 {
		m.history = append(m.history, fmt.Sprintf("line %03d\n", i))
	}
	_ = m.View()
	send := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	// notches is how far four notches up go.
	notches := func() int {
		m.scroll = 0
		for range 4 {
			send(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
		}
		return m.scroll
	}
	for value, want := range map[string]int{"": 12, "5": 20, "0.25": 1, "0.5": 2, "1.5": 6, "20": 80, "21": 12, "0": 12, "-1": 12, "fast": 12, "NaN": 12} {
		t.Setenv(envvar.ScrollSpeed, value)
		m.clicked().notch = 0
		if got := notches(); got != want {
			t.Errorf("%q: %d lines, want %d", value, got, want)
		}
	}
	t.Setenv(envvar.ScrollSpeed, "")
	saved := func() string {
		data, _ := os.ReadFile(home + "/settings.json")
		return string(data)
	}
	// The slider: the wheel tries it, enter keeps it, esc does not.
	m.scrollSpeedCommand("")
	send(tea.KeyMsg{Type: tea.KeyRight})
	send(tea.KeyMsg{Type: tea.KeyRight})
	if v := m.View(); !strings.Contains(v, "5 lines a notch") || !strings.Contains(v, "Scroll speed") {
		t.Fatalf("%s", v)
	}
	if got := notches(); got != 20 || saved() != "" {
		t.Errorf("tried: %d %s", got, saved())
	}
	send(tea.KeyMsg{Type: tea.KeyEsc})
	if got := notches(); got != 12 || m.info != nil {
		t.Errorf("after esc: %d", got)
	}
	m.scrollSpeedCommand("")
	send(tea.KeyMsg{Type: tea.KeyRight})
	send(tea.KeyMsg{Type: tea.KeyEnter})
	if got := notches(); got != 16 || !strings.Contains(saved(), `"ONLYBASH_SCROLL_SPEED": "4"`) {
		t.Errorf("after enter: %d %s", got, saved())
	}
	m.scrollSpeedCommand("0.5")
	if got := notches(); got != 2 || !strings.Contains(saved(), `"0.5"`) {
		t.Errorf("0.5: %d %s", got, saved())
	}
	m.scrollSpeedCommand("50")
	m.scrollSpeedCommand("default")
	if got := notches(); got != 12 || strings.Contains(saved(), "SCROLL") {
		t.Errorf("default: %d %s", got, saved())
	}
}
