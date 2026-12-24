package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// searchModel is a model whose transcript has n lines, the given indexes
// carrying the word "needle".
func searchModel(t *testing.T, n int, matchAt ...int) model {
	t.Helper()
	m := newModel(plainOpts())
	m.width, m.height = 80, 20
	hits := map[int]bool{}
	for _, i := range matchAt {
		hits[i] = true
	}
	lines := make([]string, n)
	for i := range lines {
		if hits[i] {
			lines[i] = fmt.Sprintf("line %d has the needle", i)
		} else {
			lines[i] = fmt.Sprintf("line %d is ordinary text", i)
		}
	}
	m.history = []string{strings.Join(lines, "\n") + "\n"}
	return m
}

// S34-1: matches are found across wrapped lines and in styled text.
func TestSearchMatchesWrappedAndStyled(t *testing.T) {
	o := plainOpts()
	m := newModel(o)
	m.width = 40
	text := strings.Repeat("word ", 24) + "needle" + strings.Repeat(" tail", 10)
	m.history = []string{
		RenderAssistant(&o, text, m.contentWidth()),
		"\x1b[31mstyled Needle here\x1b[0m\n",
	}
	lines := m.searchLines()
	got := searchMatches(lines, "NEEDLE")
	if len(got) != 2 {
		t.Fatalf("matches = %v, want 2 (wrapped and styled): %q", got, lines)
	}
	for _, i := range got {
		if !strings.Contains(strings.ToLower(stripANSI(lines[i])), "needle") {
			t.Fatalf("match line %d does not contain the query: %q", i, lines[i])
		}
	}
	if got[0] == 0 {
		t.Fatalf("the wrapped match should be on a continuation line, not the block's first: %q", lines)
	}
}

// S34-1: case folding works for ASCII and a non-ASCII pair.
func TestSearchCaseFolding(t *testing.T) {
	for _, c := range []struct {
		name  string
		line  string
		query string
		want  bool
	}{
		{"ascii", "An ERROR happened", "error", true},
		{"ascii reverse", "an error happened", "ERROR", true},
		{"no match", "nothing here", "error", false},
		{"greek", "words ΣΟΦΙΑ words", "σοφια", true},
		{"final sigma", "ΟΔΟΣ", "οδος", true},
		{"kelvin", "the \u212a sign", "k", true},
		{"different letter", "abc", "abd", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := len(searchMatches([]string{c.line}, c.query)) == 1
			if got != c.want {
				t.Fatalf("searchMatches(%q, %q) matched = %v, want %v", c.line, c.query, got, c.want)
			}
		})
	}
}

// S34-2: enter centres the match and clamps at both ends; n/N wrap.
func TestSearchJumpCentresAndClamps(t *testing.T) {
	m := searchModel(t, 100, 5, 50, 95)
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("needle"))
	if m.find == nil || len(m.find.matches) != 3 {
		t.Fatalf("matches = %+v, want [5 50 95]", m.find)
	}
	m.scroll = 60 // viewport top = 100-60-12 = 28
	m = update(t, m, keyMsg("enter"))
	// First match at/after line 28 is 50; centred: 100-50-12/2 = 44.
	if m.find.sel != 1 || m.scroll != 44 {
		t.Fatalf("after enter: sel=%d scroll=%d, want sel=1 scroll=44", m.find.sel, m.scroll)
	}
	m = update(t, m, keyMsg("n"))
	if m.find.sel != 2 || m.scroll != 0 { // last match clamps to the bottom
		t.Fatalf("after n: sel=%d scroll=%d, want sel=2 scroll=0", m.find.sel, m.scroll)
	}
	m = update(t, m, keyMsg("n"))
	if m.find.sel != 0 || m.scroll != 88 { // wraps to the first, clamped to maxScroll
		t.Fatalf("after wrapping n: sel=%d scroll=%d, want sel=0 scroll=88", m.find.sel, m.scroll)
	}
	m = update(t, m, keyMsg("N"))
	if m.find.sel != 2 || m.scroll != 0 { // wraps back to the last
		t.Fatalf("after N: sel=%d scroll=%d, want sel=2 scroll=0", m.find.sel, m.scroll)
	}

	// enter clamps at both ends: a match on the first line cannot be centred,
	// nor one on the last.
	m = searchModel(t, 100, 0)
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("needle"), keyMsg("enter"))
	if m.scroll != 88 {
		t.Fatalf("enter on the first line: scroll=%d, want maxScroll 88", m.scroll)
	}
	m = searchModel(t, 100, 99)
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("needle"), keyMsg("enter"))
	if m.scroll != 0 {
		t.Fatalf("enter on the last line: scroll=%d, want 0", m.scroll)
	}
}

