package server

// Fabric inbox consumers (PRD-014). Every server consumes the inboxes of
// the sessions it hosts and its machine inbox, and acts on AMP work
// requests: task.submit starts a turn (or queues the message), a
// task.delegation.request spawns a session, task.cancel and
// task.delegation.cancel stop a task, session.close closes a session.
// Answers go back to the requester's machine inbox with the request's
// correlation_id. Each envelope is verified (ONLYBASH_FABRIC_KEYS), claimed
// once (amp:<idempotency key>) and refused after delivery.expires_at.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// ampClaimTTL keeps an envelope's claim for any redelivery.
	ampClaimTTL = 24 * time.Hour
	// ampResultMax caps the output a task.completed carries.
	ampResultMax = 64 << 10
	// fabricSpawnWait is how long spawn_session waits for the target
	// machine's task.delegation.response.
	fabricSpawnWait = 20 * time.Second
	// mirrorViaFabric marks a mirror of a session started through the fabric.
	mirrorViaFabric = "fabric"
)

// Task metadata naming where a fabric request's answers go.
const (
	metaAMPReplyMachine = "amp_reply_machine"
	metaAMPReplySession = "amp_reply_session"
	metaAMPReplyAgent   = "amp_reply_agent"
	metaAMPCorrelation  = "amp_correlation"
	metaAMPDelivery     = "amp_delivery"
)

type inbox struct {
	srv  *Server
	fab  fabric.Fabric
	keys *fabric.Keys

	mu      sync.Mutex
	closed  bool
	subs    map[string]fabric.Subscription // hosted session id → its inbox
	machine fabric.Subscription
	waiters map[string]chan *core.Message // correlation id → spawn waiting for its answer
	asked   map[string]time.Time          // machines this server sent a request to
	alive   map[string]time.Time          // machines that answered a ping, and when
}

// startInbox starts the consumers. On NATS they need keys: a cluster
// without them would act on anything anyone on the bus sends.
func (s *Server) startInbox(ctx context.Context) {
	if s.Fabric == nil {
		return
	}
	in := &inbox{srv: s, fab: s.Fabric, keys: s.Fabric.Keys(), subs: map[string]fabric.Subscription{}, waiters: map[string]chan *core.Message{},
		asked: map[string]time.Time{}, alive: map[string]time.Time{}}
	if !inboxAllowed(s.Fabric.Transport(), in.keys) {
		s.Logger.Warn("fabric inbox consumers are off: set ONLYBASH_FABRIC_KEYS on every server of the cluster", "transport", s.Fabric.Transport())
		return
	}
	sub, err := s.Fabric.ReceiveMachine(context.WithoutCancel(ctx), in.handler(""))
	if err != nil {
		s.Logger.Warn("fabric machine inbox", "err", err)
		return
	}
	in.machine = sub
	s.inbox = in
	s.Fabric.OnRegistration(in.onRegistration)
	if list, err := s.Fabric.Registry().List(ctx); err == nil {
		for _, sess := range list {
			in.onRegistration(sess, true)
		}
	}
	s.closers = append(s.closers, in.close)
	s.API.SetFabricConsuming(in.consuming)
}

// inboxAllowed: in process the consumers always run (only this server can
// publish); on a shared bus they need the cluster keys.
func inboxAllowed(transport string, keys *fabric.Keys) bool {
	return transport == "memory" || keys.Enabled()
}

func (in *inbox) close() error {
	in.mu.Lock()
	in.closed = true
	subs := in.subs
	in.subs = map[string]fabric.Subscription{}
	machine := in.machine
	in.machine = nil
	in.mu.Unlock()
	for _, s := range subs {
		_ = s.Unsubscribe()
	}
	if machine != nil {
		_ = machine.Unsubscribe()
	}
	return nil
}

