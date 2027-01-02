package server

// Control sockets: every session this daemon keeps has a Unix domain socket
// (internal/ctlsock) through which Codex, Claude Code, other OnlyBash
// sessions and scripts on this machine reach it directly: send it a message
// (and wait for the answer), or ask its status. The set of sockets follows
// the store: a session gets its socket when it is created or runs a turn and
// loses it when deleted. Only the per-user daemon opens them (a shared server
// must not), and ONLYBASH_CONTROL_SOCKETS=0 turns them off.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// maxControlSockets bounds the open sockets: the most recently updated
	// sessions get one.
	maxControlSockets = 256
	// controlReconcileEvery is how often the socket set is matched to the
	// store (sessions created or deleted through any path).
	controlReconcileEvery = 3 * time.Second
	// maxAskedSockets is how many more stay open because somebody asked for
	// the session, the latest first; until the others are closed there can be
	// up to controlSocketLimit.
	maxAskedSockets    = 512
	controlSocketLimit = 2048
	// controlWaitDefault and controlWaitMax bound a send with wait.
	controlWaitDefault = 10 * time.Minute
	controlWaitMax     = time.Hour
)

type controlSockets struct {
	srv    *Server
	mu     sync.Mutex
	open   map[string]*ctlsock.Listener
	asked  map[string]time.Time // when an open socket was last asked for
	warned map[string]bool
	wrote  map[string]map[string]bool // sockets that a session's agent wrote to
	stop   chan struct{}
	done   chan struct{}
}

// controlSocketsEnabled reads ONLYBASH_CONTROL_SOCKETS (on unless 0/false/off).
func controlSocketsEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ONLYBASH_CONTROL_SOCKETS"))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

func (s *Server) startControlSockets() {
	cs := &controlSockets{srv: s, open: map[string]*ctlsock.Listener{}, asked: map[string]time.Time{}, warned: map[string]bool{},
		stop: make(chan struct{}), done: make(chan struct{})}
	s.ctl = cs
	cs.reconcile(context.Background())
	s.API.SetControlSocket(func(id string) (string, error) {
		p, err := cs.open1(id)
		if p != "" {
			return ctlsock.Address(p), nil
		}
		return "", err
	})
	go cs.loop()
	s.closers = append(s.closers, cs.close)
}

func (cs *controlSockets) loop() {
	defer close(cs.done)
	t := time.NewTicker(controlReconcileEvery)
	defer t.Stop()
	for {
		select {
		case <-cs.stop:
			return
		case <-t.C:
			cs.reconcile(context.Background())
		}
	}
}

// reconcile opens a socket for each of the newest sessions and closes the
// sockets of sessions that are gone.
func (cs *controlSockets) reconcile(ctx context.Context) {
	sessions, err := cs.srv.Store.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return
	}
	// Mirrors of sessions on other hosts (PRD-012) have no local socket.
	local := sessions[:0]
	for _, sess := range sessions {
		if sess.Remote == nil {
			local = append(local, sess)
		}
	}
	all := local
	sessions = slices.Clone(local)
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
	if len(sessions) > maxControlSockets {
		sessions = sessions[:maxControlSockets]
	}
	keep := map[string]bool{}
	for _, sess := range sessions {
		keep[sess.ID] = true
		_, _ = cs.openSocket(sess.ID, false)
	}
	var asked []string
	cs.mu.Lock()
	for _, sess := range all {
		if _, ok := cs.asked[sess.ID]; ok && !keep[sess.ID] {
			asked = append(asked, sess.ID)
		}
	}
	slices.SortFunc(asked, func(a, b string) int { return cs.asked[b].Compare(cs.asked[a]) })
	for _, id := range asked[:min(len(asked), maxAskedSockets)] {
		keep[id] = true
	}
	var gone []*ctlsock.Listener
	for id, l := range cs.open {
		if !keep[id] {
			// Here, so that whoever opens it again finds its path free.
			_ = l.Stop()
			gone = append(gone, l)
			delete(cs.open, id)
			delete(cs.asked, id)
			delete(cs.wrote, id)
		}
	}
	cs.mu.Unlock()
	for _, l := range gone {
		_ = l.Close()
	}
}

// ensure opens sessionID's socket if it is not open; it returns the socket
// path, or "" when it could not be opened.
func (cs *controlSockets) ensure(sessionID string) string {
	p, _ := cs.open1(sessionID)
	return p
}

// open1 is ensure with the reason a socket could not be opened.
//
//go:noinline
func (cs *controlSockets) open1(sessionID string) (string, error) {
	return cs.openSocket(sessionID, true)
}

