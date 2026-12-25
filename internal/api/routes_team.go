package api

import (
	"net/http"

	"github.com/jymchng/onlybash/internal/teamtask"
)

// TeamTasks gives the task list that a conversation shares with its agents.
type TeamTasks interface {
	TeamTasks(session string) ([]*teamtask.Task, error)
}

// SetTeamTasks installs the lists behind GET /v1/sessions/{session_id}/team-tasks.
func (s *Server) SetTeamTasks(t TeamTasks) { s.teamTasks = t }

func (s *Server) getTeamTasks(w http.ResponseWriter, r *http.Request) {
	tasks := []*teamtask.Task{}
	if s.teamTasks != nil {
		list, err := s.teamTasks.TeamTasks(pathID(r, "session_id"))
		if err != nil {
			respondError(w, r, err)
			return
		}
		tasks = append(tasks, list...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}