// onRegistration consumes the inbox of every session registered on this
// machine and stops when it is unregistered.
func (in *inbox) onRegistration(s *core.Session, registered bool) {
	if s == nil || s.ID == "" {
		return
	}
	if !registered {
		in.mu.Lock()
		sub := in.subs[s.ID]
		delete(in.subs, s.ID)
		in.mu.Unlock()
		if sub != nil {
			_ = sub.Unsubscribe()
		}
		return
	}
	if s.MachineID != in.fab.MachineID() || s.Remote != nil {
		return
	}
	in.mu.Lock()
	if in.closed || in.subs[s.ID] != nil {
		in.mu.Unlock()
		return
	}
	in.mu.Unlock()
	sub, err := in.fab.Receive(context.Background(), s.ID, in.handler(s.ID))
	if err != nil {
		slog.Warn("fabric session inbox", "session_id", s.ID, "err", err)
		return
	}
	in.mu.Lock()
	if in.closed || in.subs[s.ID] != nil {
		in.mu.Unlock()
		_ = sub.Unsubscribe()
		return
	}
	in.subs[s.ID] = sub
	in.mu.Unlock()
}

// consuming reports whether this server consumes sessionID's inbox.
func (in *inbox) consuming(sessionID string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.subs[sessionID] != nil
}

// handler acts on one envelope. It never asks the fabric to retry: a
// request that cannot be served is answered, not redelivered.
func (in *inbox) handler(hosted string) fabric.Handler {
	return func(ctx context.Context, m *core.Message) error {
		in.handle(context.WithoutCancel(ctx), m, hosted)
		return nil
	}
}

func isResponse(t core.MessageType) bool {
	switch t {
	case core.MsgTaskAccepted, core.MsgTaskCompleted, core.MsgTaskFailed, core.MsgDelegationResponse, core.MsgSessionStatus, core.MsgHealthPong:
		return true
	}
	return false
}

func (in *inbox) handle(ctx context.Context, m *core.Message, hosted string) {
	if m == nil {
		return
	}
	if err := in.keys.Verify(m); err != nil {
		slog.Warn("fabric: refused envelope", "message_id", m.MessageID, "type", m.Type, "err", err)
		return
	}
	if in.keys.Enabled() {
		if err := in.checkSource(ctx, m); err != nil {
			slog.Warn("fabric: refused envelope", "message_id", m.MessageID, "type", m.Type, "err", err)
			return
		}
	}
	key := m.IdempotencyKey
	if key == "" || isResponse(m.Type) {
		key = m.MessageID
	}
	fresh, err := in.srv.Store.ClaimIdempotency(ctx, "amp:"+key, ampClaimTTL)
	if err != nil {
		slog.Warn("fabric: claim envelope", "message_id", m.MessageID, "err", err)
		return
	}
	if !fresh {
		return // a redelivery or replay: acknowledged and dropped
	}
	if exp := m.Delivery.ExpiresAt; !exp.IsZero() && !time.Now().Before(exp) {
		if !isResponse(m.Type) {
			in.reply(ctx, m, partyFor(m.Destination), core.MsgTaskFailed, map[string]any{
				"reason": "expired", "error": fabric.ErrExpired.Error() + " at " + exp.UTC().Format(time.RFC3339),
			})
		}
		return
	}
	switch m.Type {
	case core.MsgTaskAccepted, core.MsgTaskCompleted, core.MsgTaskFailed, core.MsgDelegationResponse, core.MsgSessionStatus, core.MsgHealthPong:
		in.handleResponse(ctx, m)
	case core.MsgHealthPing:
		in.reply(ctx, m, core.Party{AgentID: "onlybash-machine"}, core.MsgHealthPong, map[string]any{"machine_id": in.fab.MachineID()})
	case core.MsgSessionMessage:
		in.sessionMessage(ctx, m)
	case core.MsgTaskSubmit:
		in.submit(ctx, m, hosted)
	case core.MsgDelegationRequest:
		in.delegate(ctx, m)
	case core.MsgTaskCancel, core.MsgDelegationCancel:
		in.cancel(ctx, m, hosted)
	case core.MsgSessionClose:
		in.closeSession(ctx, m, hosted)
	default:
		// Other types are acknowledged and ignored.
	}
}

