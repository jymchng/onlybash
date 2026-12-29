package api

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/jymchng/onlybash/internal/hooks"
)

// SessionHookRequest is the POST /v1/sessions/{session_id}/hooks body: what
// happened to a session, for the hooks a person approved. It names no
// command, and a folder only as what a hook is told.
type SessionHookRequest struct {
	Event string `json:"event"` // SessionEnd, Notification or DirectoryAdded
	// Kind is SessionEnd's reason or Notification's type, or how the folder was
	// added.
	Kind    string `json:"kind"`
	Message string `json:"message,omitempty"` // Notification; DirectoryAdded: the folder
}

// SessionHookResult is what SessionEnd hooks had to say to the person.
type SessionHookResult struct {
	Messages []string `json:"messages,omitempty"`
	// Later: the hooks run when the turn that still works has ended.
	Later bool `json:"later,omitempty"`
	// TerminalSequence is from Notification hooks, checked (hooks.TerminalSequence).
	TerminalSequence string `json:"terminal_sequence,omitempty"`
}

// SetSessionHooks installs the handler for POST /v1/sessions/{id}/hooks.
func (s *Server) SetSessionHooks(fn func(ctx context.Context, sessionID string, in SessionHookRequest) (*SessionHookResult, error)) {
	s.sessionHooks = fn
}

var sessionHookKinds = map[string][]string{
	hooks.SessionEnd: {"clear", "resume", "prompt_input_exit", "other"},
	hooks.Notification: {"permission_prompt", "idle_prompt", "agent_needs_input", "agent_completed", "auth_success", "auth_storage_failure",
		"elicitation_dialog", "elicitation_url_dialog", "quota_auto_resume_fired", "quota_auto_resume_stale", "quota_auto_resume_disabled"},
	hooks.DirectoryAdded: {"slash_command"},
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
		respondError(w, r, errBadRequest("event must be SessionEnd, Notification or DirectoryAdded"))
		return
	case !slices.Contains(kinds, in.Kind):
		respondError(w, r, errBadRequest("unknown kind for "+in.Event))
		return
	case in.Event == hooks.DirectoryAdded && !filepath.IsAbs(in.Message):
		respondError(w, r, errBadRequest("message must be the full path of the folder"))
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
