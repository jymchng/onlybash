package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// inGerman turns the interface to German for one test.
func inGerman(t *testing.T) {
	t.Helper()
	if !i18n.Use("de") {
		t.Fatal("no German")
	}
	t.Cleanup(func() { i18n.Use("en") })
}

func TestInterfaceLanguages(t *testing.T) {
	var codes []string
	for _, l := range i18n.Languages {
		codes = append(codes, l.Code)
	}
	if want := append(codes, "auto"); !slices.Equal(config.InterfaceLanguages(), want) {
		t.Errorf("%v, want %v", config.InterfaceLanguages(), want)
	}
}

// Without the setting the interface is English, whatever the locale says.
func TestLanguageIsChosenByTheSetting(t *testing.T) {
	t.Cleanup(func() { i18n.Use("en") })
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	for setting, want := range map[string]string{"": "en", "auto": "de", "de": "de", "en": "en", "xx": "en"} {
		useLanguage(&Options{Screen: &config.Settings{InterfaceLanguage: setting}})
		if got := i18n.Current(); got != want {
			t.Errorf("%q: %s, want %s", setting, got, want)
		}
	}
	useLanguage(&Options{})
	if got := i18n.Current(); got != "en" || os.Getenv("LC_ALL") == "" {
		t.Error(got)
	}
}

// In a window of 60 columns the footer is cut only where the English one is
// cut too, and its agents can be clicked.
func TestGermanFooter(t *testing.T) {
	inGerman(t)
	for _, p := range []core.PermissionMode{core.PermAuto, core.PermManual, core.PermAcceptEdits, core.PermPlan, core.PermBypass} {
		for _, fs := range []footerState{{Perm: p}, {Perm: p, Agents: 3}, {Perm: p, Running: true, Agents: 1}, {Perm: p, Shells: 2, Agents: 1}} {
			i18n.Use("en")
			english := footerLine(fs, 60)
			i18n.Use("de")
			line := footerLine(fs, 60)
			if strings.Contains(line, "…") && !strings.Contains(english, "…") {
				t.Errorf("cut at 60 columns: %q, and not %q", line, english)
			}
			line = footerLine(fs, 100)
			if col, end := footerAgentsSpan(fs, 100); col < 0 || !strings.Contains(line, "Agent") || end > lipgloss.Width(line) {
				t.Errorf("no agents to click in %q", line)
			}
		}
	}
	if got, want := footerLine(footerState{Running: true}, 100), "  ⏵⏵ Auto-Modus an (shift+tab wechselt) · esc unterbricht · ← für Agenten"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
