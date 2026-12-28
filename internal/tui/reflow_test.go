package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #252: what is on the screen is laid out again when the window's width
// changes; nothing is cut, and nothing stays broken as it was.

// words is a text of n words no other text has.
func words(name string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s%d ", name, i)
	}
	return strings.TrimSpace(b.String())
}

// everyKind is a conversation with every kind of entry, each longer than the
// window, made by the client's own handlers. The texts it must keep are
// returned.
func everyKind(t *testing.T, o Options, width int) (model, []string) {
	t.Helper()
	var keep []string
	text := func(name string) string {
		s := words(name, 25)
		keep = append(keep, s)
		return s
	}
	o.Workspace = "/home/u/" + strings.Repeat("folder/", 12) + "project"
	o.Warning = text("warning")
	o.History = []map[string]any{
		{"role": "user", "content": text("oldprompt") + "\n\n" + text("oldpromptsecond")},
		{"role": "assistant", "content": text("oldanswer"), "tool_calls": []any{map[string]any{"id": "c1", "name": "bash", "arguments": `{"command":"` + words("oldcall", 40) + `"}`}}},
		{"role": "tool", "tool_call_id": "c1", "content": `{"stdout":"` + text("oldoutput") + `\n` + text("oldtwo") + `","exit_code":0}`},
	}
	m := newModel(o)
	m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 40})
	event := func(typ string, data map[string]any) {
		next, _ := m.handleEvent(&core.Event{TaskID: "t1", Type: typ, Data: data})
		m = *next
	}
	m.addPrompt(text("prompt") + "\n" + text("promptsecond"))
	m.startTurn()
	event("model.delta", map[string]any{"text": text("firstanswer") + "\n\n- " + text("listitem") + "\n"})
	event("tool.start", map[string]any{"tool": "bash", "tool_call_id": "a", "command": words("call", 40)})
	event("tool.end", map[string]any{"tool": "bash", "tool_call_id": "a", "summary": text("summary"), "output": []any{text("output")}, "stderr": []any{text("stderr")}, "more": 3.0})
	event("model.delta", map[string]any{"text": "ok"})
	event("tool.start", map[string]any{"tool": "write", "tool_call_id": "w", "path": "/tmp/" + strings.Repeat("deep/", 30)})
	event("tool.end", map[string]any{"tool": "write", "tool_call_id": "w", "summary": "Error: " + text("blocked"), "is_error": true})
	event("model.delta", map[string]any{"text": "ok"})
	event("tool.start", map[string]any{"tool": "read", "tool_call_id": "r", "path": words("folded", 40)})
	event("tool.end", map[string]any{"tool": "read", "tool_call_id": "r", "summary": "Read 3 lines"})
	event("tool.start", map[string]any{"tool": "task", "tool_call_id": "g", "arguments": `{"description":"` + words("agent", 40) + `"}`})
	event("subagent.finished", map[string]any{"tool_call_id": "g", "elapsed_ms": 9000.0, "state": "FAILED", "error": text("agterr")})
	event("context.compact_failed", map[string]any{"error": text("compact")})
	event("budget.unpriced", map[string]any{"model": text("model"), "max_cost": 1.0})
	event("session.notice_delivered", map[string]any{"name": "demo", "outcome": "completed", "summary": text("notice")})
	m.finishTurn(nil, &client.TaskResult{Output: text("answer") + "\n\n" + strings.Repeat("longword", 30) + "\n\n日本語の長い文章です。" + strings.Repeat("幅が広い文字", 20)}, nil)
	keep = append(keep, strings.Repeat("longword", 30), strings.Repeat("幅が広い文字", 20))
	m.sessionReply("/schedule "+text("command"), text("reply")+"\n  "+text("replysecond"), false)
	m.sessionReply("/x", text("failed"), true)
	m.goalCommand("clear")
	m.history = append(m.history, m.flowReply(text("flow"), false), m.errorLine(words("error", 20)))
	m.history = append(m.history, RenderShellCommand(&m.opts, text("shellcommand")), RenderShellOutput(&m.opts, shellDoneMsg{stdout: text("shellout"), stderr: text("shellerr")}, flowWidth))
	q := []core.Question{{Question: text("question"), Options: []core.QuestionOption{{Label: text("option")}}}}
	m.history = append(m.history, renderAnswered(m.styles, q, map[string]string{q[0].Question: text("chosen")}, flowWidth), renderDeclined(m.styles, q, flowWidth))
	m.flow = &flowState{run: &core.WorkflowRun{ID: "wfr_1"}}
	m.history = append(m.history, m.flowRow(&core.Event{Type: "workflow.phase", Data: map[string]any{"phase": "implement_goal", "goal_index": 0.0, "goal_count": 2.0, "goal_text": text("goal")}}))
	m.flow = nil
	m.queued = []string{text("queued")}
	m.running, m.verb, m.answer = true, "Working", text("streamed")+"\n\n"+text("streamedsecond")
	return m, keep
}

