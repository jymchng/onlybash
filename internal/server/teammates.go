package server

// Teammates (card #416): subagents with a name that stay. One that is through
// with its turn is idle, the lead hears its answer, and a message to its name
// starts it again in the same conversation. They end with the lead's session.

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/teamtask"
)

const (
	// teammateKey is the task metadata with a teammate's name.
	teammateKey = "teammate"
	// maxTeammates bounds a team. Claude Code documents no limit.
	maxTeammates = 32
	// maxTeamMessages bounds what the agents of a team write to each other
	// before the person writes to the lead again, so that no two of them
	// answer each other for ever.
	maxTeamMessages = 200
)

var teammateName = lazyregexp.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

// teammateKept is what a teammate's later turns take over from its first,
// besides what startTurnWith takes for every session.
var teammateKept = []string{teammateKey, "background", PromptUserKey, runtime.UnattendedKey, NoApprovalQueueKey,
	runtime.SkipCriticalRmKey, runtime.SkipMountedRmKey, fallbackModelKey}

type teammate struct {
	name, lead, session string
	first               string          // the task it was started with
	turns               map[string]bool // its turns that are not through
}

type team struct {
	members  []*teammate
	messages int
}

func (g *team) member(name string) *teammate {
	for _, m := range g.members {
		if strings.EqualFold(m.name, name) {
			return m
		}
	}
	return nil
}

// teams are the teams of this daemon. Whether a teammate works is decided
// under mu, so that no message is left between two turns and none starts a
// second one.
type teams struct {
	mu      sync.Mutex
	byLead  map[string]*team
	session map[string]*teammate
}

func newTeams() *teams { return &teams{byLead: map[string]*team{}, session: map[string]*teammate{}} }

// of is the teammate that works in session, nil for none.
func (t *teams) of(session string) *teammate {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.session[session]
}

// join adds a teammate whose first turn, task, is about to start.
func (t *teams) join(lead, name, session, task string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.byLead[lead]
	if g == nil {
		g = &team{}
	}
	switch {
	case !teammateName.MatchString(name), strings.Contains(" lead parent main ", " "+strings.ToLower(name)+" "):
		return errs.Errorf("%q cannot name a teammate: use up to 40 letters, digits, dots, - or _, and not lead, parent or main", name)
	case g.member(name) != nil:
		return errs.Errorf("there is a teammate called %q already: write to it with send_message, or choose another name", name)
	case len(g.members) >= maxTeammates:
		return errs.Errorf("the team has %d teammates, the most it can have: give the work to one of them with send_message", maxTeammates)
	}
	m := &teammate{name: name, lead: lead, session: session, first: task, turns: map[string]bool{task: true}}
	g.members = append(g.members, m)
	t.byLead[lead], t.session[session] = g, m
	return nil
}

// quit removes a teammate that never began.
func (t *teams) quit(session string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m := t.session[session]; m != nil {
		delete(t.session, session)
		g := t.byLead[m.lead]
		if i := slices.Index(g.members, m); i >= 0 {
			g.members = append(g.members[:i], g.members[i+1:]...)
		}
	}
}

// began records a turn that somebody else started, such as the person's.
func (t *teams) began(session, task string) *teammate {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.session[session]
	if m == nil || m.turns[task] {
		return nil
	}
	m.turns[task] = true
	return m
}

// over records the end of a turn; nil when it was not the turn of a teammate
// that is still in a team.
func (t *teams) over(session, task string) *teammate {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.session[session]
	if m == nil || !m.turns[task] {
		return nil
	}
	delete(m.turns, task)
	return m
}

// take claims an idle teammate for the turn task; false while it works or
// when it has left.
func (t *teams) take(m *teammate, task string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session[m.session] != m || len(m.turns) > 0 {
		return false
	}
	m.turns[task] = true
	return true
}

// members are the teammates of lead as they came, with whether each works.
func (t *teams) members(lead string) (out []runtime.Recipient) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g := t.byLead[lead]; g != nil {
		for _, m := range g.members {
			r := runtime.Recipient{Name: m.name, Kind: "teammate", SessionID: m.session, State: "idle"}
			if len(m.turns) > 0 {
				r.State = "busy"
			}
			out = append(out, r)
		}
	}
	return out
}

