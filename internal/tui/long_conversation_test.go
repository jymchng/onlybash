package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #176: typing, streaming and scrolling cost the same however long the
// conversation is.

const longAnswer = "The parser drops the last field.\n\n| field | kept | why |\n| --- | --- | --- |\n| name | yes | it is first |\n| size | no | the loop ends early |\n\n```go\nfor i := 0; i < len(fields); i++ {\n\tout = append(out, fields[i])\n}\n```\n\nRun the tests again to see that it holds, then look at the caller too.\n"

// longEvents is one turn as the daemon streams it: a call with long output,
// text, three calls in a row (they fold into one row) and an answer.
func longEvents(n int) []*core.Event {
	task := fmt.Sprintf("t%d", n)
	var evs []*core.Event
	add := func(typ string, data map[string]any) {
		evs = append(evs, &core.Event{ID: task, TaskID: task, Seq: int64(len(evs) + 1), Type: typ, Data: data})
	}
	var output []any
	for i := 0; i < 8; i++ {
		output = append(output, fmt.Sprintf("internal/parse/fields.go:%d: out = append(out, fields[i]) // %d", i, n))
	}
	add("turn.start", map[string]any{"turn": 1.0})
	for c := 0; c < 4; c++ {
		if c == 1 {
			add("model.delta", map[string]any{"text": "Now the callers.\n\n- one in `main.go`\n- one in **the tests**\n"})
		}
		id := fmt.Sprintf("%sc%d", task, c)
		add("tool.start", map[string]any{"tool": "bash", "name": "bash", "tool_call_id": id, "command": fmt.Sprintf("grep -rn fields ./internal/%d", n)})
		add("tool.end", map[string]any{"tool": "bash", "tool_call_id": id, "summary": "8 of 60 lines", "output": output, "more": 52.0})
	}
	add("model.delta", map[string]any{"text": longAnswer})
	add("task.completed", map[string]any{"tokens": 15000.0, "elapsed_ms": 6000.0})
	return evs
}

// longConversation is a conversation of n entries (ten a turn: the prompt,
// four calls, their results and the answer) that went through the client's
// own event handling, drawn once.
func longConversation(o Options, n int) model {
	m := newModel(o)
	m.width, m.height = 120, 40
	for i := 0; i < n/10; i++ {
		m.addPrompt(fmt.Sprintf("why does case %d lose a field?", i))
		m.startTurn()
		for _, ev := range longEvents(i) {
			next, _ := m.handleEvent(ev)
			m = next.(model)
			if ev.Type == "task.completed" {
				m.finishTurn(ev, &client.TaskResult{Output: longAnswer}, nil)
			}
		}
	}
	_ = m.View()
	return m
}

type longStep struct {
	name string
	prep func(m *model)
	msg  func(i int) tea.Msg
}

func delta(int) tea.Msg {
	return eventMsg{ev: &core.Event{Type: "model.delta", Data: map[string]any{"text": ""}}}
}

func streaming(m *model) {
	m.startTurn()
	m.answer = "The first part of the answer.\n"
}

var longSteps = []longStep{
	{"key", nil, func(i int) tea.Msg {
		if i%2 == 1 {
			return tea.KeyMsg{Type: tea.KeyBackspace}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	}},
	{"key in vim's INSERT mode", func(m *model) { m.setEditorMode("vim") }, func(i int) tea.Msg {
		if i%2 == 1 {
			return tea.KeyMsg{Type: tea.KeyBackspace}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	}},
	{"key in vim's NORMAL mode", func(m *model) {
		m.setEditorMode("vim")
		m.setComposed("some words to move over")
		m.vim.mode = vimNormal
	}, func(i int) tea.Msg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("bw"[i%2 : i%2+1])} }},
	{"key in a prompt of several long lines", func(m *model) {
		m.setComposed(strings.Repeat(strings.Repeat("some words that wrap ", 20)+"\n", 5))
		m.rowUp()
	}, func(i int) tea.Msg {
		if i%2 == 1 {
			return tea.KeyMsg{Type: tea.KeyBackspace}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	}},
	{"key while streaming", streaming, func(i int) tea.Msg {
		if i%2 == 1 {
			return tea.KeyMsg{Type: tea.KeyBackspace}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	}},
	{"streamed piece", streaming, delta},
	{"streamed piece scrolled up", func(m *model) { streaming(m); m.scroll = 20 }, delta},
	{"scroll", func(m *model) { m.scroll = 30 }, func(i int) tea.Msg {
		b := tea.MouseButtonWheelUp
		if i%2 == 1 {
			b = tea.MouseButtonWheelDown
		}
		return tea.MouseMsg{Button: b, Action: tea.MouseActionPress}
	}},
	{"tool row", func(m *model) { m.startTurn() }, func(i int) tea.Msg {
		typ := "tool.start"
		data := map[string]any{"tool": "bash", "tool_call_id": fmt.Sprint("x", i/2), "command": "ls"}
		if i%2 == 1 {
			typ, data["summary"] = "tool.end", "ok"
		}
		return eventMsg{ev: &core.Event{Type: typ, Data: data}}
	}},
	{"resize", nil, func(i int) tea.Msg { return tea.WindowSizeMsg{Width: 119 + i%2, Height: 40} }},
}

// BenchmarkLongConversation is one step and the frame drawn after it. B/op and
// allocs/op do not depend on the clock.
func BenchmarkLongConversation(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		base := longConversation(styledOpts(), n)
		runtime.GC()
		runtime.ReadMemStats(&after)
		held := float64(after.HeapAlloc) - float64(before.HeapAlloc)
		for _, s := range longSteps {
			b.Run(fmt.Sprintf("%s/entries=%d", strings.ReplaceAll(s.name, " ", "_"), n), func(b *testing.B) {
				m := base
				m.rc = &renderCache{}
				m.history = append([]string(nil), base.history...)
				if s.prep != nil {
					s.prep(&m)
				}
				_ = m.View()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					next, _ := m.Update(s.msg(i))
					m = next.(model)
					_ = m.View()
				}
				b.ReportMetric(held/1e6, "held-MB")
			})
		}
	}
}

