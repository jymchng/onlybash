package server

// messenger delivers send_message for one run. It reaches the run's own
// subagents, the agent that spawned this one, and the other sessions this
// daemon keeps. A recipient that is working gets the message as a notice
// before its next model call; an idle one gets a new task in its session.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/teamtask"
)

type messenger struct {
	exec    *Executor
	task    *core.Task
	session *core.Session
}

var _ runtime.Messenger = (*messenger)(nil)

// maxSessions bounds how many other sessions are listed.
const maxSessions = 30

// recipient is a runtime.Recipient with what delivery needs.
type recipient struct {
	runtime.Recipient
	agentID string
	aliases []string
	last    *core.Task     // the session's newest task
	mirror  *core.Session  // a session on another host (PRD-012)
	origin  *originSession // a session on the machine that started this one
}

func (m *messenger) Recipients(ctx context.Context) ([]runtime.Recipient, error) {
	all, err := m.recipients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]runtime.Recipient, len(all))
	for i, r := range all {
		out[i] = r.Recipient
		if path := m.exec.srv.ctl.path(r.SessionID); path != "" {
			out[i].Socket = ctlsock.Address(path)
		}
	}
	return out, nil
}

func (m *messenger) recipients(ctx context.Context) ([]*recipient, error) {
	st := m.exec.srv.Store
	tasks, err := st.ListTasks(ctx, store.TaskFilter{NoTexts: true})
	if err != nil {
		return nil, err
	}
	bySession := map[string][]*core.Task{}
	byID := map[string]*core.Task{}
	for _, t := range tasks {
		byID[t.ID] = t
		if t.SessionID != "" {
			bySession[t.SessionID] = append(bySession[t.SessionID], t)
		}
	}
	for _, ts := range bySession {
		sort.Slice(ts, func(i, j int) bool { return ts[i].CreatedAt.Before(ts[j].CreatedAt) })
	}
	mine := map[string]bool{}
	for _, t := range bySession[m.session.ID] {
		mine[t.ID] = true
	}
	mine[m.task.ID] = true

	var out []*recipient
	seen := map[string]bool{m.session.ID: true}
	add := func(kind, sessionID, name string, aliases ...string) {
		if sessionID == "" || seen[sessionID] {
			return
		}
		seen[sessionID] = true
		ts := bySession[sessionID]
		r := &recipient{Recipient: runtime.Recipient{Name: name, Kind: kind, SessionID: sessionID, State: "idle"}, aliases: aliases}
		for _, t := range ts {
			if !t.State.Terminal() {
				r.State = "busy"
			}
		}
		if len(ts) > 0 {
			r.last = ts[len(ts)-1]
			r.agentID = r.last.AgentID
		}
		out = append(out, r)
	}

	// Sessions on the machine that started this one. First: on a cluster the
	// store has them too, but they do not run here.
	for _, o := range m.origins(bySession[m.session.ID]) {
		id := o.address()
		seen[id], seen[o.session] = true, seen[o.session] || o.fabric
		out = append(out, &recipient{Recipient: runtime.Recipient{Name: id, Kind: "remote", SessionID: id},
			aliases: []string{o.session}, origin: &o})
	}
	if m.exec.srv.teamsOn() {
		lead := m.session.ID
		if me := m.exec.srv.teams.of(lead); me != nil {
			lead = me.lead
			add("lead", lead, teamtask.Lead, "parent")
		}
		for _, mate := range m.exec.srv.teams.members(lead) {
			if !seen[mate.SessionID] {
				seen[mate.SessionID] = true
				out = append(out, &recipient{Recipient: mate})
			}
		}
	}
	// The agent that spawned this one.
	if p := byID[m.task.ParentTaskID]; p != nil {
		add("parent", p.SessionID, "parent", p.AgentID)
	}
	// This run's subagents (children of any task in this session).
	for _, t := range tasks {
		if t.ParentTaskID == "" || !mine[t.ParentTaskID] {
			continue
		}
		name := t.Metadata["description"]
		if ag, err := st.GetAgent(ctx, t.AgentID); err == nil {
			if name == "" {
				name = ag.Name
			}
			add("subagent", t.SessionID, name, t.ID, ag.ID, ag.Name)
		} else {
			add("subagent", t.SessionID, name, t.ID, t.AgentID)
		}
	}
	// Other sessions on this machine, newest first; subagent sessions of
	// other runs are left out.
	sessions, err := st.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return out, nil
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
	n := 0
	for _, s := range sessions {
		if n >= maxSessions {
			break
		}
		ts := bySession[s.ID]
		if len(ts) == 0 || ts[0].ParentTaskID != "" {
			continue
		}
		name := s.Title
		if name == "" {
			if ag, err := st.GetAgent(ctx, s.AgentID); err == nil {
				name = ag.Name
			}
		}
		add("session", s.ID, name)
		n++
	}
	// Sessions started on other hosts, by their mirrors here.
	for _, s := range sessions {
		if s.Remote == nil || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		state := "idle"
		if st := s.Remote.Status; st == mirrorRunning || st == mirrorNeedsInput {
			state = "busy"
		}
		name := s.Remote.Host + ":" + firstNonEmpty(s.Title, s.Remote.SessionID)
		out = append(out, &recipient{
			Recipient: runtime.Recipient{Name: name, Kind: "remote", SessionID: s.ID, State: state},
			aliases:   []string{s.Remote.Host + ":" + s.Remote.SessionID},
			mirror:    s,
		})
	}
	return out, nil
}

