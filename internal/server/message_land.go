package server

import (
	"context"
	"errors"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// landRounds is how often a message looks for a turn to join or a moment to
// start its own, while turns begin and end in the session. The pauses between
// make about 0.6 s together.
const landRounds = 6

// landing is where a message went.
type landing struct {
	status string // "started" or "queued"
	taskID string // the turn that it started, or that ran when it was queued
	mode   core.PermissionMode
	queued *runtime.SessionMessage // nil for a teammate's
}

// land starts a turn of r's session for a message, or leaves it for the turn at
// work there. A session that looked idle may have begun a turn since: then it
// looks again, instead of refusing. sender is the mode of an agent whose limit
// holds there (senderCeiling), "" for none; it is worked out for each turn that
// the message could land in, since that turn may be in another mode than the
// last. r.State and r.last are as the caller found them.
func (e *Executor) land(ctx context.Context, r *recipient, sender core.PermissionMode, m *runtime.SessionMessage) (*landing, error) {
	m.Sender = sender // for a turn that it starts later (startUnread)
	for round := 0; ; round++ {
		out := &landing{}
		if err := r.stopped(); err != nil {
			return nil, err
		}
		if sender != "" {
			var err error
			if out.mode, err = e.senderCeiling(ctx, sender, r); err != nil {
				return nil, err
			}
		}
		// A turn that begins or ends, but never shows: what has no limit waits
		// for it like any queued message.
		last := round == landRounds-1
		if r.State == "busy" || last && out.mode == "" {
			if e.srv.shells == nil {
				return nil, errs.Errorf("%s is busy and messages cannot be queued", r.Name)
			}
			if r.last != nil {
				out.taskID = r.last.ID
			}
			out.status, out.queued = "queued", e.queueMessage(r.SessionID, m)
			return out, nil
		}
		if last {
			return nil, errs.Errorf("%s keeps beginning other turns: send the message again", r.Name)
		}
		var extra map[string]string
		if out.mode != "" {
			extra = map[string]string{metaModeCeiling: string(out.mode)}
		}
		// Asked again under the gate: two messages at once start one turn.
		id, err := e.startTurnWith(ctx, r, m.Text, m.From, turnStart{extra: extra, admit: func() error { return e.srv.turns.free(ctx, r.SessionID) }})
		if err == nil {
			out.status, out.taskID = "started", id
			return out, nil
		}
		if !errors.Is(err, errSessionBusy) {
			return nil, err
		}
		select {
		case <-time.After(20 * time.Millisecond << round):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if err := e.lookAgain(ctx, r); err != nil {
			return nil, err
		}
	}
}

// stopped is an error for an agent that was stopped, when another agent than the
// one that started it has it go on.
func (r *recipient) stopped() error {
	if r.Kind == kindAgent && r.last != nil && r.last.State == core.TaskCancelled {
		return errs.Errorf("%s was stopped. Only the agent that started it, or the user, can have it go on", r.Name)
	}
	return nil
}

// lookAgain finds what runs in r's session now.
func (e *Executor) lookAgain(ctx context.Context, r *recipient) error {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: r.SessionID})
	if err != nil {
		return errs.Errorf("read the tasks of %s: %w", r.Name, err)
	}
	r.saw(tasks)
	return nil
}

// saw sets the session's state from its tasks: last is the one at work, or else
// the newest.
func (r *recipient) saw(tasks []*core.Task) {
	r.State = "idle"
	var last *core.Task
	for _, t := range tasks {
		busy := !t.State.Terminal()
		if last == nil || busy && r.State == "idle" || busy == (r.State == "busy") && !t.CreatedAt.Before(last.CreatedAt) {
			last = t
		}
		if busy {
			r.State = "busy"
		}
	}
	if last != nil {
		r.last, r.agentID = last, last.AgentID
	}
}
