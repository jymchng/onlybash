package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// modeLookup is how long a change of the permission mode waits for what the
// store knows about the session. The mode applies without it.
const modeLookup = time.Second

// setSessionPermissionMode changes a session's mode, then stores it. A store
// that is slow or refuses does not keep the mode from applying: unsaved then
// says so for the person. A change made while a workflow is active overrides
// that run's phase permission ceilings; a mode set before the run starts still
// respects them.
func (s *Server) setSessionPermissionMode(ctx context.Context, id string, m core.PermissionMode) (unsaved string, err error) {
	look, cancel := context.WithTimeout(ctx, modeLookup)
	defer cancel()
	if !s.modes.Knows(id) {
		if _, err := s.deps.Store.GetSession(look, id); errors.Is(err, store.ErrNotFound) {
			return "", err
		}
	}
	s.modes.Choose(id, m)
	if s.workflowActive(look, id) {
		s.modes.OverrideCeiling(id)
	}
	if err := s.modes.Store(id); err != nil {
		slog.Warn("store the permission mode", "session_id", id, "err", err)
		return runtime.ModeUnsaved(err), nil
	}
	return "", nil
}

// replyMode answers a change of the mode alone, also when the store does not.
func (s *Server) replyMode(w http.ResponseWriter, r *http.Request, id string, m core.PermissionMode, unsaved string) {
	ctx, cancel := context.WithTimeout(r.Context(), modeLookup)
	defer cancel()
	sess, err := s.deps.Store.GetSession(ctx, id)
	switch {
	case unsaved != "":
		if err != nil {
			sess = &core.Session{ID: id}
		}
		sess.PermissionMode, sess.PermissionModeUnsaved = m, unsaved
	case err != nil:
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}
