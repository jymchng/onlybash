package server

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// teamsOn reports whether agent teams are on (card #416): off by default, and
// only where one daemon has the person's sessions for itself.
//
//go:noinline
func (s *Server) teamsOn() bool {
	return s.ext != nil && s.ext.localProjects && envvar.Truthy("ONLYBASH_EXPERIMENTAL_AGENT_TEAMS")
}

func newTeamTasks() *teamtask.Lists { return teamtask.New(filepath.Join(config.Home(), "tasks")) }

// TeamTasks implements api.TeamTasks: the list of a conversation, with only
// the unfinished tasks that each waits for.
func (s *Server) TeamTasks(session string) ([]*teamtask.Task, error) {
	if !s.teamsOn() {
		return nil, nil
	}
	tasks, err := s.teamTasks.Of(session).All()
	return teamtask.Waiting(tasks), err
}

// teamFor is the run's place in the team of the conversation lead, nil when
// teams are off.
func (e *Executor) teamFor(lead string, session *core.Session, agent *core.Agent) *runtime.Team {
	if !e.srv.teamsOn() || lead == "" {
		return nil
	}
	me := teamtask.Lead
	mate := e.srv.teams.of(session.ID)
	if mate != nil {
		me = mate.name
	} else if session.ID != lead {
		me = agentHandle(agent, session.ID)
	}
	return &runtime.Team{Tasks: e.srv.teamTasks.Of(lead), Name: "session-" + lead, Me: me, Mate: mate != nil, Changed: func() { e.teamChanged(lead) }}
}

// agentHandle names an agent in the list. Two may be called "explorer", and a
// claim must tell them apart.
func agentHandle(agent *core.Agent, session string) string {
	return agent.Name + "-" + session[max(0, len(session)-4):]
}

// giveBack puts back on the shared list what a subagent that failed or was
// stopped had not finished, so that another one can take it.
func (d *delegator) giveBack(ctx context.Context, task *core.Task, agent *core.Agent) {
	s := d.exec.srv
	if !s.teamsOn() {
		return
	}
	ctx = context.WithoutCancel(ctx)
	stored, err := s.Store.GetTask(ctx, task.ID)
	if err != nil || stored.SessionID == "" {
		return
	}
	lead := conversationID(ctx, s.Store, stored.SessionID, stored)
	gave, err := s.teamTasks.Of(lead).Release(agentHandle(agent, stored.SessionID))
	if err != nil {
		slog.Warn("give back a subagent's tasks", "task_id", task.ID, "err", err)
	}
	if gave {
		d.exec.teamChanged(lead)
	}
}

func (e *Executor) teamChanged(lead string) {
	if e.onChange != nil {
		e.onChange(api.Notification{Type: "team.tasks", SessionID: lead})
	}
}
