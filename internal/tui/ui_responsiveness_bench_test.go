package tui

// Benchmarks for PRD-006 (style cache, model copy cost, key bursts).

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func styledOpts() Options {
	o := plainOpts()
	o.Plain = false
	return o
}

func BenchmarkRenderAssistantStyled(b *testing.B) {
	o := styledOpts()
	text := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 4)
	b.ReportAllocs()
	for b.Loop() {
		_ = RenderAssistant(&o, text, 100)
	}
}

func BenchmarkRenderToolStyled(b *testing.B) {
	o := styledOpts()
	b.ReportAllocs()
	for b.Loop() {
		_ = RenderTool(&o, "Bash", "go test ./...")
	}
}

func BenchmarkRenderHeaderNoWorkspace(b *testing.B) {
	o := plainOpts()
	o.Workspace = ""
	o = newModel(o).opts // as the TUI renders it
	b.ReportAllocs()
	for b.Loop() {
		_ = RenderHeader(&o, 100)
	}
}

func BenchmarkBurst20Runes(b *testing.B) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	burst := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("abcdefghij klmnopqrs")}
	b.ReportAllocs()
	for b.Loop() {
		next, _ := m.Update(burst)
		_ = next
	}
}

func BenchmarkViewIdle(b *testing.B) { benchViewIdle(b, plainOpts()) }

func BenchmarkViewIdleStyled(b *testing.B) { benchViewIdle(b, styledOpts()) }

func benchViewIdle(b *testing.B, o Options) {
	m := newModel(o)
	m.styles, m.plain = newStyles(o.Plain), o.Plain
	m.width, m.height = 100, 40
	for i := range 50 {
		m.history = append(m.history, RenderUserTurn(&m.opts, "prompt "+strings.Repeat("x", i)), RenderAssistant(&m.opts, "answer line", 96)+"\n")
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}
