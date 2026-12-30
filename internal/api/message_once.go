package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// messageMemory is how long before the start of this server a turn may have
// ended that is looked through.
const messageMemory = 10 * time.Minute

// countedBefore reports that a turn has dealt with the message id before this
// server started: its sender, on another computer, got no answer and sends it
// again. runtime.Shells knows the same of the time since. The conversation
// itself has it: the event of the turn that read the message, or the turn that
// it started.
func (s *Server) countedBefore(ctx context.Context, sessionID, id string) bool {
	tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		slog.Warn("look for a message that came before", "session_id", sessionID, "err", err)
		return false
	}
	for _, t := range tasks {
		if t.Metadata[core.MetaMessageID] == id {
			return true
		}
		// A sender gives up after a minute and a half. What ended long before
		// this server started has nothing to do with it.
		if t.CreatedAt.After(s.began) || t.FinishedAt != nil && s.began.Sub(*t.FinishedAt) > messageMemory {
			continue
		}
		events, err := s.deps.Store.ListEvents(ctx, t.ID, 0, 0)
		if err != nil {
			slog.Warn("look for a message that came before", "task_id", t.ID, "err", err)
		}
		for _, ev := range events {
			if ev.Type != "user.message" {
				continue
			}
			var read struct {
				IDs []string `json:"ids"`
			}
			b, _ := json.Marshal(ev.Data)
			if json.Unmarshal(b, &read) == nil && slices.Contains(read.IDs, id) {
				return true
			}
		}
	}
	return false
}
