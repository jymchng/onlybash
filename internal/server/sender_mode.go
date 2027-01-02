package server

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
)

// metaSenderMode is on a turn that an agent's message started: the mode of that
// agent. The turn is limited by metaModeCeiling; this is for what it leaves to
// run later, when the conversation may be in a looser mode.
const metaSenderMode = "sender_mode"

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

// modeNow is the mode in which the run speaks to other conversations: its own,
// or a stricter one of who began the conversation.
func (m *messenger) modeNow(ctx context.Context) core.PermissionMode {
	mode := m.exec.modeNow(ctx, m.task, m.session)
	if most := m.exec.startersMode(ctx, m.exec.conversation(ctx, m.task, m.session)); most != "" {
		mode = narrowMode(most, mode, "")
	}
	return mode
}

// startersMode is the strictest mode of the agents that wrote in a conversation
// in which no person did, "" for none: an agent does not reach through a
// conversation that it begins what it may not reach itself.
func (e *Executor) startersMode(ctx context.Context, conversation string) (most core.PermissionMode) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: conversation, Roots: true})
	if err != nil {
		return core.PermPlan
	}
	for _, t := range tasks {
		if typedByPerson(t) {
			return ""
		}
		if mode := core.PermissionMode(t.Metadata[core.MetaSpeaksAtMost]); mode != "" && most != "" {
			most = narrowMode(mode, most, "")
		} else if mode != "" {
			most = mode
		}
	}
	return most
}

// answers reports whether r is the session that started this one: it asked
// for the work and hears of its end in any case. One on another computer is not
// here, whatever its id.
func (m *messenger) answers(r *recipient) bool {
	by := m.session.SpawnedBy
	return by != nil && by.SessionID == r.SessionID && (by.Host == "" || m.exec.srv.Config != nil && by.Host == m.exec.srv.Config.MachineID)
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
	} else if r.State != "busy" && !keepsCeiling(last) {
		last = withoutCeiling(last) // the next turn does not have it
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

// ownMode is the mode of the session's turns, without the limit that a message
// or a phase of a workflow gave to the last one.
func (e *Executor) ownMode(ctx context.Context, session *core.Session) core.PermissionMode {
	last := newestTopLevelTask(ctx, e.srv.Store, session.ID)
	if last == nil {
		last = &core.Task{}
	}
	return runPermissionMode(e, withoutCeiling(last), session)
}

// limitThere is senderCeiling for a session on another computer, where theirs
// is its mode, "" when its host does not say: "" when that is no looser.
func limitThere(sender, theirs core.PermissionMode) core.PermissionMode {
	switch {
	case sender == core.PermBypass, theirs != "" && narrowMode(sender, theirs, "") == theirs:
		return ""
	case sender == core.PermDontAsk: // nobody is asked there
		return core.PermManual
	}
	return sender
}