func (cs *controlSockets) openSocket(sessionID string, asked bool) (string, error) {
	if cs == nil || sessionID == "" {
		return "", nil
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if asked {
		defer func() {
			if cs.open[sessionID] != nil {
				cs.asked[sessionID] = time.Now()
			}
		}()
	}
	if l := cs.open[sessionID]; l != nil {
		return l.Path, nil
	}
	if len(cs.open) >= controlSocketLimit {
		return "", errors.New("too many sessions have a control socket")
	}
	select {
	case <-cs.stop:
		return "", nil
	default:
	}
	l, err := ctlsock.Listen(sessionID, cs.handle, hearSpeaker)
	if err != nil {
		if !cs.warned[sessionID] {
			cs.warned[sessionID] = true
			slog.Warn("control socket", "session_id", sessionID, "err", err)
		}
		return "", err
	}
	cs.open[sessionID] = l
	return l.Path, nil
}

// path is the socket of sessionID if it is open.
func (cs *controlSockets) path(sessionID string) string {
	if cs == nil {
		return ""
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if l := cs.open[sessionID]; l != nil {
		return l.Path
	}
	return ""
}

// session is the session of this daemon whose open socket path is, or "".
func (cs *controlSockets) session(path string) string {
	if cs == nil {
		return ""
	}
	path = realPath(path)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for id, l := range cs.open {
		if filepath.Base(l.Path) == filepath.Base(path) && realPath(l.Path) == path {
			return id
		}
	}
	return ""
}

// writes notes that sessionID's agent writes to a socket, which may answer it.
func (cs *controlSockets) writes(sessionID, path string) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.wrote == nil {
		cs.wrote = map[string]map[string]bool{}
	}
	if cs.wrote[sessionID] == nil {
		cs.wrote[sessionID] = map[string]bool{}
	}
	cs.wrote[sessionID][realPath(path)] = true
}

// takesFrom is an error when an agent of another conversation writes to a
// subagent that did not write to it first: a conversation's subagents are its
// own. A person's own programs may. An agent of another daemon says where it
// can be answered (replyTo). For a program of an agent here, who is the
// conversation that it speaks for, nil when that is not known.
func (s *Server) takesFrom(ctx context.Context, sessionID, replyTo string, who *messenger, program bool) error {
	if who != nil && who.session.ID == sessionID {
		return nil
	}
	conversation, below := conversationPath(ctx, s.Store, sessionID, nil)
	if len(below) == 0 {
		return nil
	}
	if cs := s.ctl; cs != nil {
		if program {
			if replyTo = ""; who != nil {
				replyTo = ctlsock.Address(cs.ensure(who.session.ID))
			}
		}
		if path, ok := ctlsock.ParseAddress(replyTo); ok {
			cs.mu.Lock()
			defer cs.mu.Unlock()
			if cs.wrote[sessionID][realPath(path)] {
				return nil
			}
		}
	}
	return errs.Errorf("this is a subagent of another conversation, and only that conversation's agents write to it. Write to the conversation itself: %s", conversation)
}

func (cs *controlSockets) close() error {
	close(cs.stop)
	<-cs.done
	cs.mu.Lock()
	open := cs.open
	cs.open = map[string]*ctlsock.Listener{}
	cs.mu.Unlock()
	for _, l := range open {
		_ = l.Close()
	}
	return nil
}

// handle answers one request on a session's socket.
func (cs *controlSockets) handle(ctx context.Context, sessionID string, req ctlsock.Request) ctlsock.Response {
	cs.srv.touch() // a peer talking to a session keeps the daemon up
	switch req.Op {
	case "ping":
		return ctlsock.Response{OK: true, SessionID: sessionID}
	case "status":
		return cs.status(ctx, sessionID)
	case "send":
		return cs.send(ctx, sessionID, req)
	case "workflow":
		resp := ctlsock.Response{OK: true, SessionID: sessionID}
		if d := cs.srv.workflows; d != nil {
			if run, err := d.Active(sessionID); err == nil && run != nil {
				resp.Workflow = workflowStatus(run)
			}
		}
		return resp
	default:
		return ctlsock.Response{SessionID: sessionID, Error: fmt.Sprintf("unknown op %q (want send, status, workflow or ping)", req.Op)}
	}
}

// sessionTasks returns the session's tasks, oldest first.
func (cs *controlSockets) sessionTasks(ctx context.Context, sessionID string) []*core.Task {
	tasks, err := cs.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].CreatedAt.Before(tasks[j].CreatedAt) })
	return tasks
}

func (cs *controlSockets) status(ctx context.Context, sessionID string) ctlsock.Response {
	sess, err := cs.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
	}
	resp := ctlsock.Response{OK: true, SessionID: sessionID, Title: sess.Title, Model: sess.Model,
		Workspace: sess.Workspace, State: "idle", Socket: cs.path(sessionID)}
	if ag, err := cs.srv.Store.GetAgent(ctx, sess.AgentID); err == nil {
		resp.Agent = ag.Name
	}
	tasks := cs.sessionTasks(ctx, sessionID)
	for _, t := range tasks {
		if !t.State.Terminal() {
			resp.State = "busy"
		}
	}
	if n := len(tasks); n > 0 {
		last := tasks[n-1]
		if d := last.Metadata[ProjectDirKey]; d != "" {
			resp.Workspace = d
		}
		resp.PermissionMode = string(last.Execution.PermissionMode)
	}
	if cs.srv.modes != nil {
		if p, ok := cs.srv.modes.Get(sessionID); ok {
			resp.PermissionMode = string(p)
		}
	}
	return resp
}

