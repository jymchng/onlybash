package server

// The requesting side of fabric work (PRD-014): spawn_session(host:
// "<machine_id>") on a clustered server sends a task.delegation.request to
// that machine's inbox, records a mirror when it is accepted, and turns the
// task.completed / task.failed that comes back into the spawner's notice
// (PRD-010). send_message reaches a fabric mirror with task.submit, and
// session_status stop sends task.delegation.cancel.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// fabricPingWait bounds how long a machine has to answer health.ping.
var fabricPingWait = 2 * time.Second

// fabricAliveFor is how long a machine's pong is trusted.
const fabricAliveFor = time.Minute

// fabricMachine reports whether host names another machine of the cluster
// this server can reach through the fabric (and no remoteHosts entry): its
// inbox consumer answered a health.ping in the last minute, or does now.
func (s *Server) fabricMachine(ctx context.Context, host string) bool {
	if s.inbox == nil || host == "" || host == s.Fabric.MachineID() || strings.ContainsAny(host, ".*> ") {
		return false
	}
	if s.remote != nil {
		if _, ok := s.remote.reg.Config(host); ok {
			return false
		}
	}
	return s.inbox.ping(ctx, host)
}

// ping asks machine's inbox for a health.pong.
func (in *inbox) ping(ctx context.Context, machine string) bool {
	in.mu.Lock()
	at, ok := in.alive[machine]
	in.mu.Unlock()
	if ok && time.Since(at) < fabricAliveFor {
		return true
	}
	corr := core.NewID(core.PrefixMessage)
	in.markAsked(machine)
	wait := in.await(corr)
	defer in.forget(corr)
	err := in.fab.Send(ctx, &core.Message{
		ProtocolVersion: core.ProtocolVersion, MessageID: corr, CorrelationID: corr,
		Source:      core.Party{AgentID: "onlybash-machine", MachineID: in.fab.MachineID()},
		Destination: core.Party{MachineID: machine}, Type: core.MsgHealthPing,
		Delivery:  core.Delivery{Mode: core.DeliveryBestEffort, ExpiresAt: time.Now().Add(fabricPingWait)},
		Timestamp: core.Now(),
	})
	if err != nil {
		return false
	}
	timer := time.NewTimer(fabricPingWait)
	defer timer.Stop()
	select {
	case ans := <-wait:
		if ans.Type != core.MsgHealthPong || ans.Source.MachineID != machine {
			return false
		}
		in.mu.Lock()
		in.alive[machine] = time.Now()
		in.mu.Unlock()
		return true
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// markAsked remembers that this server addressed machine, so its signed
// answers are accepted even when it has no live session in the registry.
func (in *inbox) markAsked(machine string) {
	in.mu.Lock()
	in.asked[machine] = time.Now()
	in.mu.Unlock()
}

// spawnFabric asks machine host to start the session and waits for its
// answer.
func (sp *spawner) spawnFabric(ctx context.Context, req runtime.SpawnRequest) (*runtime.SpawnResult, error) {
	srv := sp.exec.srv
	in := srv.inbox
	host := strings.TrimSpace(req.Host)
	if req.ToolCallID != "" {
		if prev := sp.findRemoteSpawned(ctx, host, req.ToolCallID); prev != nil {
			return prev, nil
		}
	}
	if req.Workspace != nil && req.Workspace.Git != nil && req.Workspace.Git.FromLocal {
		return nil, errs.Errorf("workspace.git.from_local cannot go through the cluster fabric; machine %q needs workspace.dir or workspace.git.url", host)
	}
	// Register the spawner so the target sees a live session of this
	// machine as the source.
	if srv.Fabric != nil && sp.session != nil && sp.session.ID != "" {
		ttl := 30 * time.Second
		if srv.Config != nil && srv.Config.LeaseTTL > 0 {
			ttl = srv.Config.LeaseTTL
		}
		reg := *sp.session
		if reg.MachineID == "" {
			reg.MachineID = srv.Fabric.MachineID()
		}
		if reg.Endpoint.Subject == "" {
			reg.Endpoint.Subject = core.SubjectFor(reg.ID)
		}
		if err := srv.Fabric.Registry().Register(ctx, &reg, ttl); err != nil {
			slog.Warn("register spawner for a fabric request", "session_id", reg.ID, "err", err)
		}
	}
	payload := map[string]any{
		"prompt": req.Prompt, "name": req.Name, "project_dir": req.ProjectDir, "model": req.Model,
		"effort": req.Effort, "permission_mode": req.PermissionMode, "isolation": req.Isolation,
		"origin": map[string]any{
			"session_id": sp.session.ID, "task_id": sp.task.ID, "tool_call_id": req.ToolCallID, "notify": req.Notify,
		},
	}
	if w := req.Workspace; w != nil {
		ws := map[string]any{"dir": w.Dir}
		if w.Git != nil {
			ws["git"] = map[string]any{"url": w.Git.URL, "ref": w.Git.Ref}
		}
		payload["workspace"] = ws
	}
	corr := core.NewID(core.PrefixMessage)
	key := ""
	if req.ToolCallID != "" {
		key = "fabric-spawn:" + sp.session.ID + ":" + req.ToolCallID
	}
	m := &core.Message{
		ProtocolVersion: core.ProtocolVersion,
		MessageID:       corr,
		CorrelationID:   corr,
		Source:          core.Party{SessionID: sp.session.ID, AgentID: sp.session.AgentID, MachineID: srv.Fabric.MachineID()},
		Destination:     core.Party{MachineID: host},
		Type:            core.MsgDelegationRequest,
		Payload:         payload,
		Delivery:        core.Delivery{Mode: fabricDeliveryMode(srv)},
		Timestamp:       core.Now(),
		IdempotencyKey:  key,
	}
	in.markAsked(host)
	wait := in.await(corr)
	defer in.forget(corr)
	if err := srv.Fabric.Send(ctx, m); err != nil {
		return nil, errs.Errorf("ask machine %q: %w", host, err)
	}
	timer := time.NewTimer(fabricSpawnWait)
	defer timer.Stop()
	select {
	case ans := <-wait:
		if ans.Type != core.MsgDelegationResponse {
			return nil, errs.Errorf("machine %q answered %s: %s", host, ans.Type, payloadString(ans.Payload, "error"))
		}
		if payloadString(ans.Payload, "status") != "accepted" {
			return nil, errs.Errorf("machine %q refused: %s", host, firstNonEmpty(payloadString(ans.Payload, "error"), payloadString(ans.Payload, "reason"), "no reason given"))
		}
		res := &runtime.SpawnResult{
			SessionID: host + ":" + payloadString(ans.Payload, "session_id"), TaskID: host + ":" + payloadString(ans.Payload, "task_id"),
			Name: req.Name, Host: host, ProjectDir: payloadString(ans.Payload, "project_dir"), Status: "started",
			Worktree: payloadString(ans.Payload, "worktree"),
		}
		sp.exec.recordEvent(ctx, sp.task, sp.session, core.Event{Type: "session.spawned", Data: map[string]any{
			"session_id": res.SessionID, "task_id": res.TaskID, "name": res.Name, "host": host, "via": mirrorViaFabric,
			"project_dir": res.ProjectDir, "tool_call_id": req.ToolCallID,
		}})
		return res, nil
	case <-timer.C:
		return nil, errs.Errorf("machine %q did not answer within %s; the session may still start there: session_status action=list shows it once it does", host, fabricSpawnWait)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fabricDeliveryMode is durable on NATS (JetStream keeps it until a
// consumer acks), best effort in process.
//
//go:noinline
func fabricDeliveryMode(s *Server) string {
	if s.Fabric != nil && s.Fabric.Transport() == "nats" {
		return core.DeliveryDurable
	}
	return core.DeliveryBestEffort
}

func (in *inbox) await(corr string) chan *core.Message {
	ch := make(chan *core.Message, 1)
	in.mu.Lock()
	in.waiters[corr] = ch
	in.mu.Unlock()
	return ch
}

func (in *inbox) forget(corr string) {
	in.mu.Lock()
	delete(in.waiters, corr)
	in.mu.Unlock()
}

// handleResponse records an answer to a request this machine sent: it
// wakes a waiting spawn, keeps the mirror current and turns a finished
// turn into the spawner's notice.
func (in *inbox) handleResponse(ctx context.Context, m *core.Message) {
	host := m.Source.MachineID
	p := m.Payload
	switch m.Type {
	case core.MsgDelegationResponse:
		if payloadString(p, "status") == "accepted" {
			in.ensureFabricMirror(ctx, m)
		}
	case core.MsgTaskAccepted:
		if sid, tid := payloadString(p, "session_id"), payloadString(p, "task_id"); sid != "" && tid != "" {
			in.updateFabricMirror(ctx, host+":"+sid, func(r *core.RemoteRef) {
				r.Status, r.LastTaskID, r.LastTaskState = mirrorRunning, tid, core.TaskAccepted
				r.LastStarted, r.LastFinished = core.Now(), time.Time{}
			})
		}
	case core.MsgTaskCompleted, core.MsgTaskFailed:
		in.finished(ctx, m)
	case core.MsgSessionStatus:
		if sid := payloadString(p, "session_id"); sid != "" && payloadString(p, "status") == string(core.SessionStopped) {
			in.updateFabricMirror(ctx, host+":"+sid, func(r *core.RemoteRef) { r.Status = mirrorStopped })
		}
	}
	in.mu.Lock()
	ch := in.waiters[m.CorrelationID]
	in.mu.Unlock()
	if ch != nil {
		select {
		case ch <- m:
		default:
		}
	}
}

// ensureFabricMirror records the session another machine accepted, so
// session_status, send_message and the agents view see it.
func (in *inbox) ensureFabricMirror(ctx context.Context, m *core.Message) {
	host, p := m.Source.MachineID, m.Payload
	sid := payloadString(p, "session_id")
	if host == "" || sid == "" {
		return
	}
	id := host + ":" + sid
	st := in.srv.Store
	if _, err := st.GetSession(ctx, id); err == nil {
		return
	}
	origin := &core.SpawnOrigin{At: core.Now(), Notify: true}
	if o, ok := p["origin"].(map[string]any); ok {
		origin.SessionID = payloadString(o, "session_id")
		origin.TaskID = payloadString(o, "task_id")
		origin.ToolCallID = payloadString(o, "tool_call_id")
		if n, ok := o["notify"].(bool); ok {
			origin.Notify = n
		}
	}
	if origin.SessionID == "" {
		origin.SessionID = payloadString(p, "reply_to_session")
	}
	now := core.Now()
	mirror := &core.Session{
		ID: id, Background: true, Title: payloadString(p, "name"), MachineID: host,
		Runtime: core.RuntimeFreehand, Status: core.SessionRunning, Workspace: payloadString(p, "project_dir"),
		Version: 1, CreatedAt: now, UpdatedAt: now, SpawnedBy: origin,
		Remote: &core.RemoteRef{Host: host, SessionID: sid, Status: mirrorRunning, Via: mirrorViaFabric,
			LastTaskID: payloadString(p, "task_id"), LastTaskState: core.TaskAccepted,
			ProjectDir: payloadString(p, "project_dir"), UpdatedAt: now},
	}
	if err := st.CreateSession(ctx, mirror); err != nil {
		if _, gerr := st.GetSession(ctx, id); gerr != nil {
			slog.Warn("fabric: record the session on another machine", "session_id", id, "err", err)
		}
		return
	}
	if in.srv.executor != nil && in.srv.executor.onChange != nil {
		in.srv.executor.onChange(apiSessionChanged(id))
	}
}

func (in *inbox) updateFabricMirror(ctx context.Context, id string, change func(*core.RemoteRef)) (*core.Session, bool) {
	if in.srv.remote == nil {
		return nil, false
	}
	m, err := in.srv.remote.updateMirror(ctx, id, func(s *core.Session) bool {
		if s.Remote == nil || s.Remote.Via != mirrorViaFabric {
			return false
		}
		change(s.Remote)
		s.Remote.UpdatedAt = core.Now()
		return true
	})
	return m, err == nil && m != nil
}

// finished records a turn's end on the mirror and delivers the notice
// once per remote task.
func (in *inbox) finished(ctx context.Context, m *core.Message) {
	host, p := m.Source.MachineID, m.Payload
	sid, tid := payloadString(p, "session_id"), payloadString(p, "task_id")
	if sid == "" || tid == "" {
		return
	}
	id := host + ":" + sid
	outcome := strings.ToLower(firstNonEmpty(payloadString(p, "outcome"), map[bool]string{true: "completed", false: "failed"}[m.Type == core.MsgTaskCompleted]))
	text := payloadString(p, "output")
	if m.Type == core.MsgTaskFailed {
		text = payloadString(p, "error", "reason")
	}
	// One answer for each session that asked: the turn's own and those whose
	// messages joined it.
	asker := payloadString(p, "reply_to_session")
	key := tid
	if asker != "" {
		key += "@" + asker
	}
	claimed := false
	mirror, ok := in.updateFabricMirror(ctx, id, func(r *core.RemoteRef) {
		claimed = false // a conflict runs this again
		if contains(r.Notified, key) || contains(r.Notified, tid) {
			return
		}
		r.Notified = append(r.Notified, key)
		if n := len(r.Notified); n > maxNotified {
			r.Notified = r.Notified[n-maxNotified:]
		}
		claimed = true
		if r.LastTaskID != tid {
			r.LastStarted = time.Time{} // its start was not heard of
		}
		r.LastTaskID, r.LastFinished = tid, core.Now()
		switch outcome {
		case "completed":
			r.Status, r.LastTaskState = mirrorIdle, core.TaskCompleted
		case "cancelled":
			r.Status, r.LastTaskState = mirrorIdle, core.TaskCancelled
		default:
			r.Status, r.LastTaskState = mirrorFailed, core.TaskFailed
		}
		r.LastBrief = previewLine(text)
		r.LastOutput = capText(text, noticeAnswerMax)
	})
	if !ok || !claimed {
		return
	}
	if by := mirror.SpawnedBy; by != nil && by.SessionID == asker && !by.Notify && !contains(mirror.Remote.Askers, asker) {
		return // the turn it was started with, and it wanted no notice
	}
	in.srv.executor.tellTurn(ctx, mirror, host+":"+tid, asker, nil, outcome, text)
}

// sendFabric forwards send_message to a session on another machine as
// task.submit: into its running turn, else as a new turn there.
func (m *messenger) sendFabric(ctx context.Context, r *recipient, message string) (*runtime.Delivery, error) {
	srv := m.exec.srv
	mirror := r.mirror
	if srv.inbox == nil || srv.remote == nil {
		return nil, errors.New("this server does not consume the cluster fabric")
	}
	machine := srv.Fabric.MachineID()
	text := remoteText(m.senderName(ctx), m.session.ID+" on machine "+machine, machine+":"+m.session.ID, message)
	if err := srv.remote.asks(ctx, mirror.ID, m.session.ID, ""); err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	corr := core.NewID(core.PrefixMessage)
	msg := &core.Message{
		ProtocolVersion: core.ProtocolVersion,
		MessageID:       corr,
		CorrelationID:   corr,
		Source:          core.Party{SessionID: m.session.ID, AgentID: m.session.AgentID, MachineID: srv.Fabric.MachineID()},
		Destination:     core.Party{SessionID: mirror.Remote.SessionID, MachineID: mirror.Remote.Host},
		Type:            core.MsgTaskSubmit,
		Payload:         map[string]any{"prompt": text, "mode": string(m.modeNow(ctx))}, // the turn there gets no looser one
		Delivery:        core.Delivery{Mode: fabricDeliveryMode(srv)},
		Timestamp:       core.Now(),
	}
	wait := srv.inbox.await(corr)
	defer srv.inbox.forget(corr)
	if err := srv.Fabric.Send(ctx, msg); err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	d := &runtime.Delivery{To: r.Name, SessionID: mirror.ID, Status: "sent"}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case ans := <-wait:
		if ans.Type == core.MsgTaskFailed {
			return nil, errs.Errorf("message %s: %s", r.Name, firstNonEmpty(payloadString(ans.Payload, "error"), payloadString(ans.Payload, "reason")))
		}
		d.Status = firstNonEmpty(payloadString(ans.Payload, "status"), "started")
		if tid := payloadString(ans.Payload, "task_id"); tid != "" {
			d.TaskID = mirror.Remote.Host + ":" + tid
		}
	case <-timer.C:
	case <-ctx.Done():
	}
	return d, nil
}

// fabricStop sends task.delegation.cancel for the session's running turns
// and waits briefly for the mirror to show the turn ended.
func (sp *spawner) fabricStop(ctx context.Context, m *core.Session) (*runtime.SpawnedSession, error) {
	srv := sp.exec.srv
	if srv.inbox == nil {
		return nil, errors.New("this server does not consume the cluster fabric")
	}
	msg := &core.Message{
		ProtocolVersion: core.ProtocolVersion,
		MessageID:       core.NewID(core.PrefixMessage),
		Source:          core.Party{SessionID: sp.session.ID, AgentID: sp.session.AgentID, MachineID: srv.Fabric.MachineID()},
		Destination:     core.Party{SessionID: m.Remote.SessionID, MachineID: m.Remote.Host},
		Type:            core.MsgDelegationCancel,
		Delivery:        core.Delivery{Mode: fabricDeliveryMode(srv)},
		Timestamp:       core.Now(),
	}
	if msg.Source.SessionID == "" {
		msg.Source.AgentID = "onlybash-machine"
	}
	if err := srv.Fabric.Send(ctx, msg); err != nil {
		return nil, errs.Errorf("stop %s: %w", m.ID, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if cur, err := srv.Store.GetSession(ctx, m.ID); err == nil {
			m = cur
		}
		if m.Remote.Status != mirrorRunning && m.Remote.Status != mirrorNeedsInput || time.Now().After(deadline) {
			return describeMirror(m), nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// fabricOutput is what this machine knows of a fabric session's answer:
// the latest one its machine reported.
func fabricOutput(m *core.Session) map[string]any {
	out := map[string]any{"session": describeMirror(m)}
	if m.Remote.LastOutput != "" {
		out["entries"] = []map[string]any{{"role": "assistant", "text": m.Remote.LastOutput}}
	} else {
		out["entries"] = []map[string]any{}
	}
	out["note"] = "sessions on other machines of the cluster report their latest answer; read the full transcript on " + m.Remote.Host
	return out
}
