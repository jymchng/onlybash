package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// A long conversation is not drawn while a key or a new size waits.
func TestLongTranscriptIsDrawnAside(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height, m.sessionID = 100, 30, "s"
	entries := make([]map[string]any, 1000)
	for i := range entries {
		entries[i] = map[string]any{"role": "assistant", "content": fmt.Sprintf("answer %d %s", i, strings.Repeat("with words ", 30))}
	}
	m.openTranscript()
	lay := m.layEntries()
	next, _ := m.Update(transcriptMsg{view: m.transcript, entries: entries, laid: lay(entries)})
	m = next.(model)
	drawn := func() *cachedEntry { return m.transcript.laid[500].steps[0].text }
	was := drawn()
	if was.lines != nil || was.raw != "" {
		t.Error("an entry keeps its text more than once")
	}
	if _ = m.View(); drawn() != was {
		t.Error("what was drawn aside is drawn again")
	}
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m = next.(model)
	if _ = m.View(); drawn() != was || !m.transcript.laying {
		t.Fatal("a new size waits for all entries")
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 50, Height: 30}) // and another before they are there
	m = next.(model)
	for range 2 {
		msg := laidIn(t, cmd)
		next, cmd = m.Update(msg)
		m = next.(model)
		_ = m.View()
	}
	if m.transcript.laying || m.transcript.width != m.flowCells()&^slideBit {
		t.Error("the lines are not for the width of now")
	}
	anew := &transcriptView{width: m.transcript.width, entries: entries}
	if anew.lay(&m); !slices.Equal(anew.lines, m.transcript.lines) {
		t.Error("the lines are not those of a new view")
	}
}

// Only the view has the list of all lines: 16 bytes for each, however short.
func TestTranscriptDrawnAsideHasNoLines(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	entries := []map[string]any{{"role": "user", "content": "one"}, {"role": "assistant", "content": "two\nthree"}}
	aside := &transcriptView{aside: true, width: 100, entries: entries}
	aside.lay(&m)
	if len(aside.lines) != 0 || len(aside.laid) != len(entries) {
		t.Fatalf("%d lines, %d entries", len(aside.lines), len(aside.laid))
	}
	view, anew := &transcriptView{width: 100, entries: entries, laid: aside.laid}, &transcriptView{width: 100, entries: entries}
	view.lay(&m)
	anew.lay(&m)
	if len(view.lines) == 0 || !slices.Equal(view.lines, anew.lines) {
		t.Errorf("from what was drawn aside: %q\nanew: %q", view.lines, anew.lines)
	}
}

// What is drawn for a view stops when the view closes.
func TestClosedTranscriptIsNotDrawn(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	entries := make([]map[string]any, 1000)
	for i := range entries {
		entries[i] = map[string]any{"role": "assistant", "content": fmt.Sprintf("answer %d", i)}
	}
	m.openTranscript()
	lay := m.layEntries()
	if n := len(lay(entries)); n != len(entries) {
		t.Fatalf("open: %d were drawn", n)
	}
	m.closeTranscript()
	if n := len(lay(entries)); n != 0 {
		t.Errorf("closed: %d were drawn", n)
	}
}

// Nor is it read to its end.
func TestClosedTranscriptIsNotRead(t *testing.T) {
	asked, ended := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"entries":[{"role":"user","content":"one"}`)
		w.(http.Flusher).Flush()
		close(asked)
		<-r.Context().Done()
		close(ended)
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height, m.sessionID = 100, 30, "s"
	read := m.openTranscript()
	came := make(chan tea.Msg, 1)
	go func() { came <- read() }()
	<-asked
	m.closeTranscript()
	for _, what := range []func() bool{
		func() bool { <-ended; return true },
		func() bool { return (<-came).(transcriptMsg).err != nil },
	} {
		done := make(chan bool, 1)
		go func() { done <- what() }()
		select {
		case ok := <-done:
			if !ok {
				t.Error("it was read as if it were whole")
			}
		case <-time.After(20 * time.Second):
			t.Fatal("it is still being read")
		}
	}
}

// laidIn runs the commands of cmd until one has drawn the entries.
func laidIn(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	found := make(chan tea.Msg, 1)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				go run(c)
			}
		case transcriptLaidMsg:
			found <- msg
		}
	}
	go run(cmd)
	select {
	case msg := <-found:
		return msg
	case <-time.After(time.Minute):
		t.Fatal("nothing draws the entries")
		return nil
	}
}

// A conversation that is read again looks as if it were read for the first
// time, and only what is new in it is drawn.
func TestTranscriptDrawsWhatIsNew(t *testing.T) {
	var raw []string
	for i := range 60 {
		at := fmt.Sprintf(`"timestamp":"2026-12-01T10:%02d:00Z"`, i)
		raw = append(raw,
			fmt.Sprintf(`{"role":"user","content":"question %d",%s}`, i, at),
			fmt.Sprintf(`{"role":"assistant","content":"","model":"alpha","tool_calls":[{"id":"c%d","name":"bash","arguments":"{\"command\":\"ls\"}"}],%s}`, i, at),
			fmt.Sprintf(`{"role":"tool","tool_call_id":"c%d","name":"bash","content":"one\ntwo","timestamp":"2026-12-01T10:%02d:00Z"}`, i, i),
			fmt.Sprintf(`{"role":"assistant","content":"**answer** %d\n\n| a | b |\n|---|---|\n| 1 | 2 |","model":"alpha",%s}`, i, at),
			`{"role":"tool","tool_call_id":"lost","name":"bash","content":"a result without its call"}`)
	}
	read := func(n int) (out []map[string]any) {
		for _, r := range raw[:n] {
			var en map[string]any
			if err := json.Unmarshal([]byte(r), &en); err != nil {
				t.Fatal(err)
			}
			out = append(out, en)
		}
		return out
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	view := &transcriptView{width: 90}
	for n := 1; n <= len(raw); n++ {
		before := view.laid
		view.entries = read(n)
		view.lay(&m)
		anew := &transcriptView{width: 90, entries: view.entries}
		anew.lay(&m)
		if !slices.Equal(view.lines, anew.lines) || !slices.Equal(view.prompts, anew.prompts) {
			t.Fatalf("after %d entries:\n%q\nand not\n%q", n, view.lines, anew.lines)
		}
		drawn := 0
		for i, l := range view.laid {
			if len(l.steps) > 0 && (i >= len(before) || len(before[i].steps) == 0 || &before[i].steps[0] != &l.steps[0]) {
				drawn++
			}
		}
		if drawn > 2 {
			t.Fatalf("entry %d: %d were drawn, at most itself and its call", n, drawn)
		}
	}
	view.width = 60
	view.lay(&m)
	anew := &transcriptView{width: 60, entries: view.entries}
	if anew.lay(&m); !slices.Equal(view.lines, anew.lines) {
		t.Error("another width shows the old lines")
	}
}