// settleLayout lays out all that is left after a resize.
func settleLayout(t *testing.T, m model) (model, int) {
	t.Helper()
	pieces := 0
	for m.behindCache() != nil {
		if pieces++; pieces > 1000 {
			t.Fatal("the conversation is never laid out")
		}
		m = update(t, m, reflowMsg{})
	}
	return m, pieces
}

// squeeze is text without spaces.
func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, stripANSI(s))
}

// tooWide is the first line of a screen wider than width.
func tooWide(lines []string, width int) string {
	for _, l := range lines {
		if ansi.StringWidth(l) > width {
			return fmt.Sprintf("%d cells: %q", ansi.StringWidth(l), l)
		}
	}
	return ""
}

func TestEveryKindFitsEveryWidth(t *testing.T) {
	for _, o := range []Options{plainOpts(), styledOpts()} {
		for _, first := range []int{100, 40} {
			m, keep := everyKind(t, o, first)
			_ = m.View()
			start := strings.Join(m.displayLines(), "\n")
			for _, width := range []int{100, 60, 40, 23, 60, 131, first} {
				m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 40})
				m, _ = settleLayout(t, m)
				lines := m.displayLines()
				if bad := tooWide(lines, width); bad != "" {
					t.Errorf("drawn at %d, now %d: %s", first, width, bad)
				}
				if bad := tooWide(strings.Split(m.View(), "\n"), width); bad != "" {
					t.Errorf("drawn at %d, now %d, on the screen: %s", first, width, bad)
				}
				got := squeeze(strings.Join(lines, "\n"))
				for _, text := range keep {
					if !strings.Contains(got, squeeze(text)) {
						t.Errorf("drawn at %d, now %d: lost some of %.20q", first, width, text)
					}
				}
				if strings.Contains(strings.Join(lines, "\n"), clipMark) {
					t.Errorf("a mark is drawn")
				}
				fresh := m
				fresh.rc = &renderCache{}
				if strings.Join(fresh.displayLines(), "\n") != strings.Join(lines, "\n") {
					t.Errorf("width %d: laid out again it differs from laid out afresh", width)
				}
				if want := strings.TrimRight(legacyConversationBody(m), "\n"); want != strings.Join(lines, "\n") {
					t.Errorf("width %d: the lines differ from the joined body", width)
				}
			}
			if got := strings.Join(m.displayLines(), "\n"); got != start {
				a, b := strings.Split(start, "\n"), strings.Split(got, "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Errorf("back at %d line %d of the conversation is not what it was:\n%q\n%q", first, i, a[i], b[i])
						break
					}
				}
				t.Errorf("back at %d: %d lines, there were %d", first, len(b), len(a))
			}
		}
	}
}

// A preview is one line that ends in "…", and shows more in a wider window.
func TestPreviewsEndInEllipsis(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 30})
	next, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "a", "command": words("call", 30)}})
	m = *next
	row := func() string {
		for _, l := range m.displayLines() {
			if strings.HasPrefix(l, "● Bash") {
				return l
			}
		}
		return ""
	}
	if got := row(); ansi.StringWidth(got) != 40 || !strings.HasSuffix(got, "…)") {
		t.Fatalf("%q", got)
	}
	m = update(t, m, tea.WindowSizeMsg{Width: 90, Height: 30})
	if got := row(); ansi.StringWidth(got) != 90 || !strings.HasSuffix(got, "…)") {
		t.Fatalf("%q", got)
	}
}

