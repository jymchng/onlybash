package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/i18n"
)

// fitsAsEnglish fails when a German text is cut in width and the English one
// is not. draw draws the same twice.
func fitsAsEnglish(t *testing.T, name string, width int, draw func() string) {
	t.Helper()
	i18n.Use("en")
	english := stripANSI(draw())
	i18n.Use("de")
	german := stripANSI(draw())
	if german == english && english != "" {
		t.Errorf("%s: not translated: %q", name, german)
	}
	if strings.Count(german, "…") > strings.Count(english, "…") {
		t.Errorf("%s: cut at %d columns:\n%s\n--- English\n%s", name, width, german, english)
	}
	wide := func(text string) (out []string) { // these wrap when the screen is laid out
		for line := range strings.Lines(text) {
			if lipgloss.Width(strings.TrimRight(line, "\n ")) > width {
				out = append(out, line)
			}
		}
		return out
	}
	if w := wide(german); len(w) > len(wide(english)) {
		t.Errorf("%s: wider than %d columns, and not so in English: %q", name, width, w)
	}
}

func TestGermanWorkingLine(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.width, m.height, m.started, m.verb = 60, 30, time.Now().Add(-72*time.Second), "Grüble"
	m.outChars = 4800
	if v := m.liveView(); !strings.Contains(v, "Grüble… (1m 12s · ↓ 1,2k Token)") || !strings.Contains(v, "Tipp: ") {
		t.Errorf("%s", v)
	}
	now := time.Now()
	for name, w := range map[string]*retryWait{
		"rate limit": {status: 429, until: now.Add(8 * time.Second), attempt: 2, max: 10},
		"overloaded": {status: 529, host: "api.anthropic.com", until: now.Add(8 * time.Second), attempt: 2, max: 10},
		"broken off": {reason: "response stream interrupted", until: now, attempt: 2, max: 10},
		"silent":     {silent: &silentWait{other: true}, until: now.Add(280 * time.Second)},
		"local":      {silent: &silentWait{again: true, local: true}, until: now.Add(280 * time.Second)},
	} {
		m.retry = w
		fitsAsEnglish(t, name, 60, m.liveView)
	}
	i18n.Use("de")
	m.retry = nil
	m.compacting = true
	if v := m.liveView(); !strings.Contains(v, "Fasse die Unterhaltung zusammen… (") {
		t.Errorf("%s", v)
	}
}

func TestGermanPrompt(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.width, m.height = 60, 30
	if v := stripANSI(m.View()); !strings.Contains(v, "Versuche „Wie funktioniert <Dateipfad>?“") {
		t.Errorf("no German placeholder:\n%s", v)
	}
	if m.input.Placeholder != defaultPlaceholder {
		t.Errorf("the model keeps %q, which it compares", m.input.Placeholder)
	}
	m.aside.limits.wait = &limitWait{ends: time.Now().Add(time.Hour), session: m.sessionID, turn: m.turn}
	fitsAsEnglish(t, "a limit", 60, func() string { return m.limitLines(60) })
	m.aside.limits.wait.asks = true
	fitsAsEnglish(t, "the end of a limit", 60, func() string { return m.limitLines(60) })
	m.histSearch = &historySearch{}
	fitsAsEnglish(t, "ctrl+r", 60, func() string { return m.historySearchLine(60) })
	for others := range 3 {
		if others > 0 {
			m.others = others
			fitsAsEnglish(t, "other terminals", 60, func() string { return m.othersNotice(60) })
		}
	}
}

// What a turn did is read back by the focus view and by the line's colour.
func TestGermanTurn(t *testing.T) {
	inGerman(t)
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)
	o := plainOpts()
	o.Plain = false
	acts := []toolAct{{Name: "bash", Command: "make"}, {Name: "edit", Failed: true}, {Name: "edit"}}
	line := RenderStatusSummary(&o, "Thought", 4*time.Second, TurnSummary(acts))
	if want := "Nachgedacht: 4s, 2 Dateien bearbeitet, 1 Befehl ausgeführt · 1 fehlgeschlagen"; strings.TrimSpace(stripANSI(line)) != want {
		t.Errorf("%q, want %q", stripANSI(line), want)
	}
	if !strings.Contains(line, stylesFor(&o).red.Render("1 fehlgeschlagen")) {
		t.Errorf("the failure is not red: %q", line)
	}
	for _, old := range []bool{false, true} { // true: written before the language was changed
		if old {
			i18n.Use("en")
		}
		m := focusRun(t, o)
		i18n.Use("de")
		m.metrics.focus.on = true
		v := stripANSI(m.View())
		if strings.Contains(v, "Nachgedacht") || strings.Contains(v, "Thought for") || !strings.Contains(v, "2 Dateien bearbeitet, 1 Befehl ausgeführt · 1 fehlgeschlagen") {
			t.Errorf("English before %v:\n%s", old, v)
		}
	}
	if got := strings.TrimSpace(stripANSI(RenderCost(&o, "Brewed", 4*time.Second, 1200, 0, 1, 0, 0))); got != "✻ Gebraut · 4s · 1,2k Token · 1 Shell noch aktiv" {
		t.Errorf("%q", got)
	}
}
