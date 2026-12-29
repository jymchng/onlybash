package runtime

// A summary of a part of the conversation, from /rewind: the messages from a
// prompt on, or those before it. The rest stays word for word, and what the
// summary stands for is kept, so that /rewind undo can put it back.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// CompactPart says which part of a transcript a summary replaces.
type CompactPart string

const (
	CompactFrom CompactPart = "from"  // the entry At and all after it
	CompactUpTo CompactPart = "up_to" // all before the entry At
)

// partPreamble opens the message that takes the place of a part.
const partPreamble = "The user had a part of this conversation summarized. The summary below stands where those messages were.\n\n"

// IsPartSummary reports whether a transcript entry's text is the summary of a
// part of the conversation.
func IsPartSummary(content string) bool { return strings.HasPrefix(content, partPreamble) }

// ErrNoSummary: no summary of a part is left in the conversation to undo.
var ErrNoSummary = errors.New("no summary of /rewind is in the conversation")

// bounds are the entries that opts wants summarized.
func (o *CompactOptions) bounds(entries []TranscriptEntry) (from, to int) {
	switch at := min(max(o.At, 0), len(entries)); o.Part {
	case CompactFrom:
		return at, len(entries)
	case CompactUpTo:
		return 0, at
	}
	return 0, keepFrom(entries, o.keepTokens())
}

// partNote tells the summarizer which part it reads, and what stays.
func (o *CompactOptions) partNote(before, after int) string {
	if o.Part == CompactFrom {
		return fmt.Sprintf("\n\nYou see only the later part of the conversation. The %d messages before it stay in place before the summary, word for word.", before)
	}
	return fmt.Sprintf("\n\nYou see only the earlier part of the conversation. The %d messages after it stay in place after the summary, word for word.", after)
}

// summarized is what one summary took the place of.
type summarized struct {
	At      time.Time         `json:"at"`
	Summary string            `json:"summary"` // how its entry begins
	Entries []TranscriptEntry `json:"entries"`
	// Whole: by /compact or a full context. UndoSummary is for the others.
	Whole bool `json:"whole,omitempty"`
}

func summarizedPath(tr *Transcript) string {
	return filepath.Join(filepath.Dir(tr.Path()), "summarized.json")
}

func readSummarized(tr *Transcript) (list []summarized, err error) {
	b, err := os.ReadFile(summarizedPath(tr))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil {
		return nil, errs.Errorf("read the messages that were summarized: %w", err)
	}
	return list, nil
}

func writeSummarized(tr *Transcript, list []summarized) error {
	b, err := json.Marshal(list)
	if err == nil {
		err = writeTranscriptFile(summarizedPath(tr), b)
	}
	if err != nil {
		return errs.Errorf("keep the messages that are summarized: %w", err)
	}
	return nil
}

// keepSummarized saves entries before the summary takes their place. It may
// move the summary's time on: the time tells summaries with the same words
// apart, and a clock can say the same twice.
func keepSummarized(tr *Transcript, summary *TranscriptEntry, entries []TranscriptEntry, whole bool) error {
	if tr.Path() == "" {
		return nil
	}
	list, err := readSummarized(tr)
	if err != nil {
		return err
	}
	for i := range list {
		if !list[i].At.Before(summary.Timestamp) {
			summary.Timestamp = list[i].At.Add(1)
		}
	}
	list = append(stillThere(list, tr.Entries()), summarized{At: summary.Timestamp, Summary: summary.Content, Entries: entries, Whole: whole})
	size := 0
	for i := len(list) - 1; i >= 0; i-- {
		if size += encodedSize(list[i].Entries); size > maxSummarized && (i < len(list)-1 || whole) {
			list = list[i+1:]
			break
		}
	}
	return writeSummarized(tr, list)
}

// lastSummarized finds the newest summary that is still in the conversation:
// at is its entry, i its place in list; i is -1 for none.
func lastSummarized(tr *Transcript) (list []summarized, i, at int, err error) {
	if list, err = readSummarized(tr); err != nil {
		return nil, -1, 0, err
	}
	i = -1
	entries := tr.Entries()
	for k := range entries {
		if n := summaryOf(list, &entries[k]); n > i && !list[n].Whole {
			i, at = n, k
		}
	}
	return list, i, at, nil
}

// SummarizedAt is when the summary was made that UndoSummary would take back,
// or zero.
func SummarizedAt(tr *Transcript) (time.Time, error) {
	list, i, _, err := lastSummarized(tr)
	if err != nil || i < 0 {
		return time.Time{}, err
	}
	return list[i].At, nil
}

// UndoSummary puts the messages back that the last summary of a part stands
// for. What was said since stays.
func UndoSummary(tr *Transcript) error {
	list, i, at, err := lastSummarized(tr)
	if err != nil {
		return err
	}
	if i < 0 {
		return ErrNoSummary
	}
	entries := tr.Entries()
	back := append(append(append([]TranscriptEntry{}, entries[:at]...), list[i].Entries...), entries[at+1:]...)
	if err := tr.Replace(back); err != nil {
		return errs.Errorf("save transcript: %w", err)
	}
	forgetTurnNotes(tr)
	return writeSummarized(tr, slices.Delete(list, i, i+1))
}