// A prompt's band is as wide as its rows, with its colour on each.
func TestPromptBandFollowsTheWidth(t *testing.T) {
	const fg, bg, reset = "\x1b[38;5;44;48;5;236m", "\x1b[38;5;15;48;5;236m", "\x1b[0m"
	text := fg + "❯ " + reset + bg + "aaaa bbbb cccc " + reset + "\n" + bg + "  dd           " + reset + "\n\nafter"
	want := fg + "❯ " + reset + bg + "aaaa bbbb " + reset + "\n" + bg + "  cccc      " + reset + "\n" + bg + "  dd        " + reset + "\n\nafter"
	if got := layoutText(text, 14); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLayoutText(t *testing.T) {
	const red, reset = "\x1b[31m", "\x1b[0m"
	for _, c := range []struct {
		text  string
		width int
		want  string
	}{
		{"short", 10, "short"},
		{"  ⎿  one two three", 12, "  ⎿  one two\n     three"},
		{"  " + red + "one two three" + reset, 9, "  " + red + "one two" + reset + "\n  " + red + "three" + reset},
		{"a  b    ccccc", 9, "a  b\n  ccccc"},
		{"abcdefghij", 4, "abcd\n  ef\n  gh\n  ij"},
		{"one       ", 4, "one"},
		{"日本語日本語", 5, "日本\n  語\n  日\n  本\n  語"},
		{"x\n\none two\n", 5, "x\n\none\n  two\n"},
		{"abc", 1, "a\nb\nc"},
	} {
		if got := layoutText(c.text, c.width); got != c.want {
			t.Errorf("%q at %d:\n got %q\nwant %q", c.text, c.width, got, c.want)
		}
	}
}

// What is in view stays in view while the window changes and the rest of the
// conversation is laid out.
func TestResizeKeepsTheView(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	for i := range 2000 {
		m.history = append(m.history, RenderAssistant(&m.opts, words(fmt.Sprintf("w%dx", i), 60), flowWidth))
	}
	_ = m.View()
	entry := func() (n int) {
		view := m.bodyView(m.viewportHeight(), "")
		_, _ = fmt.Sscanf(view[strings.Index(view, "w"):], "w%dx", &n)
		return n
	}
	m.scrollBy(m.maxScroll() / 2)
	want := entry()
	for _, width := range []int{60, 40, 100, 33, 120} {
		m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 30})
		if row := m.bodyView(m.viewportHeight(), ""); tooWide(strings.Split(row, "\n"), width) != "" {
			t.Fatalf("width %d: %s", width, tooWide(strings.Split(row, "\n"), width))
		}
		if got := entry(); got != want {
			t.Fatalf("width %d: the view went from entry %d to %d", width, want, got)
		}
		for m.rc.behind {
			m = update(t, m, reflowMsg{})
			if got := entry(); got != want {
				t.Fatalf("width %d, a piece later: the view went from entry %d to %d", width, want, got)
			}
		}
	}
	m.scroll = 0
	m = update(t, m, tea.WindowSizeMsg{Width: 50, Height: 30})
	if view := m.bodyView(m.viewportHeight(), ""); m.scroll != 0 || !strings.Contains(view, "w1999x59") {
		t.Fatalf("the view left the end: %s", view)
	}
}

// A resize lays out what the screen shows; the rest follows in pieces, and
// no key pays for it.
func TestResizeWorkIsForTheScreen(t *testing.T) {
	m := longConversation(styledOpts(), 10000)
	for _, scroll := range []int{0, 5000} {
		m.scroll = scroll
		for _, width := range []int{60, 100} {
			before := m.rc.laid
			m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 40})
			_ = m.View()
			if n := m.rc.laid - before; n == 0 || n > 100 {
				t.Errorf("scrolled up %d, width %d: %d entries laid out before the first frame", scroll, width, n)
			}
			for m.rc.behind {
				before = m.rc.laid
				m = update(t, m, reflowMsg{})
				_ = m.View()
				if n := m.rc.laid - before; n > reflowEntries {
					t.Errorf("a piece of %d entries", n)
				}
			}
			before = m.rc.laid
			m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
			m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 30})
			_ = m.View()
			if n := m.rc.laid - before; n != 0 {
				t.Errorf("a key and a new height laid out %d entries", n)
			}
			if bad := tooWide(m.displayLines(), width); bad != "" {
				t.Error(bad)
			}
		}
	}
}

// The viewed agent's conversation follows the width as the main one does.
func TestAgentViewFollowsTheWidth(t *testing.T) {
	m := agentModel(subagentEntry{TaskID: "t0", AgentID: "agt_x", SessionID: "ses_x", State: core.TaskRunning, Name: "x"})
	m.viewKey, m.view = "t0", &agentView{loading: true}
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	answer := words("answer", 60)
	m = update(t, m, agentViewMsg{key: "t0", tasks: []replayTask{{ID: "t0", Input: words("prompt", 60), State: core.TaskCompleted, Events: longEvents(0), Output: answer}}})
	m.viewNotes = []string{words("note", 60) + "\n"}
	for _, width := range []int{60, 40, 100} {
		m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 30})
		m, _ = settleLayout(t, m)
		lines := m.displayLines()
		if bad := tooWide(lines, width); bad != "" {
			t.Errorf("width %d: %s", width, bad)
		}
		for _, text := range []string{answer, words("prompt", 60), words("note", 60)} {
			if !strings.Contains(squeeze(strings.Join(lines, "\n")), squeeze(text)) {
				t.Errorf("width %d: lost some of %.20q", width, text)
			}
		}
	}
}