// TestLongConversationWorkDoesNotGrow counts bytes allocated, not time: a
// step and its frame cost the same after 200 and after 4,000 entries.
func TestLongConversationWorkDoesNotGrow(t *testing.T) {
	small, large := longConversation(styledOpts(), 200), longConversation(styledOpts(), 4000)
	work := func(m model, s longStep) float64 {
		if s.prep != nil {
			s.prep(&m)
		}
		i := 0
		step := func() {
			next, _ := m.Update(s.msg(i))
			m = next.(model)
			_ = m.View()
			i++
		}
		for i < 4 { // the line list grows once to take the tail
			step()
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i < 24 {
			step()
		}
		runtime.ReadMemStats(&after)
		return float64(after.TotalAlloc-before.TotalAlloc) / 20
	}
	for _, s := range longSteps {
		if s.name == "resize" {
			continue // every folded row is drawn again for the new width
		}
		if a, b := work(small, s), work(large, s); b > a*1.5+16<<10 {
			t.Errorf("%s: %.0f bytes a step after 200 entries, %.0f after 4,000", s.name, a, b)
		}
	}
}

// TestLinesMatchJoinedBody holds the line cache to the text it stands for,
// through what changes a conversation in place, in the main view and in an
// agent's.
func TestLinesMatchJoinedBody(t *testing.T) {
	m := longConversation(styledOpts(), 60)
	check := func(name string) {
		t.Helper()
		want := strings.Split(strings.TrimRight(legacyConversationBody(m), "\n"), "\n")
		lines, ok := m.conversationLines()
		if !ok {
			t.Fatalf("%s: no lines", name)
		}
		if strings.Join(lines, "\n") != strings.Join(want, "\n") {
			t.Fatalf("%s: lines differ:\n got %q\nwant %q", name, lines, want)
		}
	}
	event := func(typ string, data map[string]any) {
		next, _ := m.handleEvent(&core.Event{Type: typ, Data: data})
		m = next.(model)
	}
	check("start")
	m.queued = []string{"and then this"}
	check("queued after a blank line")
	m.startTurn()
	event("model.delta", map[string]any{"text": "One moment.\n\n"})
	check("answer and queue")
	m.queued = nil
	for i := range 3 {
		id := fmt.Sprint("late", i)
		event("tool.start", map[string]any{"tool": "bash", "tool_call_id": id, "command": "ls"})
		check("tool started")
		event("tool.end", map[string]any{"tool": "bash", "tool_call_id": id, "summary": "Error: Exit code 1", "is_error": i == 1})
		check("tool ended")
	}
	event("tool.start", map[string]any{"tool": "task", "tool_call_id": "a", "arguments": `{"description":"look"}`})
	check("agent row")
	event("subagent.progress", map[string]any{"tool_call_id": "a", "tool": "bash", "command": "ls", "tool_uses": 1.0})
	check("agent progress")
	event("subagent.finished", map[string]any{"tool_call_id": "a", "elapsed_ms": 9000.0})
	check("agent finished")
	event("subagent.finished", map[string]any{"tool_call_id": "a", "elapsed_ms": 9000.0, "tokens": 5000.0})
	check("agent tokens")
	m.history = append(m.history, m.errorLine(strings.Repeat("it broke ", 300)))
	check("error")
	m.expandedErrs[m.errNext] = true
	check("error expanded")
	m.expandTools = true
	check("tools expanded")
	m.expandTools, m.width = false, 60
	check("narrow")
	m.history[4] = "edited\n"
	check("an entry in the middle changed")
	m.history = append(m.history[:len(m.history)-3], "no newline")
	check("shorter, without a last newline")
	m.answer = "after it"
	check("a tail on an unfinished line")
	m.answer = ""
	check("without the tail")
	m.history = nil
	m.queued = []string{"only this"}
	check("empty with a queue")

	turns := []replayTask{
		{ID: "t0", Input: "go", State: core.TaskCompleted, Events: longEvents(0), Output: longAnswer},
		{ID: "t1", Input: "more", State: core.TaskRunning, Events: longEvents(1)[:12]},
	}
	v := agentModel(subagentEntry{TaskID: "t0", AgentID: "agt_x", SessionID: "ses_x", State: core.TaskRunning, Name: "x"})
	v.viewKey, v.view = "t0", &agentView{loading: true}
	for i, tasks := range [][]replayTask{{{ID: "t0", Input: core.WakeAgentInput, State: core.TaskRunning}}, turns[:1], turns} {
		v = update(t, v, agentViewMsg{key: "t0", tasks: tasks, width: v.width})
		for _, note := range []string{"", "a note\n"} {
			v.viewNotes = []string{note}
			want := strings.Split(strings.TrimRight(v.agentViewSpaced(v.contentWidth()), "\n"), "\n")
			lines, ok := v.agentViewLines()
			if !ok || strings.Join(lines, "\n") != strings.Join(want, "\n") {
				t.Fatalf("agent view, load %d, note %q: ok=%v lines differ:\n got %q\nwant %q", i, note, ok, lines, want)
			}
		}
	}
}

// countingWriter counts what a program sends to the terminal.
type countingWriter struct{ n atomic.Int64 }

func (w *countingWriter) Write(p []byte) (int, error) { w.n.Add(int64(len(p))); return len(p), nil }

// BenchmarkLongConversationBytes sends each step to a real program and counts
// the bytes its renderer writes for it.
func BenchmarkLongConversationBytes(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		base := longConversation(styledOpts(), n)
		for _, s := range longSteps {
			b.Run(fmt.Sprintf("%s/entries=%d", strings.ReplaceAll(s.name, " ", "_"), n), func(b *testing.B) {
				m := base
				m.rc = &renderCache{}
				m.history = append([]string(nil), base.history...)
				if s.prep != nil {
					s.prep(&m)
				}
				m.animScheduled = true // no spinner frames between the steps
				var w countingWriter
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithOutput(&w), tea.WithInput(nil), tea.WithoutSignals())
				done := make(chan struct{})
				go func() { _, _ = p.Run(); close(done) }()
				p.Send(tea.WindowSizeMsg{Width: 120, Height: 40})
				time.Sleep(300 * time.Millisecond)
				start := w.n.Load()
				for i := 0; i < b.N; i++ {
					p.Send(s.msg(i))
					time.Sleep(100 * time.Millisecond)
				}
				b.ReportMetric(float64(w.n.Load()-start)/float64(b.N), "tty-B/op")
				cancel()
				<-done
			})
		}
	}
}

