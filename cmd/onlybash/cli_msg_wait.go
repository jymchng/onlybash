package main

import (
	"context"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

const msgPoll = 500 * time.Millisecond

// remoteAnswer waits for the answer to a message on another computer.
type remoteAnswer struct {
	c             *client.Client
	host, session string
	turn          string // the one that it started, or that ran when it was queued
	message       string // the id of the queued message, "" for one that started its turn
	tells         bool   // the host says which turn read it
}

// wait returns the turn that read the message, once that is over. A turn can
// end without having read what was queued for it: a person said no to a
// question, or a tool ended it. The host then starts another for the message,
// and the first one's answer has nothing to do with it (card #546).
func (a *remoteAnswer) wait(ctx context.Context) (*core.Task, error) {
	for {
		t, err := a.c.GetTask(ctx, a.turn)
		if err != nil {
			return nil, err
		}
		if t.State.Terminal() {
			next, err := a.readBy(ctx)
			switch {
			case err != nil:
				return nil, err
			case next == a.turn, next == "" && t.State == core.TaskCancelled: // who stopped it does not want more turns
				return t, nil
			case next != "":
				a.turn = next
				continue
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(msgPoll):
		}
	}
}

// readBy is the turn that read the message, "" while none has. The turn that
// was waited for is over.
func (a *remoteAnswer) readBy(ctx context.Context) (string, error) {
	if a.message == "" {
		return a.turn, nil
	}
	var st client.MessageState
	if a.tells {
		got, err := a.c.MessageState(ctx, a.session, a.message)
		if client.IsNotFound(err) {
			return "", errs.Errorf("%s does not know any more which turn read the message; what was said is in onlybash logs %s:%s", a.host, a.host, a.session)
		}
		if err != nil {
			return "", err
		}
		st = *got
	} else {
		events, err := a.c.Events(ctx, a.turn, 0)
		if err != nil {
			return "", err
		}
		read, blocked := core.MessageIn(events, a.message)
		if !read {
			return "", errs.Errorf("the turn on %s ended without reading the message, and the OnlyBash there is too old to say which one answers it: see onlybash logs %s:%s, and update it there", a.host, a.host, a.session)
		}
		st = client.MessageState{TaskID: a.turn, Blocked: blocked}
	}
	if st.Blocked {
		return "", errs.Errorf("a hook on %s did not let the message through", a.host)
	}
	return st.TaskID, nil
}
