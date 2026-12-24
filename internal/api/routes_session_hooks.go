package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/jymchng/onlybash/internal/hooks"
)

// SessionHookRequest is the POST /v1/sessions/{session_id}/hooks body: what
// happened to a session, for the hooks a person approved. It names no
// command and no folder.
type SessionHookRequest struct {
	Event string `json:"event"` // SessionEnd or Notification
	// Kind is SessionEnd's reason or Notification's type.
	Kind    string `json:"kind"`
	Message string `json:"message,omitempty"` // Notification
}

// SessionHookResult is what SessionEnd hooks had to say to the person.
type SessionHookResult struct {
	Messages []string `json:"messages,omitempty"`
	// Later: the hooks run when the turn that still works has ended.
	Later bool `json:"later,omitempty"`
}

// SetSessionHooks installs the handler for POST /v1/sessions/{id}/hooks.
func (s *Server) SetSessionHooks(fn func(ctx context.Context, sessionID string, in SessionHookRequest) (*SessionHookResult, error)) {
	s.sessionHooks = fn
}

var sessionHookKinds = map[string][]string{
	hooks.SessionEnd:   {"clear", "resume", "prompt_input_exit", "other"},
	hooks.Notification: {"permission_prompt", "idle_prompt", "agent_needs_input", "agent_completed"},
}

func (s *Server) sessionHook(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	var in SessionHookRequest
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	kinds, ok := sessionHookKinds[in.Event]
	switch {
	case !ok:
		respondError(w, r, errBadRequest("event must be SessionEnd or Notification"))
		return
	case !slices.Contains(kinds, in.Kind):
		respondError(w, r, errBadRequest("unknown kind for "+in.Event))
		return
	case len(in.Message) > 4000:
		respondError(w, r, errBadRequest("message must be at most 4000 bytes"))
		return
	}
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	res := &SessionHookResult{}
	if s.sessionHooks != nil {
		var err error
		if res, err = s.sessionHooks(r.Context(), id, in); err != nil {
			respondError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, res)
}