// BenchmarkResumeConversation draws the entries a resume loads: the newest
// 200, then, scrolling to the top, all the others window by window.
func BenchmarkResumeConversation(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		entries := make([]map[string]any, 0, n)
		for i := 0; len(entries) < n; i++ {
			entries = append(entries, map[string]any{"role": "user", "content": fmt.Sprintf("why does case %d lose a field?", i)})
			for c := 0; c < 4; c++ {
				id := fmt.Sprintf("%d-%d", i, c)
				entries = append(entries,
					map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": id, "name": "bash", "arguments": `{"command":"grep -rn fields ."}`}}},
					map[string]any{"role": "tool", "tool_call_id": id, "content": strings.Repeat("internal/parse/fields.go:12: out = append(out, fields[i])\n", 60)})
			}
			entries = append(entries, map[string]any{"role": "assistant", "content": longAnswer})
		}
		open := func() model {
			m := newModel(styledOpts())
			m.width, m.height, m.sessionID = 120, 40, "s"
			tail := entries[max(0, n-ResumeTail):]
			left := n - len(tail)
			m.history = append(m.history, earlierRow(m.styles, left))
			m.earlierAt = len(m.history) - 1
			m.history = append(m.history, renderTranscriptEntries(m.opts, m.styles, tail, m.contentWidth()), "\n")
			m.startEarlier(tail, left)
			_ = m.View()
			return m
		}
		b.Run(fmt.Sprintf("open/entries=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = open()
			}
		})
		b.Run(fmt.Sprintf("to_the_top/entries=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				m := open()
				for m.earlier != nil {
					left := m.earlier.left
					from := max(0, left-EarlierWindow)
					m.applyEarlier(earlierLoadedMsg{session: "s", offset: from, entries: entries[from:left]})
					_ = m.View()
				}
			}
		})
	}
}
