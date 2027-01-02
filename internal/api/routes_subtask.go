package api

import (
	"errors"
	"net/http"
	"strings"
)

// ErrNoConversation refuses a subtask of a session in which nobody has sent
// a prompt yet.
var ErrNoConversation = errors.New("there is no conversation yet")

// Subtask is a subagent that works on with a copy of a conversation.
type Subtask struct {
	TaskID       string `json:"task_id"`
	ParentTaskID string `json:"parent_task_id"`
	AgentID      string `json:"agent_id"`
}

// postSubtask is POST /v1/sessions/{id}/subtasks (/subtask).
func (s *Server) postSubtask(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) || s.refuseTurn(w, r) {
		return
	}
	var in struct {
		Task        string `json:"task"`
		Description string `json:"description"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if strings.TrimSpace(in.Task) == "" {
		respondError(w, r, errBadRequest("task is required"))
		return
	}
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	if s.Subtask == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "subtasks are not available on this server"})
		return
	}
	most, err := s.limitOf(r, id, AsksSubtask)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if most != "" { // its answer starts a turn there, in that conversation's own mode
		respondError(w, r, NewError(http.StatusForbidden, "looser_mode", "nothing started: the answer of a subtask goes to that conversation, which is in a looser mode than the one that this program works for ("+string(most)+")"))
		return
	}
	sub, err := s.Subtask(r.Context(), id, in.Task, in.Description, s.fromProgram(r))
	if errors.Is(err, ErrNoConversation) {
		err = errConflict(err.Error())
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, sub)
}
