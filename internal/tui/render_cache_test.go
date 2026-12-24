package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// TestRenderCacheMatchesLegacy checks the incremental renderer produces
// byte-identical output to the legacy full-body render across appends,
// edits, width changes, tool-group expansion and error expansion.
func TestRenderCacheMatchesLegacy(t *testing.T) {
	t.Parallel()
	o := Options{Plain: true, Workspace: "/tmp/ws", Model: "m", Version: "v1.0.0", Mode: "auto"}
	m := newModel(o)
	m.width, m.height = 100, 40
	m.history = nil
	m.history = append(m.history, headerMarker)
	m.history = append(m.history, RenderUserTurn(&o, wrapPrompt("hello there", m.contentWidth())))
	m.history = append(m.history, RenderAssistant(&o, strings.Repeat("answer text ", 12), m.contentWidth()))
	m.history = append(m.history, RenderTool(&o, "bash", "echo hi"))
	m.history = append(m.history, RenderToolResult(&o, "hi", nil))

	check := func(name string) {
		t.Helper()
		want := legacyConversationBody(m)
		got, ok := m.cachedHistoryBody()
		if !ok {
			t.Fatalf("%s: cache fell back", name)
		}
		if got != legacyHistoryBody(&m) {
			t.Fatalf("%s: cached body differs\n got %q\nwant %q", name, got, legacyHistoryBody(&m))
		}
		if body, ok := m.conversationBodyCached(); ok && body != want {
			t.Fatalf("%s: conversation body differs\n got %q\nwant %q", name, body, want)
		}
		wantLines := strings.Split(strings.TrimRight(want, "\n"), "\n")
		gotLines, ok := m.conversationLines()
		if !ok {
			t.Fatalf("%s: conversationLines fell back", name)
		}
		if strings.Join(gotLines, "\n") != strings.Join(wantLines, "\n") {
			t.Fatalf("%s: lines differ: got %q want %q", name, gotLines, wantLines)
		}
	}
	check("initial")
	m.history = append(m.history, RenderAssistant(&o, "more output", m.contentWidth()))
	check("append")
	m.history[len(m.history)-1] = RenderAssistant(&o, "edited output", m.contentWidth())
	check("edit")
	m.width = 60
	check("width change")
	m.expandTools = true
	m.history = append(m.history, toolGroupMarker("g1"))
	m.toolGroups = map[string]*toolGroup{"g1": {acts: []*toolGroupAct{
		{name: "bash", command: "echo one", head: RenderTool(&o, "bash", "echo one"), block: RenderToolResult(&o, "one", nil), done: true},
		{name: "bash", command: "echo two", head: RenderTool(&o, "bash", "echo two"), block: RenderToolResult(&o, "two", nil), done: true},
	}}}
	check("tool group expanded")
	m.expandTools = false
	check("tool group collapsed")
	m.history = append(m.history, errMarker(1))
	m.errTexts[1] = strings.Repeat("error line\n", 14)
	check("error folded")
	m.expandedErrs[1] = true
	check("error expanded")
	m.expandedErrs[1] = false
	check("error folded again")
	m.running = true
	m.answer = "streaming tail"
	check("streaming answer")
	m.running = false
	m.answer = ""
	check("tail cleared")
	m.history = m.history[:2]
	check("truncated")
}

// S34-6: a View with an active search highlights only the visible window and
// leaves the cached flat lines untouched.
func TestSearchViewDoesNotMutateCache(t *testing.T) {
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prevProfile)
	o := plainOpts()
	m := newModel(o)
	m.width, m.height = 100, 30
	m.history = nil
	m.history = append(m.history, headerMarker)
	m.history = append(m.history, RenderUserTurn(&o, wrapPrompt("hello there", m.contentWidth())))
	m.history = append(m.history, RenderAssistant(&o, strings.Repeat("answer text ", 40), m.contentWidth()))
	m.history = append(m.history, RenderTool(&o, "bash", "echo hi"))
	m.history = append(m.history, RenderToolResult(&o, "hi", nil))
	// A theme, so highlighting actually styles (plain output is a no-op).
	m.plain = false
	m.styles = newStyles(false)
	_ = m.View() // warm the cache, as a running TUI has
	flat := append([]string(nil), m.rc.flat...)
	lines, ok := m.conversationLines()
	if !ok || len(lines) == 0 {
		t.Fatalf("conversationLines: ok=%v lines=%d", ok, len(lines))
	}
	linesCopy := append([]string(nil), lines...)
	before := m.bodyView(20, "")

	m.find = &searchState{active: true, query: "answer"}
	m.recomputeSearchLines(lines)
	if len(m.find.matches) == 0 {
		t.Fatal("the query matches nothing, the test would be vacuous")
	}
	after := m.bodyView(20, "")
	if after == before {
		t.Fatal("the visible window was not highlighted")
	}
	if stripANSI(after) != stripANSI(before) {
		t.Fatalf("highlighting changed the visible text:\n got %q\nwant %q", stripANSI(after), stripANSI(before))
	}
	_ = m.View()

	afterLines, ok := m.conversationLines()
	if !ok {
		t.Fatal("conversationLines fell back after the search View")
	}
	if strings.Join(afterLines, "\n") != strings.Join(linesCopy, "\n") {
		t.Fatalf("the search View changed the drawn lines:\n got %q\nwant %q", afterLines, linesCopy)
	}
	if strings.Join(m.rc.flat, "\n") != strings.Join(flat, "\n") {
		t.Fatalf("the search View changed the cached flat lines:\n got %q\nwant %q", m.rc.flat, flat)
	}
}

// TestConversationLinesWithQueueAndTail checks queued prompts and live shells
// append to the history the same way the joined string did.
func TestConversationLinesWithQueueAndTail(t *testing.T) {
	t.Parallel()
	o := Options{Plain: true, Workspace: "/tmp/ws", Model: "m", Mode: "auto"}
	m := newModel(o)
	m.width, m.height = 100, 40
	m.history = []string{headerMarker, RenderAssistant(&o, "done", 100)}
	m.queued = []string{"next prompt", "another one"}
	m.shellRunning = true
	m.running = true
	m.fgShell = "sleep 1"
	m.answer = "partial"
	want := strings.Split(strings.TrimRight(legacyConversationBody(m), "\n"), "\n")
	got, ok := m.conversationLines()
	if !ok {
		t.Fatal("conversationLines fell back")
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines differ:\n got %q\nwant %q", got, want)
	}
}
