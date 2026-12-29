package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/steadytest"
)

// PRD-007: committed benchmarks and budgets for the TUI render path, on the
// synthetic workload of evidence/158 (each block: a user turn, a tool call,
// its result, an assistant paragraph and a status line; 120x40).

func historyModel(o Options, blocks int) model {
	m := newModel(o)
	m.width, m.height = 120, 40
	w := m.contentWidth()
	for i := 0; i < blocks; i++ {
		m.history = append(m.history,
			RenderUserTurn(&o, wrapPrompt(fmt.Sprintf("question %d about the repository layout", i), w)),
			RenderTool(&o, "bash", fmt.Sprintf("grep -rn thing%d ./internal", i)),
			RenderToolResult(&o, strings.Repeat("internal/x.go:12: match\n", 3), nil),
			RenderAssistant(&o, strings.Repeat("The answer explains the code path in detail. ", 6), w),
			m.styles.dim.Render(fmt.Sprintf("✻ Worked for %ds · $0.01", i%60))+"\n\n",
		)
	}
	_ = m.View() // warm the render cache, as a running TUI has
	return m
}

func benchView(b *testing.B, o Options, blocks int) {
	m := historyModel(o, blocks)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkView50(b *testing.B)         { benchView(b, plainOpts(), 50) }
func BenchmarkView200(b *testing.B)        { benchView(b, plainOpts(), 200) }
func BenchmarkView1000(b *testing.B)       { benchView(b, plainOpts(), 1000) }
func BenchmarkView1000Styled(b *testing.B) { benchView(b, styledOpts(), 1000) }

// BenchmarkScrolledUpdate is an animation tick while scrolled up, followed by
// the View bubbletea draws after it.
func BenchmarkScrolledUpdate(b *testing.B) {
	m := historyModel(plainOpts(), 1000)
	m.scroll = 5
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		_ = mm.View()
	}
}

func BenchmarkKeyRune(b *testing.B) {
	m := historyModel(plainOpts(), 200)
	key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mm, _ := m.Update(key)
		_ = mm.View()
	}
}

// sameWork fails when a View of the long conversation allocates more than one
// of the short: both draw one screen. With the race detector the bytes do not
// count; CI runs the test without it too, on Windows.
func sameWork(t *testing.T, what string, long, short model) {
	t.Helper()
	n, b := steadytest.Allocated(func() { _ = long.View() })
	n0, b0 := steadytest.Allocated(func() { _ = short.View() })
	t.Logf("%s, long: %d allocs, %d B; short: %d allocs, %d B", what, n, b, n0, b0)
	if n > n0+n0/2 || b > b0+b0/2 && !steadytest.Race {
		t.Errorf("%s: the long conversation costs %d allocs and %d B, the short one %d and %d B; budget 1.5 times", what, n, b, n0, b0)
	}
}

// keepsLines fails when a View lays out lines above the screen again. That may
// allocate nothing, as the cache reuses its memory, so it marks what the cache
// holds and looks whether the marks are still there.
func keepsLines(t *testing.T, what string, m model) {
	t.Helper()
	const mark = "not laid out again"
	for i := range m.rc.entries[:len(m.rc.entries)/2] {
		m.rc.entries[i].spaced = mark
	}
	above := m.rc.flat[:len(m.rc.flat)/2]
	for i := range above {
		above[i] = mark
	}
	_ = m.View()
	again := 0
	for i := range m.rc.entries[:len(m.rc.entries)/2] {
		if m.rc.entries[i].spaced != mark {
			again++
		}
	}
	for i := range above {
		if m.rc.flat[i] != mark {
			again++
		}
	}
	if again > 0 {
		t.Errorf("%s: a View laid out %d entries and lines above the screen again", what, again)
	}
}

// TestPerformanceBudgetView guards PRD-001: a full View of a 1,000-block
// conversation must cost what one of a short conversation costs. Reverting the
// render cache (≈120k allocs, ≈200 ms) fails it by orders of magnitude.
func TestPerformanceBudgetView(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	for _, c := range []struct {
		name string
		o    Options
		most float64 // allocations: 55 and 113 measured
	}{{"plain", plainOpts(), 150}, {"styled", styledOpts(), 300}} {
		m := historyModel(c.o, 1000)
		allocs := testing.AllocsPerRun(20, func() { _ = m.View() })
		if allocs > c.most {
			t.Errorf("%s View at 1,000 blocks: %.0f allocs/op, budget %.0f", c.name, allocs, c.most)
		}
		sameWork(t, c.name+" View", m, historyModel(c.o, 50))
		keepsLines(t, c.name+" View", m)
	}
}
