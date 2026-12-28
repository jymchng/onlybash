package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// The sessions' permission modes are stored with them, so a daemon that
// restarts asks as much as the one before it (card #262).

const modeStoreTimeout = 5 * time.Second

func (s *Server) newModes() *runtime.Modes {
	m := runtime.NewModes()
	m.Load, m.Save = s.loadMode, s.saveMode
	return m
}

// loadMode is a session's stored mode. When an older version, which kept the
// mode in memory only, had the session last, it is the narrower of what is
// stored and that version's last turn; bypassPermissions is not believed
// then, since the person may have left it without a trace.
func (s *Server) loadMode(id string) (core.PermissionMode, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modeStoreTimeout)
	defer cancel()
	sess, err := s.Store.GetSession(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	last, err := api.LastModeTask(ctx, s.Store, id)
	if err != nil {
		return "", err
	}
	m, at := sess.PermissionMode, sess.PermissionModeAt
	if last != nil && !last.CreatedAt.Before(at) && last.Execution.PermissionMode != m {
		at = time.Time{} // not a turn of a version that keeps the mode
		if m = last.Execution.PermissionMode; sess.PermissionMode != "" {
			m = core.NarrowPermissionMode(m, sess.PermissionMode)
		}
	}
	if m == core.PermBypass && at.IsZero() {
		m = core.PermManual
	}
	return m, nil
}

// saveMode stores a session's mode. A narrower one is on disk when it
// returns: a daemon killed a moment later must not come back with the wider.
func (s *Server) saveMode(id string, m core.PermissionMode) error {
	ctx, cancel := context.WithTimeout(context.Background(), modeStoreTimeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		sess, err := s.Store.GetSession(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil // deleted meanwhile
		}
		if err != nil {
			return err
		}
		was := sess.PermissionMode
		sess.PermissionMode, sess.PermissionModeAt = m, core.Now()
		err = s.Store.UpdateSession(ctx, sess, sess.Version)
		if errors.Is(err, store.ErrConflict) && attempt < 10 {
			continue // a heartbeat came between
		}
		if err == nil && was != "" {
			s.outside(id, nil).ModeChanged(string(was), string(m))
		}
		if err != nil {
			return err
		}
		if s.executor != nil && s.executor.onChange != nil {
			s.executor.onChange(api.Notification{Type: "session.changed", SessionID: id, AgentID: sess.AgentID})
		}
		if mem, ok := s.Store.(*store.Memory); ok && was != "" && core.NarrowPermissionMode(was, m) == m {
			return mem.Save()
		}
		return nil
	}
}

func (e *Executor) hasMode(sessionID string) bool {
	_, ok := e.srv.modes.Get(sessionID)
	return ok
}

// adoptTurnMode makes the mode a client sent with a turn the session's. A
// workflow phase names a fallback, not a choice.
func (e *Executor) adoptTurnMode(task *core.Task, session *core.Session) {
	m := task.Execution.PermissionMode
	if m == "" || task.Metadata[core.MetaWorkflowRunID] != "" {
		return
	}
	if err := e.srv.modes.Set(session.ID, m); err != nil {
		slog.Warn("store the permission mode", "session_id", session.ID, "err", err)
	}
	if task.Metadata[runtime.DontAskPlanKey] == "true" {
		e.srv.modes.PlanWithoutQuestions(session.ID)
	}
}
