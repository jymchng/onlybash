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

// speaks says whether a program of an agent wrote to a control socket, and with
// what send_message of its conversation has, nil when that one is not known.
func (cs *controlSockets) speaks(ctx context.Context, req *ctlsock.Request) (m *messenger, program bool) {
	who, _ := ctx.Value(speakerKey{}).(speaker)
	if who.why != fromCommand && who.why != fromHidden && !req.FromProgram {
		return nil, false
	}
	return cs.srv.executor.speaksFor(ctx, who.session), true
}

// senderMode is the mode whose limit holds for a message on a control socket,
// "" for none. What a program of an agent (who) says of itself does not count.
func senderMode(ctx context.Context, to *recipient, req *ctlsock.Request, who *messenger, program bool) (mode core.PermissionMode, unknown bool) {
	switch {
	case program:
		return who.limit(ctx, to)
	case req.Mode == "":
		return "", false
	}
	if mode, ok := core.ParsePermissionMode(req.Mode); ok { // an agent of another daemon
		return mode, false
	}
	return core.PermPlan, false
}

// limit is the mode whose limit holds for what an agent sends to a session, ""
// for none. Those that it started have its word as their task; the one that
// started it hears how it ends in any case, but no more than that. A program of an agent speaks for
// its conversation, and when that is not known (no m), in the strictest mode.
// to is nil for one on another computer.
func (m *messenger) limit(ctx context.Context, to *recipient) (mode core.PermissionMode, unknown bool) {
	switch {
	case m == nil:
		return core.PermPlan, true
	case to != nil && (to.Kind == "subagent" || m.answers(to)):
		return "", false
	case to != nil && to.inConversation():
		return m.exec.modeNow(ctx, m.task, m.session), false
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

// programLimit has the limits of send_message for a request to the API
// (api.SetProgramLimit): the ceiling of the turn that it starts in a session, ""
// for none. What joins a turn in a looser mode is refused, and so is what may
// not be sent there at all. Without a session it is the program's own mode, for
// another computer.
func (e *Executor) programLimit(r *http.Request, sessionID string, asks api.ProgramAsks, persons bool) (core.PermissionMode, error) {
	ctx := r.Context()
	who := e.speaksFor(ctx, programSession(r))
	limit := func(to *recipient) (core.PermissionMode, bool) {
		// Another computer's daemon says the mode of its program. A program
		// of this one could say anything.
		if said, ok := core.ParsePermissionMode(r.Header.Get(core.ProgramHeader)); ok && said != "" && notAPerson(r) == "" {
			return said, false
		}
		return who.limit(ctx, to)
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
	if to.State = "idle"; asks == api.AsksMessage {
		to.State = "busy"
	} else if to.last != nil { // the limit of the last turn is not this one's
		to.last = withoutCeiling(to.last)
	}
	within := who != nil && who.sameConversation(ctx, sessionID)
	if _, below := conversationPath(ctx, e.srv.Store, sessionID, nil); asks == api.AsksTurn && len(below) > 0 {
		err = errs.Errorf("a turn that a program starts would not have the tools and limits of this subagent. Write to it instead, with send_message or \"onlybash msg\"")
	} else if within {
		err = who.mayAsk(ctx, to)
	} else {
		err = e.srv.takesFrom(ctx, sessionID, "", who, true)
	}
	if err != nil {
		return "", api.NewError(http.StatusForbidden, "not_sent", err.Error())
	}
	if within && asks != api.AsksMessage {
		to.Kind = kindMain // a turn there takes nothing over from the last one
	}
	sender, unknown := limit(to)
	if sender == "" || !persons && !within && asks == api.AsksTurn {
		return "", nil
	}
	if !persons && !within { // it could pass on there what it may not say itself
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

// mayAsk has the rules of send_message for a request to another agent of the
// program's conversation: who can be reached, the count, and one that was
// stopped.
func (m *messenger) mayAsk(ctx context.Context, to *recipient) error {
	all, err := m.recipients(ctx)
	if err != nil {
		return err
	}
	r, _ := matchRecipient(all, to.SessionID)
	if r == nil {
		return errs.Errorf("%s is no agent that you can write to", to.Name)
	}
	to.Kind, to.Name, m.byCommand = r.Kind, r.Name, true
	if err := m.mayWrite(ctx, to); err != nil {
		return err
	}
	return to.stopped()
}
