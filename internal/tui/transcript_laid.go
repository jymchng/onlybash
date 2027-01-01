package tui

import (
	"reflect"

	tea "github.com/charmbracelet/bubbletea"
)

// laidEntry is what the transcript view drew of an entry. While a turn runs
// the view reads the conversation again and again; only what is new in it is
// laid out then (card #513: 5,000 messages took a second each time).
type laidEntry struct {
	en      map[string]any
	width   int
	shown   bool             // a tool's result that stands at its call
	results []map[string]any // of its calls
	shows   []string         // the calls whose results stand here
	steps   []laidStep
}

// laidStep is a text; none is for "as if a blank line stood here".
type laidStep struct {
	text   *cachedEntry
	prompt bool
	gap    bool // only where no blank line is
}

// uses notes what the entry's look depends on besides itself.
func (l *laidEntry) uses(results map[string]map[string]any, done map[string]bool) {
	if str(l.en["role"]) == "tool" {
		l.shown = done[str(l.en["tool_call_id"])]
	}
	calls, _ := l.en["tool_calls"].([]any)
	for _, c := range calls {
		call, _ := c.(map[string]any)
		id := str(call["id"])
		if r := results[id]; r != nil && id != "" && !done[id] {
			l.results, l.shows = append(l.results, r), append(l.shows, id)
		}
	}
}

func (l *laidEntry) same(now *laidEntry) bool {
	return l.width == now.width && l.shown == now.shown && reflect.DeepEqual(l.en, now.en) &&
		reflect.DeepEqual(l.shows, now.shows) && reflect.DeepEqual(l.results, now.results)
}

// layEntries returns what draws entries for the window as it is, for a
// goroutine of its own: a long conversation takes seconds, and keys wait for
// what the model does.
func (m *model) layEntries() func(entries []map[string]any) []laidEntry {
	own := m.copied()
	own.transcript, own.rc, own.whole, own.expandTools = nil, nil, true, true
	own.viewKey, own.view, own.errTexts, own.errTimes = "", nil, nil, nil // lay adds the errors
	t := &transcriptView{ctx: m.transcript.ctx, aside: true, width: m.flowCells() &^ slideBit, laid: m.transcript.laid}
	return func(entries []map[string]any) []laidEntry {
		t.entries = entries
		t.lay(own)
		return t.laid
	}
}

type transcriptLaidMsg struct {
	view  *transcriptView
	laid  []laidEntry
	width int
}

// manyEntries are too many to draw while a window changes its size.
const manyEntries = 200

// relayTranscript draws a long conversation for a new width. Until it has, the
// lines stay as they are.
func (m *model) relayTranscript() tea.Cmd {
	t := m.transcript
	if !t.loaded || t.laying || t.lines == nil || len(t.entries) < manyEntries || t.width == m.flowCells()&^slideBit {
		return nil
	}
	t.laying = true
	lay, entries, width := m.layEntries(), t.entries, m.flowCells()&^slideBit
	return func() tea.Msg { return transcriptLaidMsg{t, lay(entries), width} }
}

func (m *model) transcriptLaid(msg transcriptLaidMsg) {
	t := msg.view
	t.laying, t.laid = false, msg.laid
	if msg.width == m.flowCells()&^slideBit {
		t.lines = nil // else relayTranscript draws them for the width of now
	}
}
