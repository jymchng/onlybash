package api

import (
	"context"
	"log/slog"
	"net/http"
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
	return s.readBefore(ctx, sessionID, id) != ""
}

// readBefore is the turn that did, "" for none.
func (s *Server) readBefore(ctx context.Context, sessionID, id string) string {
	tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		slog.Warn("look for a message that came before", "session_id", sessionID, "err", err)
		return ""
	}
	for _, t := range tasks {
		if t.Metadata[core.MetaMessageID] == id {
			return t.ID
		}
		// A sender gives up after a minute and a half. What ended long before
		// this server started has nothing to do with it.
		if t.CreatedAt.After(s.began) || t.FinishedAt != nil && s.began.Sub(*t.FinishedAt) > messageMemory {
			continue
		}
		if read, _ := s.readIn(ctx, t.ID, id); read {
			return t.ID
		}
	}
	return ""
}

// readIn reports whether the turn has taken the message id from its inbox, and
// whether a hook kept it from the model then.
func (s *Server) readIn(ctx context.Context, taskID, id string) (read, blocked bool) {
	events, err := s.deps.Store.ListEvents(ctx, taskID, 0, 0)
	if err != nil {
		slog.Warn("look for a message that came before", "task_id", taskID, "err", err)
	}
	return core.MessageIn(events, id)
}

// MessageState is where a message is that was posted to a running turn.
type MessageState struct {
	ID     string `json:"id"`
	Status string `json:"status"` // "queued", or "read"
	// TaskID is the turn that read it: the one it was posted to, or a later one
	// when that ended without reading it.
	TaskID string `json:"task_id,omitempty"`
	// Blocked: a UserPromptSubmit hook kept it from the model.
	Blocked bool `json:"blocked,omitempty"`
}

// getMessage says which turn read a message, for a sender that waits for its
// answer.
func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	sessionID, out := pathID(r, "session_id"), MessageState{ID: pathID(r, "message_id"), Status: "queued"}
	turn, known := s.shells.ReadBy(sessionID, out.ID)
	if !known {
		turn = s.readBefore(r.Context(), sessionID, out.ID)
		known = turn != ""
	}
	if !known {
		respondError(w, r, errNotFound("message"))
		return
	}
	if turn != "" {
		out.Status, out.TaskID = "read", turn
		_, out.Blocked = s.readIn(r.Context(), turn, out.ID)
	}
	writeJSON(w, http.StatusOK, out)
}
