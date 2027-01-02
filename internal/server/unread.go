package server

// Messages that a turn did not read. A message to a busy session waits for the
// turn's next model call. One that comes after the last call, or when the
// sender saw a turn that has ended meanwhile, starts a turn as it would have in
// an idle session.

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// queueMessage leaves m for the running turn of a session. If that turn does
// not read it, the end of the turn or this call, whichever is later, starts
// another. It returns nil when nobody can tell which turn reads m.
func (e *Executor) queueMessage(sessionID string, m *runtime.SessionMessage) *runtime.SessionMessage {
	if e.srv.teams.of(sessionID) != nil {
		e.srv.shells.NotifyWake(sessionID, m.Text, m.Row) // teammates have turns of their own kind
		return nil
	}
	e.srv.shells.QueueMessage(sessionID, m)
	e.srv.turns.deliver(sessionID)
	return m
}

// unread takes what a turn of the session left in its inbox and no client
// sends again.
func (e *Executor) unread(task *core.Task, session *core.Session, m *runtime.UserMessage) {
	out := &runtime.SessionMessage{ID: m.ID, Text: m.Text, Row: core.NoticeFrom(m.Text), From: cmp.Or(m.From, "another agent")}
	if m.NotTyped { // let into a turn of this mode, and perhaps of no looser one
		out.Sender = runPermissionMode(e, task, session)
	} else {
		out.Typed, out.FileMentions, out.NamedFiles = true, m.FileMentions, m.NamedFiles
	}
	e.queueMessage(session.ID, out)
}

// typedTurn makes the turn that m starts the person's own.
func typedTurn(m *runtime.SessionMessage) func(*core.Task) {
	if !m.Typed {
		return func(t *core.Task) {
			if m.ID != "" {
				t.Metadata[core.MetaMessageID] = m.ID
			}
		}
	}
	return func(t *core.Task) {
		delete(t.Metadata, "message_from")
		t.Metadata[core.MetaLate] = "true"
		if len(m.FileMentions) > 0 {
			t.Metadata[core.MetaFileMentions] = strings.Join(m.FileMentions, "\n")
		}
		if len(m.NamedFiles) > 0 {
			t.Metadata[core.MetaNamedFiles] = strings.Join(m.NamedFiles, "\n")
		}
	}
}

// deliver starts a turn for the session's unread messages if nothing runs in
// it. It does not block.
func (t *turnGates) deliver(sessionID string) {
	if t == nil || t.srv.shells.NextMessage(sessionID) == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.tries++ // keeps the daemon up
	t.trying.Add(1)
	go func() {
		defer func() {
			t.mu.Lock()
			t.tries--
			t.mu.Unlock()
			t.trying.Done()
		}()
		t.startUnread(context.Background(), sessionID)
	}()
}

func (t *turnGates) startUnread(ctx context.Context, sessionID string) {
	shells, st := t.srv.shells, t.srv.Store
	m := shells.NextMessage(sessionID)
	if m == nil {
		return
	}
	sess, err := st.GetSession(ctx, sessionID)
	if errors.Is(err, store.ErrNotFound) {
		shells.DropMessages(sessionID)
		return
	}
	if err != nil {
		slog.Warn("unread message: read the session", "session_id", sessionID, "err", err)
		return
	}
	last, _, err := t.newest(ctx, sessionID)
	if err != nil || last == nil {
		return
	}
	r := &recipient{Recipient: runtime.Recipient{Name: firstNonEmpty(sess.Title, sess.ID), SessionID: sessionID}, agentID: last.AgentID, last: last}
	extra, err := t.limited(ctx, r, m)
	if err != nil {
		slog.Warn("unread message: read its limit", "session_id", sessionID, "err", err)
		return
	}
	id, claimed := core.NewID(core.PrefixTask), false
	_, err = t.srv.executor.startTurnWith(ctx, r, m.Text, m.From, turnStart{extra: extra, taskID: id, edit: typedTurn(m), admit: func() error {
		last, idle, err := t.newest(ctx, sessionID)
		if err != nil {
			return err
		}
		// Who stopped the turn does not want it to go on by itself: the
		// message waits for the next one.
		if !idle || last == nil || last.State == core.TaskCancelled {
			return errSessionBusy
		}
		if claimed = shells.ClaimMessage(sessionID, m, id); !claimed {
			return errSessionBusy // a turn has read it
		}
		return nil
	}})
	if err == nil || errors.Is(err, errSessionBusy) {
		return
	}
	slog.Warn("unread message: start a turn", "session_id", sessionID, "err", err)
	if _, gerr := st.GetTask(ctx, id); claimed && errors.Is(gerr, store.ErrNotFound) {
		shells.UnclaimMessage(sessionID, m)
	}
}

// limited is the metadata of a turn of its own for m, with the limit that the
// mode of its sender is there.
func (t *turnGates) limited(ctx context.Context, r *recipient, m *runtime.SessionMessage) (map[string]string, error) {
	extra := map[string]string{}
	maps.Copy(extra, m.Reply)
	if m.Sender == "" {
		return extra, nil
	}
	if err := t.free(ctx, r.SessionID); err == nil { // no workflow is at work whose phases a choice was for
		t.srv.modes.ClearCeilingOverride(r.SessionID)
	}
	most, err := t.srv.executor.senderCeiling(ctx, m.Sender, r)
	if err != nil {
		return nil, err
	}
	extra[metaSenderMode] = string(m.Sender)
	if most != "" {
		extra[metaModeCeiling] = string(most)
	}
	return extra, nil
}

// free is errSessionBusy while something runs in the session.
func (t *turnGates) free(ctx context.Context, sessionID string) error {
	_, idle, err := t.newest(ctx, sessionID)
	if err == nil && !idle {
		err = errSessionBusy
	}
	return err
}

// newest is the session's newest task, a subagent's included, and whether
// nothing runs in the session.
func (t *turnGates) newest(ctx context.Context, sessionID string) (last *core.Task, idle bool, err error) {
	tasks, err := t.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil, false, err
	}
	idle = !t.inTurn(sessionID)
	for _, k := range tasks {
		if last == nil || !k.CreatedAt.Before(last.CreatedAt) {
			last = k
		}
		idle = idle && k.State.Terminal()
	}
	if _, err := t.srv.Store.ActiveWorkflowRun(ctx, sessionID); err == nil {
		idle = false // its end looks again
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}
	return last, idle, nil
}