// checkSource refuses an envelope whose source is not a machine of the
// cluster: the source machine must be named, a source session this server
// knows must live on that machine, and an unknown one's machine must be
// known (this machine, a live registration, or a machine we started a
// session on).
func (in *inbox) checkSource(ctx context.Context, m *core.Message) error {
	mach := m.Source.MachineID
	if mach == "" {
		return errors.New("source.machine_id is missing")
	}
	if sid := m.Source.SessionID; sid != "" {
		if s, err := in.srv.Store.GetSession(ctx, sid); err == nil {
			if s.MachineID != "" && s.MachineID != mach {
				return errs.Errorf("source session %s lives on %s, not %s", sid, s.MachineID, mach)
			}
			return nil
		}
	}
	if in.machineKnown(ctx, mach) {
		return nil
	}
	return errs.Errorf("source machine %q is not in the registry", mach)
}

// machineKnown reports whether machine is this one, has a live session in
// the registry, or hosts a session this server started through the fabric.
func (in *inbox) machineKnown(ctx context.Context, machine string) bool {
	if machine == "" {
		return false
	}
	if machine == in.fab.MachineID() {
		return true
	}
	in.mu.Lock()
	_, asked := in.asked[machine]
	in.mu.Unlock()
	if asked {
		return true
	}
	if list, err := in.fab.Registry().List(ctx); err == nil {
		for _, s := range list {
			if s.MachineID == machine && s.Remote == nil {
				return true
			}
		}
	}
	if in.srv.remote != nil {
		for _, mi := range in.srv.remote.mirrors(ctx, machine) {
			if mi.Remote.Via == mirrorViaFabric {
				return true
			}
		}
	}
	return false
}

// partyFor is the source of an answer: the party the request was sent to,
// with this machine named.
func partyFor(p core.Party) core.Party {
	p.Principal = ""
	if p.SessionID == "" && p.AgentID == "" {
		p.AgentID = "onlybash-machine"
	}
	return p
}