// sendRemote forwards a message to a session on another host: into its
// running turn, else as a new turn there. The text says the answer comes
// back by itself (the turn's completion notice), so the remote session need
// not reply with send_message, and the address to write to at other times.
func (m *messenger) sendRemote(ctx context.Context, r *recipient, message string) (*runtime.Delivery, error) {
	hub := m.exec.srv.remote
	mirror := r.mirror
	host := mirror.Remote.Host
	c, chk, err := hub.reg.Usable(ctx, host, true)
	if err != nil {
		return nil, err
	}
	machine := ""
	if m.exec.srv.Config != nil {
		machine = m.exec.srv.Config.MachineID
	}
	backTo := ""
	if contains(chk.Capabilities, "messages.back") {
		backTo = machine + ":" + m.session.ID
	}
	text := remoteText(m.senderName(ctx), m.session.ID+" on host "+machine, backTo, message)
	d := &runtime.Delivery{To: r.Name, SessionID: mirror.ID}
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": mirror.Remote.SessionID})
	if err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	var running *core.Task
	for _, t := range tasks {
		if t.ParentTaskID == "" && !t.State.Terminal() && (running == nil || t.CreatedAt.After(running.CreatedAt)) {
			running = t
		}
	}
	rs, err := c.GetSession(ctx, mirror.Remote.SessionID)
	if err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	limit := limitThere(m.modeNow(ctx), rs.EffectiveMode)
	// A turn that is running keeps its mode. In a looser one than the sender's,
	// or one that is not known, the message gets a turn of its own after it.
	if running != nil && limit == "" {
		if err := hub.asks(ctx, mirror.ID, m.session.ID, running.ID); err != nil {
			return nil, errs.Errorf("message %s: %w", r.Name, err)
		}
		queued, id := false, core.NewID("msg_")
		post := func(ctx context.Context, c *client.Client) (err error) {
			queued, err = c.PostFromAgent(ctx, mirror.Remote.SessionID, running.ID, id, machine+":"+m.session.ID, text)
			return err
		}
		once := contains(chk.Capabilities, api.CapabilityMessagesOnce)
		if once {
			err = hub.untilAnswered(ctx, host, post)
		} else {
			err = post(ctx, c)
		}
		if !queued && !unreachable(err) { // else it may have arrived
			hub.unjoin(ctx, mirror.ID, m.session.ID, running.ID)
		}
		if !once && client.Unanswered(err) { // not sent again: the host would take it twice
			err = mayHaveArrived(err, host)
		}
		if err != nil {
			return nil, errs.Errorf("message %s: %w", r.Name, err)
		}
		if queued {
			d.Status = "queued"
			hub.follow(host)
			return d, nil
		}
	} else if err := hub.asks(ctx, mirror.ID, m.session.ID, ""); err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	meta := map[string]string{"message_from": machine + ":" + m.session.ID, InteractiveKey: "true", runtime.UnattendedKey: "true"}
	if backTo != "" {
		meta[readsMessagesKey] = "true"
	}
	if dir := mirror.Remote.ProjectDir; dir != "" {
		meta[ProjectDirKey] = dir
	}
	if limit != "" {
		meta[metaModeCeiling] = string(limit)
	}
	var ref *client.TaskRef
	key := "msg:" + randomHex(8)
	err = hub.untilAnswered(ctx, host, func(ctx context.Context, c *client.Client) (err error) {
		ref, err = c.SubmitTask(ctx, rs.AgentID, client.TaskSubmit{Input: text, SessionID: rs.ID, Metadata: meta}, key)
		return err
	})
	if err != nil {
		return nil, errs.Errorf("message %s: %w", r.Name, err)
	}
	d.Status, d.TaskID = "started", host+":"+ref.TaskID
	hub.follow(host)
	return d, nil
}