// S34-3: esc restores the previous scroll and clears the prompt.
func TestSearchEscRestoresScroll(t *testing.T) {
	m := searchModel(t, 100, 5, 50, 95)
	m.scroll = 7
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("needle"), keyMsg("enter"))
	if m.scroll == 7 {
		t.Fatalf("enter should have jumped away from the saved scroll, still %d", m.scroll)
	}
	m = update(t, m, keyMsg("esc"))
	if m.scroll != 7 {
		t.Fatalf("esc restored scroll %d, want 7", m.scroll)
	}
	if m.find != nil {
		t.Fatalf("esc left the search state: %+v", m.find)
	}
}

// S34-4: no match shows 0/0 and does not move the viewport.
func TestSearchNoMatch(t *testing.T) {
	m := searchModel(t, 100, 50)
	m.scroll = 3
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("zzz"))
	if len(m.find.matches) != 0 {
		t.Fatalf("matches = %v, want none", m.find.matches)
	}
	if m.scroll != 3 {
		t.Fatalf("no-match search moved the viewport to %d", m.scroll)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "0/0") {
		t.Fatalf("prompt does not show 0/0:\n%s", v)
	}
	m = update(t, m, keyMsg("enter"))
	if m.scroll != 3 || m.find == nil || !m.find.active {
		t.Fatalf("enter with no match should keep the prompt and the view: scroll=%d find=%+v", m.scroll, m.find)
	}
}

// S34-5: a streaming answer that grows keeps the match list valid and the
// current match by line content.
func TestSearchFollowsStreamingAnswer(t *testing.T) {
	m := searchModel(t, 20)
	m.width, m.height = 80, 24
	m.running = true
	m.answer = "the stream begins\n"
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("stream"))
	if len(m.find.matches) == 0 {
		t.Fatal("no match in the streaming answer")
	}
	selLine, before := m.find.selLine, len(m.find.matches)
	m = update(t, m, eventMsg{ev: &core.Event{Type: "model.delta", Data: map[string]any{"text": "and more stream text\n"}}})
	if len(m.find.matches) <= before {
		t.Fatalf("matches not recomputed after the answer grew: %d then %d", before, len(m.find.matches))
	}
	if m.find.selLine != selLine {
		t.Fatalf("current match changed content: %q then %q", selLine, m.find.selLine)
	}
	if !strings.Contains(strings.ToLower(m.find.selLine), "stream") {
		t.Fatalf("current match is not a match: %q", m.find.selLine)
	}
}

// The same search covers a viewed agent's transcript, on exactly the lines
// bodyView draws for it.
func TestSearchCoversAgentView(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	m.viewKey = "tsk_agent"
	m.viewEntry = &subagentEntry{TaskID: "tsk_agent", SessionID: "ses_agent", Name: "alpha"}
	m.view = &agentView{entries: []map[string]any{
		{"role": "user", "content": "find the needle please"},
		{"role": "assistant", "content": "the needle is here"},
	}}
	lines := m.searchLines()
	if !strings.Contains(stripANSI(lines[0]), "From main") {
		t.Fatalf("agent view lines do not start with its origin: %q", lines[0])
	}
	if got := searchMatches(lines, "needle"); len(got) != 2 {
		t.Fatalf("matches in the agent view = %v, want 2", got)
	}
}

