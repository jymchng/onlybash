package server

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// modeNow is the permission mode of a run; a subagent's is no looser than that
// of the conversation above it.
func (e *Executor) modeNow(ctx context.Context, task *core.Task, session *core.Session) core.PermissionMode {
	mode := runPermissionMode(e, task, session)
	if main := e.conversation(ctx, task, session); main != session.ID {
		if m, ok := e.srv.modes.Get(main); ok {
			mode = narrowMode(m, mode, "")
		}
	}
	return mode
}

func (m *messenger) modeNow(ctx context.Context) core.PermissionMode {
	return m.exec.modeNow(ctx, m.task, m.session)
}

// answers reports whether r is the session that started this one: it asked
// for the work and hears of its end in any case.
func (m *messenger) answers(r *recipient) bool {
	return m.session.SpawnedBy != nil && m.session.SpawnedBy.SessionID == r.SessionID
}

// senderCeiling is the mode of a turn that an agent in the mode sender starts
// in another conversation of the person, "" when that one is no looser anyway.
// Otherwise an agent could have done there what it may not do itself. A turn
// that is running there keeps its mode, so it does not get the message.
func (e *Executor) senderCeiling(ctx context.Context, sender core.PermissionMode, r *recipient) (core.PermissionMode, error) {
	sess, err := e.srv.Store.GetSession(ctx, r.SessionID)
	if err != nil {
		return "", err
	}
	last := r.last
	if last == nil {
		last = &core.Task{}
	}
	theirs := runPermissionMode(e, last, sess)
	most := narrowMode(sender, theirs, "")
	switch {
	case most == theirs:
		return "", nil
	case r.State == "busy":
		return "", errs.Errorf("%s is at work in %s mode, and yours is %s: a message from you cannot join a turn in a looser mode. Send it when that session is idle, or tell the user", r.Name, theirs, sender)
	case core.NarrowPermissionMode(theirs, most) != most, sessionOverridesCeiling(e, sess):
		// Or the person chose a mode there during a workflow: until that is
		// over, their choice is above any limit of a turn.
		return "", errs.Errorf("%s is in %s mode, and yours is %s: you cannot start a turn there. Tell the user", r.Name, theirs, sender)
	}
	return most, nil
}