// find is the member of lead's team called to, and whether the message
// counts: no more than maxTeamMessages do before the person writes again.
func (t *teams) find(lead, to string) (*teammate, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.byLead[lead]
	if g == nil {
		return nil, nil
	}
	m := g.member(to)
	if s := t.session[to]; m == nil && s != nil && s.lead == lead {
		m = s
	}
	if m == nil && !strings.EqualFold(to, teamtask.Lead) {
		return nil, nil
	}
	if g.messages++; g.messages > maxTeamMessages {
		return nil, errs.Errorf("not sent: the agents of this team wrote %d messages since the person last wrote to the lead. End your turn with what you have", maxTeamMessages)
	}
	return m, nil
}

// personWrote lets the team of lead write on.
func (t *teams) personWrote(lead string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if g := t.byLead[lead]; g != nil {
		g.messages = 0
	}
}

// leave dissolves the team of lead and returns who was in it.
func (t *teams) leave(lead string) (out []*teammate) {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if g := t.byLead[lead]; g != nil {
		out = g.members
		for _, m := range out {
			delete(t.session, m.session)
		}
		delete(t.byLead, lead)
	}
	return out
}

// sendTeam delivers a message within a team. sent is nil when `to` names
// nobody there.
func (m *messenger) sendTeam(ctx context.Context, to, message string) (sent *runtime.Delivery, err error) {
	s := m.exec.srv
	if !s.teamsOn() {
		return nil, nil
	}
	lead, from := m.session.ID, teamtask.Lead
	if me := s.teams.of(lead); me != nil {
		lead, from = me.lead, me.name
	}
	mate, err := s.teams.find(lead, to)
	if err != nil {
		return nil, err
	}
	text := runtime.TeamText(from, message)
	row := core.SessionNotice("message", from, "", message)
	if mate == nil {
		if !strings.EqualFold(to, teamtask.Lead) || from == teamtask.Lead {
			return nil, nil
		}
		s.shells.NotifyWake(lead, text, row)
		return &runtime.Delivery{To: teamtask.Lead, SessionID: lead, Status: "queued"}, nil
	}
	if mate.session == m.session.ID {
		return nil, errs.Errorf("%s is you", mate.name)
	}
	d := &runtime.Delivery{To: mate.name, SessionID: mate.session, Status: "queued"}
	if id := core.NewID(core.PrefixTask); s.teams.take(mate, id) {
		d.Status, d.TaskID = "started", id
		return d, m.exec.startTeammate(ctx, mate, id, text, m.session.ID)
	}
	// It reads this before its next step. If its turn ends just now, the end
	// of the turn or this notice, whichever is later, starts another.
	s.shells.NotifyWake(mate.session, text, row)
	return d, nil
}

// wakeTeammate starts an idle teammate for what it has not read.
func (e *Executor) wakeTeammate(m *teammate) {
	kind := e.srv.shells.PendingWake(m.session)
	id := core.NewID(core.PrefixTask)
	if kind == "" || !e.srv.teams.take(m, id) {
		return
	}
	if err := e.startTeammate(context.Background(), m, id, core.WakeInput(kind), m.lead); err != nil {
		slog.Warn("wake a teammate", "name", m.name, "err", err)
	}
}

// startTeammate runs text as the turn id of a teammate, which take reserved. It
// goes the way of a subagent's run: its prompts reach the person at the lead,
// its cost counts there, and stopping it is the same.
func (e *Executor) startTeammate(ctx context.Context, m *teammate, id, text, from string) error {
	ctx = context.WithoutCancel(ctx)
	first, err := e.srv.Store.GetTask(ctx, m.first)
	if err != nil {
		e.srv.teams.over(m.session, id)
		return err
	}
	first.SessionID = m.session
	extra := map[string]string{}
	for _, k := range teammateKept {
		if v := first.Metadata[k]; v != "" {
			extra[k] = v
		}
	}
	if c := e.leadMode(ctx, m, first); c != "" {
		extra[metaModeCeiling] = string(c)
	}
	r := &recipient{Recipient: runtime.Recipient{Name: m.name, SessionID: m.session}, agentID: first.AgentID, last: first}
	_, err = e.startTurnWith(ctx, r, text, from, turnStart{extra: extra, taskID: id, run: func(t *core.Task) error {
		agent, err := e.srv.Store.GetAgent(ctx, t.AgentID)
		if err != nil {
			return err
		}
		e.srv.shells.AgentStarted(m.lead)
		run, untrack := e.trackChild(ctx, id)
		if e.srv.teams.of(m.session) == nil {
			e.Cancel(id) // the team ended while this began
		}
		go func() {
			e.executeTracked(run, t, agent, 1, nil)
			untrack()
			e.teammateOver(m.session, id, true)
		}()
		return nil
	}})
	if err != nil {
		e.srv.teams.over(m.session, id)
	}
	return err
}