// A large transcript debounces the recompute: the query updates at once, the
// match list after the tick.
func TestSearchDebouncesLargeTranscript(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a 100k-line transcript")
	}
	m := newModel(plainOpts())
	m.width, m.height = 80, 20
	lines := make([]string, searchDebounceLines+1)
	for i := range lines {
		lines[i] = "ordinary transcript text"
	}
	m.history = []string{strings.Join(lines, "\n") + "\n"}
	cmd := m.openSearch("needle")
	if cmd == nil || !m.find.armed {
		t.Fatalf("large transcript did not arm a debounce tick: %+v", m.find)
	}
	if len(m.find.matches) != 0 {
		t.Fatalf("matches computed before the tick: %v", m.find.matches)
	}
	m = update(t, m, searchTickMsg{gen: m.find.gen})
	if m.find.armed || len(m.find.matches) != 0 {
		t.Fatalf("tick did not settle the search: %+v", m.find)
	}
	// A later query is debounced again, and a stale tick is ignored.
	cmd = m.searchChanged()
	if cmd == nil || !m.find.armed {
		t.Fatalf("second change did not re-arm: %+v", m.find)
	}
	stale := m.find.gen - 1
	m = update(t, m, searchTickMsg{gen: stale})
	if !m.find.armed {
		t.Fatal("a stale tick cleared the newest debounce")
	}
	m = update(t, m, searchTickMsg{gen: m.find.gen})
	if m.find.armed {
		t.Fatal("the newest tick did not clear the debounce")
	}
}

// The prompt shows the query and the match counter, and /search opens the
// same state with the query filled.
func TestSearchPromptAndCommand(t *testing.T) {
	m := searchModel(t, 20, 3, 9)
	m = update(t, m, keyMsg("ctrl+f"), keyMsg("needle"))
	v := stripANSI(m.View())
	if !strings.Contains(v, "⌕ needle") || !strings.Contains(v, "1/2") {
		t.Fatalf("prompt does not show the query and 1/2:\n%s", v)
	}

	m = searchModel(t, 20, 3)
	m.execCommandArgs("/search", "needle")
	if m.find == nil || !m.find.active || m.find.query != "needle" || len(m.find.matches) != 1 {
		t.Fatalf("/search did not open the search with the query: %+v", m.find)
	}
	found := false
	for _, c := range slashCommands {
		found = found || c.Name == "/search"
	}
	if !found {
		t.Fatal("/search is not in the command list")
	}
}

// BenchmarkSearchMatch100k is the acceptance benchmark: matching a 100k-line
// transcript, some lines styled.
func BenchmarkSearchMatch100k(b *testing.B) {
	lines := make([]string, 100_000)
	for i := range lines {
		if i%97 == 0 {
			lines[i] = fmt.Sprintf("\x1b[32mline %d carries the needle\x1b[0m", i)
		} else {
			lines[i] = fmt.Sprintf("line %d is ordinary transcript text", i)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := searchMatches(lines, "needle"); len(got) == 0 {
			b.Fatal("no matches")
		}
	}
}

// BenchmarkView1000Search is a full View of a 1,000-block conversation with a
// search open: only the viewport is highlighted.
func BenchmarkView1000Search(b *testing.B) {
	m := historyModel(plainOpts(), 1000)
	m.find = &searchState{active: true, query: "answer", saved: 0}
	m.recomputeSearchLines(m.searchLines())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = m.View()
	}
}

// TestPerformanceBudgetViewSearch guards the PRD-034 acceptance: a View with
// an active query searches and highlights only what it draws.
func TestPerformanceBudgetViewSearch(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	for name, o := range map[string]Options{"plain": plainOpts(), "styled": styledOpts()} {
		searching := func(blocks int) model {
			m := historyModel(o, blocks)
			m.find = &searchState{active: true, query: "answer", saved: 0}
			m.recomputeSearchLines(m.searchLines())
			return m
		}
		m := searching(1000)
		if allocs := testing.AllocsPerRun(20, func() { _ = m.View() }); name == "plain" && allocs > 150 { // 55 measured
			t.Errorf("View with search at 1,000 blocks: %.0f allocs/op, budget 150", allocs)
		}
		sameWork(t, name+" View with search", m, searching(50))
		keepsLines(t, name+" View with search", m)
		m.find.matches[0] = -1 // a mark: a new search would put the line's number back
		if _ = m.View(); m.find.matches[0] != -1 {
			t.Errorf("%s: a View searched the whole conversation again", name)
		}
	}
}
