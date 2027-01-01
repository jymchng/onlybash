package server

import (
	"cmp"
	"context"
	"net"
	"net/http"
	"os"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// speaker is who connected to a control socket or to the daemon's own. why is
// notAPerson's answer, "" for a person's own program or another daemon of
// theirs; session is the conversation whose command it is, as far as the daemon
// can see it.
type speaker struct {
	why, session string
}

type speakerKey struct{}

// hearSpeaker looks who connected, at once: the process may end soon.
func hearSpeaker(ctx context.Context, conn net.Conn) context.Context {
	c, ok := conn.(*net.UnixConn)
	if !ok {
		return ctx
	}
	return context.WithValue(ctx, speakerKey{}, speakerOf(c, os.Getpid()))
}

// program reports a request of a program that an agent's command, a hook or an
// MCP server started.
func (cs *controlSockets) program(ctx context.Context, req *ctlsock.Request) bool {
	who, _ := ctx.Value(speakerKey{}).(speaker)
	return who.why == fromCommand || who.why == fromHidden || req.FromProgram
}

// senderMode is the mode whose limit holds for a message on a control socket,
// "" for none. What a program of an agent says of itself does not count.
func (cs *controlSockets) senderMode(ctx context.Context, to *recipient, req *ctlsock.Request) (mode core.PermissionMode, unknown bool) {
	if !cs.program(ctx, req) {
		if req.Mode == "" {
			return "", false
		}
		if mode, ok := core.ParsePermissionMode(req.Mode); ok { // an agent of another daemon
			return mode, false
		}
		return core.PermPlan, false
	}
	who, _ := ctx.Value(speakerKey{}).(speaker)
	return cs.srv.executor.programMode(ctx, who.session, to)
}

// programMode is the mode whose limit holds for what a program of an agent
// sends to a session, "" for none. It speaks for its conversation, as
// send_message there would, and when that is not known (unknown), in the
// strictest mode. to is nil for one on another computer.
func (e *Executor) programMode(ctx context.Context, sessionID string, to *recipient) (mode core.PermissionMode, unknown bool) {
	m := e.speaksFor(ctx, sessionID)
	switch {
	case m == nil:
		return core.PermPlan, true
	case to != nil && m.answers(to):
		return "", false
	}
	return m.modeNow(ctx), false
}

// notKnown adds to a refusal that the limit is the strictest one, and why.
func notKnown(err error) error {
	return errs.Errorf("%w. It is not known for which conversation this program speaks, so it counts as one in plan mode", err)
}

// speaksFor is what send_message has in a session, nil when there is none.
func (e *Executor) speaksFor(ctx context.Context, sessionID string) *messenger {
	if sessionID == "" {
		return nil
	}
	sess, err := e.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil || len(tasks) == 0 {
		return nil
	}
	r := &recipient{}
	r.saw(tasks)
	return &messenger{exec: e, task: r.last, session: sess}
}

// programLimit is the same for a request to the API (api.SetProgramLimit): the
// ceiling of the turn that it starts in a session, "" for none. What joins a
// turn or has no ceiling of its own is refused instead. Without a session it is
// the program's own mode, for another computer.
func (e *Executor) programLimit(r *http.Request, sessionID string, joins, persons bool) (core.PermissionMode, error) {
	ctx := r.Context()
	limit := func(to *recipient) (core.PermissionMode, bool) {
		// Another computer's daemon says the mode of its program. A program
		// of this one could say anything.
		if said, ok := core.ParsePermissionMode(r.Header.Get(core.ProgramHeader)); ok && said != "" && notAPerson(r) == "" {
			return said, false
		}
		return e.programMode(ctx, programSession(r), to)
	}
	if sessionID == "" {
		mode, _ := limit(nil)
		return mode, nil
	}
	sess, err := e.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return "", err
	}
	to := &recipient{Recipient: runtime.Recipient{Name: cmp.Or(sess.Title, sessionID), SessionID: sessionID}}
	to.saw(tasks)
	if to.State = "idle"; joins {
		to.State = "busy"
	} else if to.last != nil { // the limit of the last turn is not this one's
		to.last = withoutCeiling(to.last)
	}
	sender, unknown := limit(to)
	if sender == "" {
		return "", nil
	}
	if !persons { // it could pass on there what it may not say itself
		there := &messenger{exec: e, task: cmp.Or(to.last, &core.Task{}), session: sess}
		if speaks := there.modeNow(ctx); narrowMode(sender, speaks, "") != speaks {
			return "", api.NewError(http.StatusForbidden, "looser_mode", to.Name+" speaks to other conversations in "+string(speaks)+" mode, and this program in "+string(sender)+" mode: nothing was sent")
		}
		return "", nil
	}
	most, err := e.senderCeiling(ctx, sender, to)
	if err != nil && unknown {
		err = notKnown(err)
	}
	if err != nil {
		return "", api.NewError(http.StatusForbidden, "looser_mode", err.Error())
	}
	return most, nil
}