func (cs *controlSockets) send(ctx context.Context, sessionID string, req ctlsock.Request) ctlsock.Response {
	if strings.TrimSpace(req.Message) == "" {
		return ctlsock.Response{SessionID: sessionID, Error: "message is required"}
	}
	sess, err := cs.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
	}
	r := &recipient{Recipient: runtime.Recipient{Name: cmp.Or(sess.Title, sessionID), Kind: "session", SessionID: sessionID}, agentID: sess.AgentID}
	r.saw(cs.sessionTasks(ctx, sessionID))
	who, program := cs.speaks(ctx, &req)
	if who != nil && who.sameConversation(ctx, sessionID) {
		return cs.sendWithin(ctx, who, sessionID, &req)
	}
	if program || req.Mode != "" {
		if err := cs.srv.takesFrom(ctx, sessionID, req.ReplyTo, who, program); err != nil {
			return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
		}
	}
	sender, unknown := senderMode(ctx, r, &req, who, program)
	if sender == "" && !program && r.last != nil && r.last.Metadata["delegated"] != "true" {
		r.last = withoutCeiling(r.last) // the person's word is under no agent's limit
	}
	if err := cs.srv.executor.noMessages(ctx, sessionID); err != nil {
		return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
	}
	from := req.ReplyTo
	if _, ok := ctlsock.ParseAddress(from); !ok && cs.program(ctx, &req) {
		from = "" // it names a socket, not a session that is to hear of it
	}
	if from == "" {
		from = "uds-peer"
		if req.From != "" {
			from = "uds-peer:" + req.From
		}
	}
	at, err := cs.srv.executor.land(ctx, r, sender, &runtime.SessionMessage{Text: runtime.CrossSessionText(req.From, req.ReplyTo, req.Message, req.Wait), From: from,
		Row: core.SessionNotice("message", cmp.Or(strings.TrimSpace(req.From), "another agent"), "", req.Message)})
	if err != nil {
		if unknown {
			err = notKnown(err)
		}
		return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
	}
	resp := ctlsock.Response{OK: true, SessionID: sessionID, PermissionMode: string(at.mode), Status: at.status, TaskID: at.taskID}
	if !req.Wait {
		return resp
	}
	return cs.wait(ctx, resp, at.queued, req.TimeoutSec)
}

// sendWithin is a message that a command of an agent sends to another agent of
// its conversation: send_message, with all its limits.
func (cs *controlSockets) sendWithin(ctx context.Context, who *messenger, sessionID string, req *ctlsock.Request) ctlsock.Response {
	who.byCommand = true
	d, at, err := who.deliver(ctx, sessionID, req.Message)
	if err != nil {
		return ctlsock.Response{SessionID: sessionID, Error: err.Error()}
	}
	resp := ctlsock.Response{OK: true, SessionID: sessionID, PermissionMode: string(d.Mode), Status: d.Status, TaskID: d.TaskID}
	if at == nil { // a teammate, which answers with a message
		return resp
	}
	if resp.TaskID = at.taskID; !req.Wait {
		return resp
	}
	return cs.wait(ctx, resp, at.queued, req.TimeoutSec)
}

// wait blocks until the turn that handles the message has finished and fills in
// its answer: resp's task, or the one that read msg, the queued message.
func (cs *controlSockets) wait(ctx context.Context, resp ctlsock.Response, msg *runtime.SessionMessage, timeoutSec int) ctlsock.Response {
	limit := controlWaitDefault
	if timeoutSec > 0 {
		limit = min(time.Duration(timeoutSec)*time.Second, controlWaitMax)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		// Asked before the task's state: a turn that ends reads nothing more.
		read := true
		if msg != nil {
			var turn string
			if turn, read = cs.srv.shells.MessageTurn(msg); turn != "" {
				resp.TaskID = turn
			}
		}
		task, err := cs.srv.Store.GetTask(ctx, resp.TaskID)
		if err == nil && task.State.Terminal() && (read || task.State == core.TaskCancelled) {
			resp.State = string(task.State)
			resp.Output = task.Result
			if task.State != core.TaskCompleted {
				resp.OK = false
				resp.Error = "the turn ended " + strings.ToLower(string(task.State))
				if task.Error != "" {
					resp.Error += ": " + task.Error
				}
			}
			return resp
		}
		select {
		case <-ctx.Done():
			resp.OK = false
			resp.Error = fmt.Sprintf("no answer within %s (the message was %s; the session goes on with it)", limit, resp.Status)
			return resp
		case <-t.C:
			cs.srv.touch()
		}
	}
}