// leadMode is the most a teammate may do: the mode the lead has now, within
// what bounded the teammate's first turn.
func (e *Executor) leadMode(ctx context.Context, m *teammate, first *core.Task) core.PermissionMode {
	mode, ok := e.srv.modes.Get(m.lead)
	if !ok {
		mode = first.Execution.PermissionMode
	}
	if c := first.Metadata[metaModeCeiling]; c != "" {
		mode = core.NarrowPermissionMode(mode, core.PermissionMode(c))
	}
	return mode
}

// teammateOver ends a turn: the lead hears how (tell), and what came in
// meanwhile starts the next.
func (e *Executor) teammateOver(session, id string, tell bool) {
	m := e.srv.teams.over(session, id)
	if m == nil {
		return // endTeam has seen to it
	}
	ctx := context.Background()
	t, err := e.srv.Store.GetTask(ctx, id)
	if err == nil && t.State == core.TaskCancelled {
		err = context.Canceled
	} else if err == nil && t.State != core.TaskCompleted {
		err = errs.Errorf("%s", cmp.Or(t.Error, string(t.State)))
	}
	if err != nil {
		e.release(m)
	}
	if tell {
		answer := ""
		if t != nil {
			answer = t.Result
		}
		e.srv.shells.TeammateIdle(m.lead, m.name, answer, err)
	}
	e.wakeTeammate(m)
}

// release frees what a teammate has not finished of the shared list.
func (e *Executor) release(m *teammate) {
	if gave, err := e.srv.teamTasks.Of(m.lead).Release(m.name); err != nil {
		slog.Warn("give back a teammate's tasks", "name", m.name, "err", err)
	} else if gave {
		e.teamChanged(m.lead)
	}
}

// endTeam stops the teammates of a lead whose session ended, with what they
// started, and dissolves the team. Its task list stays.
func (e *Executor) endTeam(ctx context.Context, lead string) {
	ctx = context.WithoutCancel(ctx)
	defer e.srv.teamTasks.Drop(lead)
	for _, m := range e.srv.teams.leave(lead) {
		e.release(m)
		for id := range m.turns {
			e.Cancel(id)
			if id != m.first { // whose end the task tool hears of
				e.srv.shells.AgentGone(lead)
			}
		}
		e.asyncHooks.End(m.session)
		tasks, err := api.SessionTaskTree(ctx, e.srv.Store, m.session)
		if err != nil {
			slog.Warn("end a teammate", "name", m.name, "err", err)
		}
		for _, t := range tasks {
			if !t.State.Terminal() {
				e.Cancel(t.ID)
			}
			for _, sh := range e.srv.shells.List(cmp.Or(t.SessionID, m.session)) {
				if sh.State == runtime.ShellRunning {
					e.srv.shells.Kill(sh.ID)
				}
			}
		}
	}
}

// teamBudget is the lead's budget for a turn of its teammate: what the
// whole conversation cost, with every agent in it, counts.
func (s *Server) teamBudget(ctx context.Context, lead string, tally *runTally, limit float64) *runtime.SessionBudget {
	roots := func() []*core.Task {
		tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: lead, Roots: true})
		if err != nil {
			slog.Warn("read what the team has cost", "session_id", lead, "err", err)
		}
		return tasks
	}
	for _, t := range roots() {
		if t.Execution.Unlimited {
			return nil // the person lifted it
		}
	}
	if limit <= 0 {
		return nil
	}
	return &runtime.SessionBudget{LimitUSD: limit, Earlier: func() float64 {
		sum := s.ledger.other(lead, false)
		for _, t := range roots() {
			if t.Spent != nil {
				sum += t.Spent.OthersUSD
				if t.Spent.CostUSD != nil {
					sum += *t.Spent.CostUSD
				}
			}
		}
		tally.mu.Lock() // the run adds its own cost to this
		defer tally.mu.Unlock()
		return max(0, sum-sumSpending(tally.rows).CostUSD)
	}}
}
