package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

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
