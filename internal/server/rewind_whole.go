package server

import (
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/runtime"
)

// messages are those of a conversation, or with whole also those that its
// summaries stand for.
func messages(tr *runtime.Transcript, whole bool) ([]runtime.WholeEntry, error) {
	if whole {
		return runtime.WholeConversation(tr)
	}
	entries := tr.Entries()
	out := make([]runtime.WholeEntry, len(entries))
	for i := range entries {
		out[i] = runtime.WholeEntry{TranscriptEntry: entries[i], At: i}
	}
	return out, nil
}

// wholePromptAt is where the prompt of a task is among entries, or prompt n
// when it has none, or -1.
func wholePromptAt(entries []runtime.WholeEntry, n int, task string) int {
	for i := range entries {
		e := &entries[i].TranscriptEntry
		if !isPrompt(e) {
			continue
		}
		n--
		if task != "" && e.TaskID == task || task == "" && n == 0 && e.TaskID == "" {
			return i
		}
	}
	return -1
}

// partAt is the entry that a summary of a part begins with, or ends before.
// The task, when known, must be the prompt's own.
func partAt(tr *runtime.Transcript, in *api.CompactRequest) (int, error) {
	entries, err := messages(tr, in.Whole)
	if err != nil {
		return 0, err
	}
	n := in.Prompt
	for i := range entries {
		e := &entries[i]
		if !isPrompt(&e.TranscriptEntry) {
			continue
		}
		if n--; n != 0 {
			continue
		}
		switch {
		case e.TaskID != in.TaskID:
			return 0, api.ErrNoSuchPrompt
		case e.Summarized:
			return 0, api.ErrSummarizedPrompt
		}
		return e.At, nil
	}
	return 0, api.ErrNoSuchPrompt
}