// remoteText frames a message to a session on another machine. from says
// where the sender is; backTo, when set, is the address that reaches it.
func remoteText(name, from, backTo, message string) string {
	text := fmt.Sprintf("Message from %s (session %s). The answer you give in this turn goes back to the sender when the turn ends; there is no need to reply with send_message.", name, from)
	if backTo != "" {
		text += fmt.Sprintf(" To write to it at another time: send_message to=%q.", backTo)
	}
	return text + "\n\n" + message
}

func (m *messenger) Send(ctx context.Context, to, message string) (*runtime.Delivery, error) {
	if path, ok := ctlsock.ParseAddress(to); ok {
		return m.sendSocket(ctx, to, path, message)
	}
	if d, err := m.sendTeam(ctx, to, message); d != nil || err != nil {
		return d, err
	}
	all, err := m.recipients(ctx)
	if err != nil {
		return nil, err
	}
	r, alike := matchRecipient(all, to)
	if len(alike) > 0 {
		return nil, errs.Errorf("%d agents are called %q. Write to one by its session id: %s", len(alike), to, strings.Join(alike, ", "))
	}
	if r == nil {
		names := make([]string, 0, len(all))
		for _, c := range all {
			names = append(names, fmt.Sprintf("%s (%s, %s)", c.Name, c.Kind, c.SessionID))
		}
		back := ""
		if m.fromElsewhere() {
			back = ". To the session on another machine that asked for this turn, its final answer goes back by itself"
		}
		if len(names) == 0 {
			return nil, errs.Errorf("no agent called %q: there is no one to message yet%s", to, back)
		}
		return nil, errs.Errorf("no agent called %q; you can message: %s%s", to, strings.Join(names, ", "), back)
	}
	if r.origin != nil {
		return m.sendBack(ctx, r, message)
	}
	if r.mirror != nil && r.mirror.Remote.Via == mirrorViaFabric {
		return m.sendFabric(ctx, r, message)
	}
	if r.mirror != nil {
		return m.sendRemote(ctx, r, message)
	}
	if err := m.exec.noMessages(ctx, r.SessionID); err != nil {
		return nil, err
	}
	frame := runtime.MessageText
	if r.Kind == "subagent" {
		frame = runtime.SubagentText
	}
	text := frame(m.senderName(ctx), m.session.ID, message)
	d := &runtime.Delivery{To: r.Name, SessionID: r.SessionID}
	var extra map[string]string
	if r.Kind == "session" && !m.answers(r) {
		if d.Mode, err = m.exec.senderCeiling(ctx, m.modeNow(ctx), r); err != nil {
			return nil, err
		}
		if d.Mode != "" {
			extra = map[string]string{metaModeCeiling: string(d.Mode)}
		}
	}
	id, err := "", errSessionBusy
	if r.State != "busy" {
		// Asked again under the gate: two messages at once start one turn.
		id, err = m.exec.startTurnWith(ctx, r, text, m.session.ID, turnStart{extra: extra, admit: func() error { return m.exec.srv.turns.free(ctx, r.SessionID) }})
	}
	if errors.Is(err, errSessionBusy) {
		if r.State != "busy" && extra != nil { // the turn that has just begun may do more than the sender
			return nil, errs.Errorf("%s has just begun another turn: send the message again", r.Name)
		}
		if m.exec.srv.shells == nil {
			return nil, errs.Errorf("%s is busy and messages cannot be queued", r.Name)
		}
		m.exec.queueMessage(r.SessionID, &runtime.SessionMessage{Text: text, From: m.session.ID,
			Row: core.SessionNotice("message", m.senderName(ctx), "", message)})
		d.Status = "queued"
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	d.Status, d.TaskID = "started", id
	return d, nil
}

// sendSocket writes to a session's control socket: a session of another
// daemon, or a peer's reply_to address. This session's own socket goes as
// reply_to, so the recipient can answer.
func (m *messenger) sendSocket(ctx context.Context, to, path, message string) (*runtime.Delivery, error) {
	req := ctlsock.Request{Op: "send", Message: message, From: m.senderName(ctx), Mode: string(m.modeNow(ctx))}
	if own := m.exec.srv.ctl.ensure(m.session.ID); own != "" {
		if own == path {
			return nil, errs.Errorf("%s is this session's own socket", to)
		}
		req.ReplyTo = ctlsock.Address(own)
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := ctlsock.Call(cctx, path, req)
	if err != nil {
		return nil, errs.Errorf("message %s: %w", to, err)
	}
	return &runtime.Delivery{To: to, SessionID: resp.SessionID, Status: resp.Status, TaskID: resp.TaskID, Mode: core.PermissionMode(resp.PermissionMode)}, nil
}

// matchRecipient finds `to` by session id, name or alias (case ignored),
// or as a unique name prefix. alike are the agents of one kind that share the
// name, if there are several: a guess would leave the message with the wrong one.
func matchRecipient(all []*recipient, to string) (r *recipient, alike []string) {
	want := strings.ToLower(strings.TrimSpace(to))
	// A session id names exactly one recipient: it wins over names and
	// aliases, which other agents may share.
	for _, r := range all {
		if strings.ToLower(r.SessionID) == want {
			return r, nil
		}
	}
	var hit *recipient
	for _, r := range all {
		same := func(name string) bool { return strings.ToLower(name) == want }
		if !same(r.Name) && !slices.ContainsFunc(r.aliases, same) || hit != nil && r.Kind != hit.Kind {
			continue
		}
		if hit == nil {
			hit = r
		}
		alike = append(alike, fmt.Sprintf("%s (%s)", r.SessionID, cmp.Or(r.State, "state not known")))
	}
	if len(alike) > 1 {
		return nil, alike
	}
	if hit != nil {
		return hit, nil
	}
	for _, r := range all {
		if want != "" && strings.HasPrefix(strings.ToLower(r.Name), want) {
			if hit != nil {
				return nil, nil // ambiguous
			}
			hit = r
		}
	}
	return hit, nil
}

// senderName is how the recipient sees this agent.
func (m *messenger) senderName(ctx context.Context) string {
	if d := m.task.Metadata["description"]; d != "" {
		return fmt.Sprintf("subagent %q", d)
	}
	if m.session.Title != "" {
		return fmt.Sprintf("session %q", m.session.Title)
	}
	if ag, err := m.exec.srv.Store.GetAgent(ctx, m.task.AgentID); err == nil && ag.Name != "" {
		return fmt.Sprintf("agent %q", ag.Name)
	}
	return "another agent"
}

// startMessageTurn runs a message as a new task in r's session; from is
// recorded as the task's message_from (a session id or a socket address).
func (e *Executor) startMessageTurn(ctx context.Context, r *recipient, text, from string) (string, error) {
	return e.startMessageTurnMeta(ctx, r, text, from, nil)
}

// startMessageTurnMeta is startMessageTurn with extra task metadata (a
// fabric request's reply address, PRD-014, or the sender's mode).
//
//go:noinline
func (e *Executor) startMessageTurnMeta(ctx context.Context, r *recipient, text, from string, extra map[string]string) (string, error) {
	return e.startTurnWith(ctx, r, text, from, turnStart{extra: extra})
}

// turnStart is how a turn in an existing session starts.
type turnStart struct {
	extra map[string]string
	// taskID names the task; "" makes a new id.
	taskID string
	// admit, when set, runs under the session's gate before the task is
	// created; its error stops the turn.
	admit func() error
	// edit adjusts the task before it is stored.
	edit func(*core.Task)
	// run, when set, runs the stored task in place of start.
	run func(*core.Task) error
}

func (e *Executor) startTurnWith(ctx context.Context, r *recipient, text, from string, how turnStart) (string, error) {
	extra := how.extra
	if r.agentID == "" {
		return "", errs.Errorf("%s has no agent to run the message", r.Name)
	}
	ag, err := e.srv.Store.GetAgent(ctx, r.agentID)
	if err != nil {
		return "", errs.Errorf("load %s's agent: %w", r.Name, err)
	}
	meta := map[string]string{"message_from": from}
	exec := ag.Execution
	if r.last != nil {
		for _, k := range append([]string{ProjectDirKey, SettingsDirKey, "description", "delegated", "worktree", "worktree_branch", "effort", effortOwnKey, runtime.EffortFixedKey}, agentFieldKeys...) {
			if v := r.last.Metadata[k]; v != "" {
				meta[k] = v
			}
		}
		inheritRestrictions(meta, r.last)
		// Still that phase's subagent, or a turn that goes on with what an
		// agent in a narrower mode asked for.
		if md := r.last.Metadata; md["delegated"] == "true" || md["message_from"] != "" && md[core.MetaWorkflowRunID] == "" {
			inheritCeiling(meta, r.last, e.srv.modes)
		}
		if r.last.Execution.Mode != "" {
			exec = r.last.Execution
		}
	}
	if err := e.carryAsking(ctx, meta, r); err != nil {
		return "", err
	}
	if e.hasMode(r.SessionID) {
		exec.PermissionMode = "" // the session's current one, not the last turn's
	}
	for k, v := range extra {
		meta[k] = v
	}
	t := &core.Task{
		ID:           core.NewID(core.PrefixTask),
		AgentID:      ag.ID,
		SessionID:    r.SessionID,
		ParentTaskID: "",
		State:        core.TaskCreated,
		Input:        text,
		Execution:    exec,
		Metadata:     meta,
		CreatedAt:    core.Now(),
		Version:      1,
	}
	if r.last != nil {
		t.ParentTaskID = r.last.ParentTaskID // a subagent stays its parent's
	}
	accepted, err := t.State.TransitionTo(core.TaskAccepted)
	if err != nil {
		return "", err
	}
	t.State, t.AcceptedAt = accepted, nowPtr()
	if how.taskID != "" {
		t.ID = how.taskID
	}
	if how.edit != nil {
		how.edit(t)
	}
	if err := e.srv.turns.create(ctx, t, how.admit); err != nil {
		return "", err
	}
	if how.run != nil {
		return t.ID, how.run(t)
	}
	e.comesBack(ctx, r, from, t)
	if err := e.start(context.WithoutCancel(ctx), t); err != nil {
		e.cameBack(t.ID, "", err)
		return "", err
	}
	return t.ID, nil
}

// carryAsking lets a turn that no client started ask where the session's
// client would have asked: of the person, in the terminal that shows the
// session, or of nobody. Without it a permission request goes to the approval
// queue, which no terminal shows, and the turn waits there unseen. The client's
// own task says which, not the last one: that may be another such turn.
func (e *Executor) carryAsking(ctx context.Context, meta map[string]string, r *recipient) error {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: r.SessionID})
	if err != nil {
		return errs.Errorf("read the tasks of %s: %w", r.Name, err)
	}
	from := cmp.Or(clientTask(tasks), r.last)
	if from == nil {
		return nil
	}
	for _, k := range []string{InteractiveKey, PromptUserKey, NoApprovalQueueKey} {
		if v := from.Metadata[k]; v != "" {
			meta[k] = v
		}
	}
	if meta[InteractiveKey] == "true" || meta[PromptUserKey] == "true" {
		meta[runtime.UnattendedKey] = "true" // the person may not be looking now
	}
	return nil
}
