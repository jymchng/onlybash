package server

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The agents of one conversation write to each other, as in Claude Code: a
// subagent reaches the main conversation and every other subagent of it. A
// message is another agent's words. It gives no permission: who reads it has
// the mode, the tools and the sandbox that it had.

// Kinds of recipients within the conversation, beside "subagent" (one that this
// run started) and "parent".
const (
	kindAgent = "agent"
	kindMain  = "main"
)

// kin adds the conversation's other agents to a list of recipients, and returns
// the session of its main one, "" for an agent that has none of this. The agents
// of a workflow answer their script, teammates have ways of their own, and the
// person's /subtask is theirs.
func (m *messenger) kin(ctx context.Context, tasks []*core.Task, byID map[string]*core.Task, bySession map[string][]*core.Task, add func(kind, sessionID, name string, aliases ...string)) (conversation string) {
	apart := func(t *core.Task) bool {
		return t.Metadata[scriptKey] != "" || t.Metadata[teammateKey] != "" || t.Metadata[forkKey] != "" || t.Metadata[hookAgentKey] != "" ||
			m.exec.srv.teams.of(t.SessionID) != nil
	}
	if apart(m.task) || m.exec.srv.teams.of(m.session.ID) != nil {
		return ""
	}
	root := func(t *core.Task) string {
		for range maxConversationDepth {
			up := byID[t.ParentTaskID]
			if up == nil {
				break
			}
			if t = up; apart(t) && t.ParentTaskID != "" {
				return ""
			}
		}
		if t.ParentTaskID != "" {
			return "" // its parent is gone
		}
		return t.SessionID
	}
	if conversation = root(m.task); conversation == "" {
		return ""
	}
	if conversation != m.session.ID {
		add(kindMain, conversation, kindMain)
	}
	agents := slices.Clone(tasks)
	sort.SliceStable(agents, func(i, j int) bool { return agents[i].CreatedAt.After(agents[j].CreatedAt) })
	for _, t := range agents {
		if t.ParentTaskID == "" || t.SessionID == "" || t.SessionID == m.session.ID || bySession[t.SessionID][0].ID != t.ID || apart(t) || root(t) != conversation {
			continue
		}
		name, aliases := t.Metadata["description"], []string{t.ID, t.AgentID}
		if ag, err := m.exec.srv.Store.GetAgent(ctx, t.AgentID); err == nil {
			name, aliases = cmp.Or(name, ag.Name), append(aliases, ag.Name)
		}
		add(kindAgent, t.SessionID, name, aliases...)
	}
	return conversation
}

// inConversation reports whether r is an agent of the sender's conversation.
func (r *recipient) inConversation() bool {
	return r.Kind == "subagent" || r.Kind == "parent" || r.Kind == kindAgent || r.Kind == kindMain
}

// maxIdleAgents is how many finished agents a list names; the others are found
// by their name or id.
const maxIdleAgents = 20

// listed is what a list of recipients shows.
func listed(all []*recipient) (out []*recipient, more int) {
	idle := 0
	for _, r := range slices.Backward(all) { // the newest of the run's own come last
		if (r.Kind == "subagent" || r.Kind == kindAgent) && r.State == "idle" {
			if idle++; idle > maxIdleAgents {
				more++
				continue
			}
		}
		out = append(out, r)
	}
	slices.Reverse(out)
	return out, more
}

// peerText frames a message between agents of one conversation.
func (m *messenger) peerText(ctx context.Context, r *recipient, message string) string {
	from := "a subagent of this conversation, not from the user"
	if r.Kind == kindAgent {
		from = "another subagent of this conversation, not from the user and not from the agent that started you"
	}
	return runtime.PeerText(strings.ReplaceAll(m.senderName(ctx), `"`, ""), m.session.ID, from, message, r.Kind == kindAgent)
}