// reply answers req at its source's machine inbox (a session there may
// have no live lease by the time the answer comes), naming the session in
// payload reply_to_session.
func (in *inbox) reply(ctx context.Context, req *core.Message, from core.Party, typ core.MessageType, payload map[string]any) {
	corr := req.CorrelationID
	if corr == "" {
		corr = req.MessageID
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if req.Source.SessionID != "" {
		payload["reply_to_session"] = req.Source.SessionID
	}
	in.send(ctx, &core.Message{
		CorrelationID: corr,
		Source:        from,
		Destination:   core.Party{MachineID: req.Source.MachineID},
		Type:          typ,
		Payload:       payload,
		Delivery:      core.Delivery{Mode: req.Delivery.Mode},
		Hops:          req.Hops + 1,
	})
}

// send fills the envelope's fixed fields and sends it; a failure is
// logged, as nothing more can be done for an answer.
func (in *inbox) send(ctx context.Context, m *core.Message) {
	m.ProtocolVersion = core.ProtocolVersion
	m.MessageID = core.NewID(core.PrefixMessage)
	m.Timestamp = core.Now()
	m.Source.MachineID = in.fab.MachineID()
	if m.Destination.MachineID == "" && m.Destination.SessionID == "" && m.Destination.AgentID == "" {
		slog.Warn("fabric: answer has no destination", "type", m.Type, "correlation_id", m.CorrelationID)
		return
	}
	if err := in.fab.Send(ctx, m); err != nil {
		slog.Warn("fabric: send answer", "type", m.Type, "correlation_id", m.CorrelationID, "err", err)
	}
}

// --- requests -------------------------------------------------------------

func payloadString(p map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := p[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// replyMeta is the task metadata that makes the executor answer req when
// the task ends.
func replyMeta(req *core.Message) map[string]string {
	corr := req.CorrelationID
	if corr == "" {
		corr = req.MessageID
	}
	return map[string]string{
		metaAMPReplyMachine: req.Source.MachineID,
		metaAMPReplySession: req.Source.SessionID,
		metaAMPReplyAgent:   req.Source.AgentID,
		metaAMPCorrelation:  corr,
		metaAMPDelivery:     req.Delivery.Mode,
	}
}

// hostedSession is the session a session-addressed request acts on: one
// this machine hosts.
func (in *inbox) hostedSession(ctx context.Context, m *core.Message, hosted string) (*core.Session, error) {
	id := m.Destination.SessionID
	if id == "" {
		id = hosted
	}
	if id == "" {
		return nil, errors.New("destination.session_id is required")
	}
	s, err := in.srv.Store.GetSession(ctx, id)
	if err != nil {
		return nil, errs.Errorf("session %s: %w", id, err)
	}
	if s.MachineID != "" && s.MachineID != in.fab.MachineID() {
		return nil, errs.Errorf("session %s lives on %s", id, s.MachineID)
	}
	if s.Remote != nil {
		return nil, errs.Errorf("session %s is a mirror of a session on %s", id, s.Remote.Host)
	}
	return s, nil
}

// submit runs task.submit's prompt as a turn in the session, or queues it
// for the running turn.
func (in *inbox) submit(ctx context.Context, m *core.Message, hosted string) {
	from := partyFor(m.Destination)
	fail := func(reason string, err error) {
		in.reply(ctx, m, from, core.MsgTaskFailed, map[string]any{"reason": reason, "error": err.Error()})
	}
	sess, err := in.hostedSession(ctx, m, hosted)
	if err != nil {
		fail("no_session", err)
		return
	}
	from.SessionID = sess.ID
	text := payloadString(m.Payload, "prompt", "input", "message", "text")
	if text == "" {
		fail("invalid", errors.New("payload.prompt is required"))
		return
	}
	e := in.srv.executor
	if err := e.noMessages(ctx, sess.ID); err != nil {
		fail("restricted", err)
		return
	}
	if why := in.srv.cannotRun(); why != "" {
		fail("no_provider", errors.New("this machine has no model provider that is ready: "+why))
		return
	}
	turns := (&spawner{exec: e}).topTasks(ctx, sess.ID)
	running := ""
	for _, t := range turns {
		if !t.State.Terminal() {
			running = t.ID
		}
	}
	fromRef := "fabric:" + m.Source.MachineID + ":" + firstNonEmpty(m.Source.SessionID, m.Source.AgentID)
	r := &recipient{Recipient: runtime.Recipient{Name: firstNonEmpty(sess.Title, sess.ID), SessionID: sess.ID, State: "idle"}, agentID: sess.AgentID}
	if len(turns) > 0 {
		r.last = turns[len(turns)-1]
		r.agentID = r.last.AgentID
	}
	meta := replyMeta(m)
	if sender, ok := core.ParsePermissionMode(payloadString(m.Payload, "mode")); ok && sender != "" { // an agent's: see sendFabric
		if _, below := conversationPath(ctx, in.srv.Store, sess.ID, nil); len(below) > 0 && m.Source.MachineID == in.fab.MachineID() {
			fail("not_sent", errors.New("this is a subagent of a conversation on this machine: write to it with send_message"))
			return
		}
		if running != "" {
			r.State = "busy"
		}
		limit, err := e.senderCeiling(ctx, sender, r)
		if err != nil {
			fail("mode", err)
			return
		}
		if limit != "" {
			meta[metaModeCeiling] = string(limit)
		}
	}
	if running != "" {
		if in.srv.shells == nil {
			fail("busy", errors.New("the session is busy and messages cannot be queued"))
			return
		}
		// The turn that reads it answers m too.
		e.queueMessage(sess.ID, &runtime.SessionMessage{Text: text, Row: core.NoticeFrom(text), From: fromRef, Reply: replyMeta(m)})
		in.reply(ctx, m, from, core.MsgTaskAccepted, map[string]any{"status": "queued", "session_id": sess.ID})
		return
	}
	id, err := e.startMessageTurnMeta(ctx, r, text, fromRef, meta)
	if err != nil {
		fail("start_failed", err)
		return
	}
	in.reply(ctx, m, from, core.MsgTaskAccepted, map[string]any{"status": "started", "session_id": sess.ID, "task_id": id})
}

// delegate spawns a session for task.delegation.request, as spawn_session
// does (PRD-009), when settings fabric.acceptSpawn allows it.
func (in *inbox) delegate(ctx context.Context, m *core.Message) {
	me := core.Party{AgentID: "onlybash-machine"}
	refuse := func(reason, msg string) {
		in.reply(ctx, m, me, core.MsgDelegationResponse, map[string]any{
			"status": "refused", "reason": reason, "error": msg, "origin": m.Payload["origin"],
		})
	}
	if !config.FabricAcceptSpawnEnabled() {
		refuse("spawn_refused", "this machine does not accept sessions from other machines (settings fabric.acceptSpawn is false)")
		return
	}
	if why := in.srv.cannotRun(); why != "" {
		refuse("no_provider", "this machine has no model provider that is ready: "+why)
		return
	}
	p := m.Payload
	prompt := payloadString(p, "prompt", "input")
	if prompt == "" {
		refuse("invalid", "payload.prompt is required")
		return
	}
	body := remoteSpawnBody{
		Prompt: prompt, Name: payloadString(p, "name"), ProjectDir: payloadString(p, "project_dir"),
		Model: payloadString(p, "model"), Effort: payloadString(p, "effort"),
		PermissionMode: payloadString(p, "permission_mode"), Isolation: payloadString(p, "isolation"),
	}
	if ws, ok := p["workspace"].(map[string]any); ok {
		body.Workspace = &runtime.SpawnWorkspace{Dir: payloadString(ws, "dir")}
		if g, ok := ws["git"].(map[string]any); ok {
			if payloadString(g, "bundle_id") != "" {
				refuse("invalid", "workspace.git.bundle_id cannot be sent through the fabric; give workspace.dir or workspace.git.url")
				return
			}
			body.Workspace.Git = &runtime.SpawnGitRepo{URL: payloadString(g, "url"), Ref: payloadString(g, "ref")}
		}
	}
	origin := core.SpawnOrigin{Host: "fabric:" + m.Source.MachineID, SessionID: m.Source.SessionID}
	if o, ok := p["origin"].(map[string]any); ok {
		origin.TaskID = payloadString(o, "task_id")
		origin.ToolCallID = payloadString(o, "tool_call_id")
	}
	// The notice reaches the spawner as a task.completed envelope on its
	// own machine, not through this machine's notifySpawner.
	origin.Notify = false
	dir, err := in.srv.remote.prepareWorkspace(ctx, body)
	if err != nil {
		refuse("workspace", err.Error())
		return
	}
	sp := &spawner{exec: in.srv.executor, task: &core.Task{Metadata: map[string]string{}}, session: &core.Session{}}
	req := runtime.SpawnRequest{
		Prompt: prompt, Name: body.Name, Model: body.Model, Effort: body.Effort,
		PermissionMode: body.PermissionMode, Isolation: body.Isolation, ToolCallID: origin.ToolCallID,
	}
	res, err := sp.spawnHere(ctx, req, spawnHow{origin: origin, dir: dir, meta: replyMeta(m)})
	if err != nil {
		refuse("spawn_failed", err.Error())
		return
	}
	slog.Info("fabric: started a session for another machine", "session_id", res.SessionID, "task_id", res.TaskID, "from", m.Source.MachineID)
	in.reply(ctx, m, core.Party{SessionID: res.SessionID}, core.MsgDelegationResponse, map[string]any{
		"status": "accepted", "session_id": res.SessionID, "task_id": res.TaskID, "name": res.Name,
		"project_dir": res.ProjectDir, "worktree": res.Worktree, "origin": p["origin"],
	})
}

// cancel stops the named task (payload.task_id), else every running turn
// of the session.
func (in *inbox) cancel(ctx context.Context, m *core.Message, hosted string) {
	from := partyFor(m.Destination)
	sess, err := in.hostedSession(ctx, m, hosted)
	if err != nil {
		in.reply(ctx, m, from, core.MsgTaskFailed, map[string]any{"reason": "no_session", "error": err.Error()})
		return
	}
	from.SessionID = sess.ID
	var ids []string
	if id := payloadString(m.Payload, "task_id"); id != "" {
		t, err := in.srv.Store.GetTask(ctx, id)
		if err != nil || t.SessionID != sess.ID {
			in.reply(ctx, m, from, core.MsgTaskFailed, map[string]any{"reason": "no_task", "error": "task " + id + " is not a task of session " + sess.ID})
			return
		}
		if !t.State.Terminal() {
			ids = append(ids, id)
		}
	} else {
		for _, t := range (&spawner{exec: in.srv.executor}).topTasks(ctx, sess.ID) {
			if !t.State.Terminal() {
				ids = append(ids, t.ID)
			}
		}
	}
	for _, id := range ids {
		in.srv.executor.Cancel(id)
	}
	in.reply(ctx, m, from, core.MsgTaskAccepted, map[string]any{"status": "cancelling", "session_id": sess.ID, "task_ids": ids})
}

// closeSession closes the session as POST /v1/sessions/{id}/close does,
// stopping its running turns first.
func (in *inbox) closeSession(ctx context.Context, m *core.Message, hosted string) {
	from := partyFor(m.Destination)
	sess, err := in.hostedSession(ctx, m, hosted)
	if err != nil {
		in.reply(ctx, m, from, core.MsgTaskFailed, map[string]any{"reason": "no_session", "error": err.Error()})
		return
	}
	from.SessionID = sess.ID
	for _, t := range (&spawner{exec: in.srv.executor}).topTasks(ctx, sess.ID) {
		if !t.State.Terminal() {
			in.srv.executor.Cancel(t.ID)
		}
	}
	for range 5 {
		cur, err := in.srv.Store.GetSession(ctx, sess.ID)
		if err != nil {
			break
		}
		cur.SetBackground(false)
		cur.Status = core.SessionStopped
		cur.UpdatedAt = core.Now()
		if err = in.srv.Store.UpdateSession(ctx, cur, cur.Version); err == nil || !errors.Is(err, store.ErrConflict) {
			break
		}
	}
	_ = in.fab.Registry().Unregister(ctx, sess.ID)
	if in.srv.executor.onChange != nil {
		in.srv.executor.onChange(apiSessionChanged(sess.ID))
	}
	in.reply(ctx, m, from, core.MsgSessionStatus, map[string]any{"status": string(core.SessionStopped), "session_id": sess.ID})
}

// replyFabric answers the fabric request that started task, when one did:
// task.completed or task.failed to the requester's machine (PRD-014).
func (e *Executor) replyFabric(ctx context.Context, task *core.Task, session *core.Session, outcome, text string) {
	in := e.srv.inbox
	if in == nil || task == nil {
		return
	}
	told := map[[2]string]bool{}
	for _, to := range append([]map[string]string{task.Metadata}, e.srv.shells.TakeReplies(task.SessionID, task.ID, outcome == "cancelled")...) {
		who := [2]string{to[metaAMPReplyMachine], to[metaAMPReplySession]}
		if who[0] != "" && !told[who] {
			told[who] = true
			in.sendAnswer(ctx, task, session, to, outcome, text)
		}
	}
}

// sendAnswer sends a turn's end to the one session that to names.
func (in *inbox) sendAnswer(ctx context.Context, task *core.Task, session *core.Session, to map[string]string, outcome, text string) {
	typ := core.MsgTaskCompleted
	payload := map[string]any{"session_id": task.SessionID, "task_id": task.ID, "outcome": outcome}
	if outcome == "completed" {
		out := text
		if len(out) > ampResultMax {
			payload["truncated"] = true
			payload["output_bytes"] = len(out)
			out = capText(out, ampResultMax)
		}
		payload["output"] = out
	} else {
		typ = core.MsgTaskFailed
		payload["reason"] = outcome
		payload["error"] = text
	}
	if s := to[metaAMPReplySession]; s != "" {
		payload["reply_to_session"] = s
	}
	from := core.Party{SessionID: task.SessionID, AgentID: task.AgentID}
	if session != nil && session.Title != "" {
		payload["name"] = session.Title
	}
	in.send(context.WithoutCancel(ctx), &core.Message{
		CorrelationID: to[metaAMPCorrelation],
		Source:        from,
		Destination:   core.Party{MachineID: to[metaAMPReplyMachine]},
		Type:          typ,
		Payload:       payload,
		Delivery:      core.Delivery{Mode: to[metaAMPDelivery]},
	})
}