// Questions, panels and the lines above the prompt wrap as well.
func TestLowerPartFitsTheWidth(t *testing.T) {
	notice := words("toast", 20)
	option := "Yes, and don't ask again for exactly this command this session " + words("option", 12)
	for name, set := range map[string]func(*model){
		"question": func(m *model) { askHostile(m, option) },
		"notes": func(m *model) {
			m.stashedDraft = []string{"x"}
			m.toast, m.toastUntil = notice, time.Now().Add(time.Hour)
		},
		"tip":         func(m *model) { m.running, m.verb, m.tip = true, "Working", words("tip", 30) },
		"todo":        func(m *model) { m.running, m.todos = true, []todoItem{{Content: words("todo", 30), Status: "pending"}} },
		"settings":    func(m *model) { m.openInfo("Status") },
		"help":        func(m *model) { m.openInfo("Help") },
		"model":       func(m *model) { m.running = false; _ = m.openModelPicker() },
		"autocompact": func(m *model) { m.openAutocompactSheet() },
		"permissions": func(m *model) { m.openPermissions() },
		"hooks":       func(m *model) { _ = m.openHooksSheet() },
		"mcp":         func(m *model) { _ = m.openMCPSheet() },
		"memory":      func(m *model) { m.openMemory() },
		"skills":      func(m *model) { m.openSkillsSheet(nil, []string{words("problem", 30)}) },
	} {
		t.Run(name, func(t *testing.T) {
			for _, width := range []int{100, 60, 40} {
				m := newModel(Options{Out: os.Stdout, Workspace: "/w", Model: "m1"})
				m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 60})
				set(&m)
				view := m.View()
				if bad := tooWide(strings.Split(view, "\n"), width); bad != "" {
					t.Errorf("width %d: %s", width, bad)
				}
				want := map[string]string{"question": option, "notes": notice, "tip": words("tip", 30), "todo": words("todo", 30)}[name]
				if !strings.Contains(squeeze(view), squeeze(want)) {
					t.Errorf("width %d: %q is cut in\n%s", width, want, stripANSI(view))
				}
			}
		})
	}
}

// A prompt as tall as the window leaves room for a note that wraps.
func TestLongPromptUnderAWrappedNote(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 20})
	m.input.SetValue(words("draft", 200))
	m.toast, m.toastUntil = words("toast", 20), time.Now().Add(time.Hour)
	if n := strings.Count(strings.TrimRight(m.View(), "\n"), "\n") + 1; n > 20 {
		t.Fatalf("%d rows in a window of 20", n)
	}
}

// The track of the auto-compact window stays with its labels.
func TestAutocompactTrackInANarrowWindow(t *testing.T) {
	m := newModel(plainOpts())
	m.openAutocompactSheet()
	m.autocompact.sel = len(autocompactStops) - 1
	rows := strings.Split(m.renderAutocompactSheet(40), "\n")
	for i, row := range rows {
		if n := strings.Index(row, "▲"); n >= 0 {
			label := rows[i+1]
			if at := ansi.StringWidth(row[:n]); at >= len(label) || !strings.HasPrefix(label[at-1:], stopLabel(autocompactStops[m.autocompact.sel])) {
				t.Fatalf("the mark is at %d over %q", at, label)
			}
			return
		}
	}
	t.Fatal("no mark")
}

// The main conversation behind a viewed agent's is laid out in pieces too.
func TestResizeBehindAnAgentView(t *testing.T) {
	m := longConversation(plainOpts(), 3000)
	_ = m.View()
	m.viewKey, m.view = "t0", &agentView{loading: true}
	m = update(t, m, agentViewMsg{key: "t0", tasks: []replayTask{{ID: "t0", Input: "p", State: core.TaskCompleted, Output: words("answer", 60)}}})
	_ = m.View()
	before := m.rc.laid
	m = update(t, m, tea.WindowSizeMsg{Width: 60, Height: 30})
	if n := m.rc.laid - before; n > 100 {
		t.Errorf("%d entries of the hidden conversation laid out at once", n)
	}
	m = update(t, m, reflowMsg{}) // half done, and back to the main one
	m.viewKey, m.view = "", nil
	m, _ = settleLayout(t, m)
	before = m.rc.laid
	if bad := tooWide(m.displayLines(), 60); bad != "" {
		t.Error(bad)
	}
	if n := m.rc.laid - before; n != 0 {
		t.Errorf("%d entries laid out on the way back", n)
	}
}

