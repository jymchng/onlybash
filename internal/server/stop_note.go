package server

import (
	"path/filepath"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/workflow"
)

// stopNotes keeps which workflow runs a person stopped until the store has it
// (card #500): empty files RUN@cancelled and RUN@paused in the folder stops.
type stopNotes struct{ notes noteFiles }

func (s *Server) stopNotes() workflow.StopNotes {
	if s.Config.DataDir == "" {
		return nil
	}
	return stopNotes{noteFiles{filepath.Join(s.Config.DataDir, "stops")}}
}

func (n stopNotes) Keep(runID string, state core.WorkflowRunState) error {
	return n.notes.keep(runID, string(state))
}

func (n stopNotes) Drop(runID string) { n.notes.drop(runID) }

// Noted is the state a run was stopped in. Of two, which a kill in between can
// leave, cancelled counts.
func (n stopNotes) Noted(runID string) (state core.WorkflowRunState, err error) {
	all, err := n.notes.read()
	for _, what := range all[runID] {
		if state != core.WorkflowCancelled {
			state = core.WorkflowRunState(what)
		}
	}
	return state, err
}