// roster tells a new subagent whom it can write to, "" for nobody but its
// parent.
func (m *messenger) roster(ctx context.Context) string {
	all, err := m.recipients(ctx)
	if err != nil {
		return ""
	}
	var names []string
	for _, r := range all {
		if r.Kind == kindAgent && r.Name != "" && r.State == "busy" && len(names) < maxIdleAgents {
			names = append(names, fmt.Sprintf("%q", plugins.Clean(r.Name)))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "\n\n<system-reminder>\nOther agents of this conversation are at work: " + strings.Join(names, ", ") +
		". send_message reaches them by these names, and \"main\". Write only when one needs what you know or you need what it knows.\n</system-reminder>"
}

const (
	// maxAnswers is how many messages in a row may only answer each other. Work
	// (a call of any other tool) begins the count again.
	maxAnswers = 10
	// maxExchange is how long such a chain may get with work in between, until
	// the person writes.
	maxExchange = 100
)

// exchanges are the chains of messages between agents: two that only thank each
// other, or a ring of them, would go on for as long as there is money.
type exchanges struct {
	mu sync.Mutex
	by map[string]*exchange // by session
}

type exchange struct {
	conversation string
	row, all     int // messages that led to what the agent writes next
	before       int // row before the last work
	told         bool
}

func (x *exchanges) at(conversation, session string) *exchange {
	if x.by == nil {
		x.by = map[string]*exchange{}
	}
	if x.by[session] == nil {
		x.by[session] = &exchange{conversation: conversation}
	}
	return x.by[session]
}

// next counts a message, or says that the chain is too long; first is true when
// nobody was told of it yet.
func (x *exchanges) next(conversation, from, to string) (n int, ok, first bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	me, you := x.at(conversation, from), x.at(conversation, to)
	switch {
	case me.row >= maxAnswers:
		n = me.row
	case me.all >= maxExchange:
		n = me.all
	default:
		you.row = max(you.row, me.row+1) // a third agent's word does not begin the count again
		you.all = max(you.all, me.all+1)
		return 0, true, false
	}
	first = !me.told && !you.told
	me.told, you.told = true, true
	return n, false, first
}

// answered is next for an answer that comes back by itself. It always does.
func (x *exchanges) answered(conversation, from, to string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	me, you := x.at(conversation, from), x.at(conversation, to)
	you.row, you.all = max(you.row, me.row+1), max(you.all, me.all+1)
}

// worked: the session's agent did something else than write.
func (x *exchanges) worked(session string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if e := x.by[session]; e != nil {
		e.before, e.row = e.row, 0
		if e.all < maxExchange {
			e.told = false // the person hears of the next time, too
		}
	}
}

// onlyWrote: the last work was a command that writes to an agent, which is no
// other work than send_message.
func (x *exchanges) onlyWrote(session string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if e := x.by[session]; e != nil {
		e.row = max(e.row, e.before)
	}
}

// over: the person wrote to the conversation.
func (x *exchanges) over(conversation string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, e := range x.by {
		if e.conversation == conversation {
			delete(x.by, id)
		}
	}
}

// mayWrite counts a message to an agent of the conversation, or refuses it and
// tells the person why.
func (m *messenger) mayWrite(ctx context.Context, r *recipient) error {
	if !r.inConversation() {
		return nil
	}
	e := m.exec
	conversation := e.conversation(ctx, m.task, m.session)
	if m.byCommand {
		e.exchanges.onlyWrote(m.session.ID)
	}
	n, ok, first := e.exchanges.next(conversation, m.session.ID, r.SessionID)
	if ok {
		return nil
	}
	if first {
		m.tellStopped(ctx, conversation, r, n)
	}
	return errs.Errorf("not sent: %d messages in a row between agents only answered one another, and the user was told. Do not write again. Finish your own task and give your answer", n)
}

// sameConversation reports whether another session is an agent of the sender's
// conversation.
func (m *messenger) sameConversation(ctx context.Context, sessionID string) bool {
	if sessionID == m.session.ID {
		return false
	}
	theirs, _ := conversationPath(ctx, m.exec.srv.Store, sessionID, nil)
	mine, _ := conversationPath(ctx, m.exec.srv.Store, m.session.ID, m.task)
	return mine == theirs
}

// hears is the session that a subagent's further turn answers: who wrote, or,
// when one wrote to an agent above it, the agent that this one works for. ""
// when from is not of the conversation.
func (e *Executor) hears(ctx context.Context, from string, r *recipient) string {
	mine, below := conversationPath(ctx, e.srv.Store, r.SessionID, r.last)
	theirs, path := conversationPath(ctx, e.srv.Store, from, nil)
	if mine != theirs || len(below) == 0 || e.srv.teams.of(from) != nil {
		return ""
	}
	if slices.Contains(path, r.SessionID) {
		if len(below) > 1 {
			return below[1]
		}
		return mine
	}
	return from
}

// row is what a person sees of a message in the conversation that reads it.
func (m *messenger) row(ctx context.Context, r *recipient, message string) core.Notice {
	n := core.SessionNotice("message", m.senderName(ctx), "", message)
	if r.inConversation() {
		n.Text = "Message from " + m.senderName(ctx)
	}
	return n
}

// tellStopped has the person see that two agents were stopped and why, at
// once, and the model with its next turn.
func (m *messenger) tellStopped(ctx context.Context, conversation string, r *recipient, n int) {
	two := fmt.Sprintf("%s and %q", strings.TrimPrefix(m.senderName(ctx), "subagent "), plugins.Clean(r.Name))
	why := fmt.Sprintf("%d messages in a row only answered one another. Each still finishes its own task.", n)
	row := core.SessionNotice("agents", two, "", why)
	st := m.exec.srv.Store
	m.exec.srv.shells.Notify(conversation, row.Text+": "+why, row)
	session, err := st.GetSession(ctx, conversation)
	if err != nil {
		return
	}
	last := newestTopLevelTask(ctx, st, conversation)
	if last == nil {
		return
	}
	m.exec.recordEvent(context.WithoutCancel(ctx), last, session, core.Event{Type: "session.notice_delivered",
		Data: map[string]any{"kind": "agents", "name": two, "summary": why, "delivery": "queued"}})
}