// What can be clicked stays clickable under a line that wraps.
func TestClickableRowsUnderAWrappedLine(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 20, 30
	text, spans := m.wrapBottom(words("note", 10)+"\nclick me\n", []footerSpan{{Line: 1, Col: 0, End: 5}})
	if got := strings.Split(text, "\n")[spans[0].Line]; got != "click me" {
		t.Fatalf("the span is on %q", got)
	}
}

// Card #295: what the captures of v0.8.161 showed wrong.

var captureWidths = []int{40, 60, 100, 200, 60, 40}

// A long text without spaces goes on in the next row: streamed, in history,
// after a resize and in a resumed conversation.
func TestLongTextWithoutSpacesIsWhole(t *testing.T) {
	long := `{"duration_ms":12,"stdout":"` + strings.Repeat("abcdefghij", 40) + `","url":"https://example.com/` + strings.Repeat("path/", 30) + `END"}`
	resumed := plainOpts()
	resumed.History = []map[string]any{{"role": "assistant", "content": "The command said: " + long}}
	for name, m := range map[string]model{"live": newModel(plainOpts()), "resumed": newModel(resumed)} {
		if name == "live" {
			m.startTurn()
			m.finishTurn(nil, &client.TaskResult{Output: "The command said: " + long}, nil)
		}
		m.running, m.answer = true, "Again: "+long
		for _, width := range captureWidths {
			m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 30})
			m, _ = settleLayout(t, m)
			lines := m.displayLines()
			if bad := tooWide(lines, width); bad != "" {
				t.Errorf("%s, width %d: %s", name, width, bad)
			}
			if n := strings.Count(squeeze(strings.Join(lines, "\n")), long); n != 2 {
				t.Errorf("%s, width %d: %d of 2 answers are whole", name, width, n)
			}
		}
	}
}

// /context's texts stand beside the picture or under it, never in it.
func TestContextPictureStaysWhole(t *testing.T) {
	for _, o := range []Options{plainOpts(), styledOpts()} {
		m := newModel(o)
		m.ctxUsed, m.ctxLimit = 20_000, 200_000
		m.ctxParts = map[string]int{"system_prompt": 2000, "tools": 6000, "messages": 2000}
		m.contextCommand("")
		for _, width := range captureWidths {
			m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 40})
			rows, beside := 0, false
			lines := m.displayLines()
			for _, l := range lines {
				plain := strings.TrimSpace(stripANSI(l))
				if squares := strings.Count(plain, "⛁") + strings.Count(plain, "⛶"); squares >= 20 {
					rows++
					beside = beside || strings.Contains(plain, "tokens")
				} else if squares > 1 {
					t.Errorf("width %d: a torn row %q", width, plain)
				}
			}
			if rows != 10 || beside != (width >= 100) {
				t.Errorf("width %d: %d rows of squares, texts beside them: %v\n%s", width, rows, beside, stripANSI(strings.Join(lines, "\n")))
			}
			if bad := tooWide(lines, width); bad != "" {
				t.Errorf("width %d: %s", width, bad)
			}
			for _, want := range []string{"System tools: 12.0k (6.0%)", "Free space: 180.0k (90.0%)", "20.0k/200k tokens (10%)"} {
				if !strings.Contains(stripANSI(strings.Join(lines, "\n")), want) {
					t.Errorf("width %d: %q is missing", width, want)
				}
			}
		}
	}
}

// The values in the Settings sheet are whole.
func TestSettingsValuesAreWhole(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for tab, want := range map[string]string{
		"Usage":  "price unknown (this model has none: set modelPricing)",
		"Config": "not restricted (local executor)",
		"Status": "none (no control socket on this server)",
	} {
		for _, width := range captureWidths {
			m := newModel(plainOpts())
			m = update(t, m, tea.WindowSizeMsg{Width: width, Height: 90})
			m.sessionID, m.sockets = "ses_1", map[string]string{"ses_1": ""}
			m.sessTokens = 5
			m.openInfo(tab)
			sheet, _ := m.wrapBottom(m.renderInfoSheet(width), nil)
			if !strings.Contains(squeeze(sheet), squeeze(want)) || strings.Contains(sheet, "…") {
				t.Errorf("%s at %d: %q is cut in\n%s", tab, width, want, sheet)
			}
			if bad := tooWide(strings.Split(sheet, "\n"), width); bad != "" {
				t.Errorf("%s at %d: %s", tab, width, bad)
			}
		}
	}
}

func TestDurationsAreNotNegative(t *testing.T) {
	if a, b := shortDuration(-2*time.Second), flowDuration(-2*time.Second); a != "0s" || b != "0s" {
		t.Fatalf("%q %q", a, b)
	}
}
