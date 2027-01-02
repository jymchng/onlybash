package server

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// The sessions' permission modes are stored with them, so a daemon that
// restarts asks as much as the one before it (card #262).

const modeStoreTimeout = 5 * time.Second

func (s *Server) newModes() *runtime.Modes {
	m := runtime.NewModes()
	m.Load, m.Save = s.loadMode, s.saveMode
	if s.Config.DataDir != "" {
		s.modeNotes.files.dir = filepath.Join(s.Config.DataDir, "modes")
	}
	m.Keep, m.Drop = s.modeNotes.keep, s.modeNotes.drop
	if s.Config.DataDir != "" {
		m.LoadRules, m.KeepRules = s.loadRules, s.keepRules
	}
	noted, err := s.modeNotes.sessions()
	if err != nil {
		s.Logger.Warn("read the noted permission modes", "err", err)
	}
	m.Recover(noted)
	return m
}

// loadMode is a session's stored mode. When an older version, which kept the
// mode in memory only, had the session last, it is the narrower of what is
// stored and that version's last turn; bypassPermissions is not believed
// then, since the person may have left it without a trace.
//
// A mode that was noted because the store did not take it (mode_note.go) can
// only make it narrower.
func (s *Server) loadMode(id string) (core.PermissionMode, error) {
	noted, err := s.modeNotes.read()
	if err != nil {
		return "", errs.Errorf("read the noted modes: %w", err)
	}
	m, err := s.storedMode(id)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if note := noted[id]; note != "" && err == nil {
		m = core.NarrowPermissionMode(m, note)
	} else if err != nil {
		m = note
	}
	return m, err
}

func (s *Server) storedMode(id string) (core.PermissionMode, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modeStoreTimeout)
	defer cancel()
	sess, err := s.Store.GetSession(ctx, id)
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
// One that a turn brought is with that turn when nothing was stored before.
func (s *Server) saveMode(ctx context.Context, id string, m core.PermissionMode, chosen bool) error {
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
		if err == nil && was != "" && was != m {
			s.outside(id, nil).ModeChanged(string(was), string(m))
		}
		if err != nil {
			return err
		}
		if s.executor != nil && s.executor.onChange != nil {
			s.executor.onChange(api.Notification{Type: "session.changed", SessionID: id, AgentID: sess.AgentID})
		}
		if mem, ok := s.Store.(*store.Memory); ok && (chosen || was != "") && core.NarrowPermissionMode(was, m) == m {
			return mem.Save()
		}
		return nil
	}
}

func (e *Executor) hasMode(sessionID string) bool {
	_, ok := e.srv.modes.Get(sessionID)
	return ok
}

// flowModeKey in a workflow's settings is the permission mode that onlybash -p
// gave it in a conversation that was there already: for its phases alone.
const flowModeKey = "goal_flow_mode"

// ownModeRun reports a run of -p in a conversation that is there already. Its
// mode, and any that it changes to, are for that run alone.
func (e *Executor) ownModeRun(ctx context.Context, task *core.Task, session *core.Session) bool {
	if !printRun(task) {
		return false
	}
	tasks, err := e.srv.Store.ListTasks(context.WithoutCancel(ctx), store.TaskFilter{SessionID: session.ID, Roots: true, NoTexts: true})
	own := ownTurns(session.ID, tasks)
	return err != nil || len(own) > 0 && own[0].ID != task.ID
}

// lendMode gives such a run its mode until back is called. One that is taken up
// after a restart has it again, unless the person chose one since.
func (e *Executor) lendMode(ctx context.Context, task *core.Task, session *core.Session, takenUp bool) (back func()) {
	m, modes := task.Execution.PermissionMode, e.srv.modes
	if id := task.Metadata[core.MetaWorkflowRunID]; id != "" && e.srv.workflows != nil {
		run, err := e.srv.workflows.Get(id)
		if err != nil || run.Settings[flowModeKey] == "" || modes.OverridesCeiling(session.ID) {
			return func() {}
		}
		var ok bool
		if m, ok = core.ParsePermissionMode(run.Settings[flowModeKey]); !ok {
			m = core.PermManual
		}
		return modes.Lend(session.ID, m, false)
	}
	if !e.ownModeRun(ctx, task, session) {
		return func() {}
	}
	if own, set := modes.Own(session.ID); m == "" || takenUp && set && session.PermissionModeAt.After(task.CreatedAt) {
		if m = own; !set {
			m = runPermissionMode(e, task, session)
		}
	}
	return modes.Lend(session.ID, m, task.Metadata[runtime.OnePromptKey] == "true")
}

// adoptTurnMode makes the mode a client sent with a turn the session's. A
// workflow phase names a fallback, not a choice, and of a run of -p in a
// conversation that is there already only a mode that allows less counts.
func (e *Executor) adoptTurnMode(ctx context.Context, task *core.Task, session *core.Session) {
	m := task.Execution.PermissionMode
	if m == "" || task.Metadata[core.MetaWorkflowRunID] != "" {
		return
	}
	if e.ownModeRun(ctx, task, session) {
		if own, set := e.srv.modes.Own(session.ID); !set || core.NarrowPermissionMode(own, m) != m {
			return
		}
	}
	if err := e.srv.modes.Adopt(session.ID, m); err != nil {
		slog.Warn("store the permission mode", "session_id", session.ID, "err", err)
		e.recordEvent(ctx, task, session, core.Event{Type: "permission.unsaved", Data: map[string]any{"mode": string(m), "message": runtime.ModeUnsaved(err)}})
	}
	if task.Metadata[runtime.DontAskPlanKey] == "true" {
		e.srv.modes.PlanWithoutQuestions(session.ID)
	}
}
