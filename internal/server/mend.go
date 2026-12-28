package server

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// mendTranscript completes what could be read of a conversation's damaged file with
// the prompts and answers of the turns after it: the store has those, in a file of
// its own. Commands and what they printed are only in the damaged one.
func (s *Server) mendTranscript(path string, read []runtime.TranscriptEntry) []runtime.TranscriptEntry {
	id := filepath.Base(filepath.Dir(filepath.Dir(path)))
	fromFile := len(read)
	tasks, err := s.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: id})
	if err != nil {
		s.Logger.Warn("mend a damaged conversation", "session_id", id, "err", err)
	}
	last := -1 // the newest prompt that was read: its turn may be cut
	for i, en := range read {
		if en.TaskID != "" {
			last = i
		}
	}
	for _, t := range tasks {
		if slices.ContainsFunc(tasks, func(p *core.Task) bool { return p.ID == t.ParentTaskID }) {
			continue // a part of another turn
		}
		at := slices.IndexFunc(read, func(en runtime.TranscriptEntry) bool { return en.TaskID == t.ID })
		switch {
		case at < 0 && fromFile > 0 && !t.CreatedAt.After(read[fromFile-1].Timestamp):
			continue // in a summary, or taken back
		case at < 0:
			read = append(read, runtime.TranscriptEntry{Role: model.RoleUser, Content: t.Input, Timestamp: t.CreatedAt, TaskID: t.ID})
		case at != last:
			continue
		}
		answer := strings.TrimSpace(t.Result)
		if answer == "" || at >= 0 && slices.ContainsFunc(read[at:], func(en runtime.TranscriptEntry) bool {
			return en.Role == model.RoleAssistant && strings.TrimSpace(en.Content) == answer
		}) {
			continue
		}
		done := t.CreatedAt
		if t.FinishedAt != nil {
			done = *t.FinishedAt
		}
		read = append(read, runtime.TranscriptEntry{Role: model.RoleAssistant, Content: t.Result, Timestamp: done})
	}
	s.Logger.Warn("a conversation's file was damaged and is mended", "session_id", id, "read", fromFile, "added", len(read)-fromFile, "kept_as", path+".bak")
	row := core.Notice{State: "failed", Text: "The file with this conversation was damaged",
		Detail: fmt.Sprintf("messages read from it: %d · put back from the list of turns: %d · commands and their results may be missing", fromFile, len(read)-fromFile)}
	return append(read, runtime.NoticeEntry([]string{"The file with this conversation was damaged, as by a power cut. " +
		row.Detail + ". Look at the files before you rely on what a missing command did."}, []core.Notice{row}))
}
