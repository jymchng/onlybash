package tui

import "reflect"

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
