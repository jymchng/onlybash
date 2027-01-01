package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

func TestSaidYes(t *testing.T) {
	inGerman(t)
	for text, want := range map[string]bool{"y": true, " YES ": true, "j": true, "Ja": true, "n": false, "nein": false, "": false, "ja bitte": false} {
		if got := saidYes(text); got != want {
			t.Errorf("%q: %t", text, got)
		}
	}
	i18n.Use("en")
	if saidYes("ja") || !saidYes("y") {
		t.Error("in English")
	}
}

func TestGermanAnswers(t *testing.T) {
	inGerman(t)
	// What the last command answered, in both languages.
	for name, run := range map[string]func(*model){
		"/context": func(m *model) {
			m.ctxUsed, m.ctxLimit = 20_000, 200_000
			m.ctxParts = map[string]int{"system_prompt": 2000, "tools": 6000, "mcp_tools": 10, "messages": 2000}
			m.contextCommand("")
		},
		"/context, empty": func(m *model) { m.contextCommand("") },
		"/permissions":    func(m *model) { m.permissionsCommand("grant X") },
		"/copy":           func(m *model) { m.answers = []string{"a"}; m.copyCommand("3") },
		"unknown":         func(m *model) { m.reportUnknownCommand("/contxt") },
		"/effort":         func(m *model) { m.setUltracode("/effort ultracode perhaps", "perhaps") },
	} {
		for _, width := range []int{60, 100} {
			fitsAsEnglish(t, name, width, func() string {
				m := newModel(plainOpts())
				m.width, m.history = width, nil
				run(&m)
				return strings.Join(m.history, "")
			})
		}
	}
	f := contextFacts{files: []contextPart{{"/p/AGENTS.md", 12_000}}, servers: []contextPart{{"github", 40}}, results: []contextPart{{"bash(npm test)", 20_000}}, mcp: 15_000}
	for _, all := range []bool{true, false} {
		fitsAsEnglish(t, "what fills the context", 200, func() string { return f.text(170_000, 200_000, all) })
	}
	m := newModel(plainOpts())
	m.scrollSpeedCommand("")
	for _, width := range []int{60, 100} {
		m.width = width
		fitsAsEnglish(t, "/scroll-speed", width, func() string { return m.renderInfoSheet(width) })
	}
}

// The chosen row is found, and said once, by its German word too.
func TestGermanScreenReader(t *testing.T) {
	inGerman(t)
	s := newReaderSession(t, nil)
	s.fresh()
	s.typeText("/")
	s.fresh()
	s.send(tea.KeyMsg{Type: tea.KeyDown})
	if got := s.fresh(); strings.Count(got, "gewählt: ") != 1 || strings.Contains(got, "selected") {
		t.Errorf("%q", got)
	}
	s = newReaderSession(t, nil)
	s.m.m.addPrompt("hello")
	s.m.m.queued = []string{"one", "two"}
	s.m.m.running = true
	s.typeText("x")
	if got := s.fresh(); !strings.Contains(got, "du: hello") || !strings.Contains(got, "wartet: two") || !strings.Contains(got, "OnlyBash arbeitet…") {
		t.Errorf("%q", got)
	}
}
