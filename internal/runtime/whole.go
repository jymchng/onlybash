package runtime

// The whole conversation: the messages, with those that a summary stands for
// in its place. /rewind goes by it, so that it can go back before a summary,
// also one of /compact or of a full context (card #457).

import (
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// maxSummarized is how much of the summarized messages is kept, in bytes. The
// oldest go first.
var maxSummarized = 32 << 20

// WholeEntry is a message of the whole conversation.
type WholeEntry struct {
	TranscriptEntry
	// At is where the message, or the summary it is under, is in the
	// transcript.
	At         int  `json:"-"`
	Summarized bool `json:"summarized,omitempty"`
}

// summaryOf is the index in list of what the entry is the summary of, or -1.
func summaryOf(list []summarized, e *TranscriptEntry) int {
	if !IsSummary(e.Content) && !IsPartSummary(e.Content) {
		return -1
	}
	found := -1
	for i := len(list) - 1; i >= 0; i-- {
		if s := list[i].Summary; s == "" || !strings.HasPrefix(e.Content, s) {
			continue
		}
		if list[i].At.Equal(e.Timestamp) {
			return i // two summaries can have the same words
		}
		if found < 0 {
			found = i // kept by an older version
		}
	}
	return found
}

// WholeConversation puts the kept messages in the place of their summaries.
func WholeConversation(tr *Transcript) ([]WholeEntry, error) {
	list, err := readSummarized(tr)
	if err != nil {
		return nil, err
	}
	var out []WholeEntry
	for i, e := range tr.Entries() {
		out = appendWhole(out, list, e, i, false)
	}
	return out, nil
}

// appendWhole adds an entry, or what it is the summary of. A summary can
// only be of older ones, which stand before it in list.
func appendWhole(out []WholeEntry, list []summarized, e TranscriptEntry, at int, inside bool) []WholeEntry {
	k := summaryOf(list, &e)
	if k < 0 {
		return append(out, WholeEntry{TranscriptEntry: e, At: at, Summarized: inside})
	}
	for _, old := range list[k].Entries {
		out = appendWhole(out, list[:k], old, at, true)
	}
	return out
}

// wholeUpTo is the transcript that ends before message n of the whole
// conversation. A summary stays unless n is one of its messages: then its
// messages before n take its place.
func wholeUpTo(entries []TranscriptEntry, list []summarized, n int) []TranscriptEntry {
	for i := range entries {
		if n == 0 {
			return entries[:i:i]
		}
		k, size := summaryOf(list, &entries[i]), 1
		if k >= 0 {
			size = len(appendWhole(nil, list, entries[i], 0, false))
		}
		if n < size {
			return append(entries[:i:i], wholeUpTo(list[k].Entries, list[:k], n)...)
		}
		n -= size
	}
	return entries
}

// CutConversation ends the conversation before message n of the whole one,
// for /rewind, and puts the todo list back to what it was there.
func CutConversation(tr *Transcript, n int) error {
	list, err := readSummarized(tr)
	if err != nil {
		return err
	}
	whole, err := WholeConversation(tr)
	if err != nil {
		return err
	}
	if n < 0 || n > len(whole) {
		return errs.Errorf("the conversation has no message %d", n)
	}
	entries := make([]TranscriptEntry, len(whole))
	for i := range whole {
		entries[i] = whole[i].TranscriptEntry
	}
	todos, changed := todosAt(entries, n)
	if err := tr.Replace(wholeUpTo(tr.Entries(), list, n)); err != nil {
		return errs.Errorf("save transcript: %w", err)
	}
	if n < len(whole) && whole[n].Summarized {
		// The entries have moved, as after a summary.
		forgetTurnNotes(tr)
	}
	if !changed {
		return nil
	}
	return saveTodos(filepath.Join(filepath.Dir(tr.Path()), "todo.json"), todos)
}

// stillThere are the items of list that the entries lead to: the others were
// rewound away.
func stillThere(list []summarized, entries []TranscriptEntry) []summarized {
	used := map[int]bool{}
	var walk func(list []summarized, entries []TranscriptEntry)
	walk = func(list []summarized, entries []TranscriptEntry) {
		for i := range entries {
			if k := summaryOf(list, &entries[i]); k >= 0 && !used[k] {
				used[k] = true
				walk(list[:k], list[k].Entries)
			}
		}
	}
	walk(list, entries)
	var out []summarized
	for i := range list {
		if used[i] {
			out = append(out, list[i])
		}
	}
	return out
}
