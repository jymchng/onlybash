package api

import (
	"net/http"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/runtime"
)

// OwnCommandPost is the POST /v1/sessions/{session_id}/own-commands body: the
// folder name of a "!" command that a terminal offers.
type OwnCommandPost struct {
	ID string `json:"id"`
}

// takeOwnCommand takes over a "!" command of the person that runs already. The
// request names no command and starts none: what runs is in a folder that only
// a terminal of the same user made.
func (s *Server) takeOwnCommand(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) {
		return
	}
	id := pathID(r, "session_id")
	var in OwnCommandPost
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	if s.shells == nil {
		respondError(w, r, errNotFound("command"))
		return
	}
	if info, ok := s.shells.Get(runtime.OwnShellID(in.ID)); ok && info.Own && info.SessionID == id { // the answer got lost
		info.Output = ""
		writeJSON(w, http.StatusOK, info)
		return
	}
	run, err := ownshell.Take(config.Home(), in.ID)
	if err != nil {
		respondError(w, r, errNotFound("command"))
		return
	}
	writeJSON(w, http.StatusCreated, s.shells.TakeOwn(id, run))
}

// notOwnToPrograms refuses a program of an agent that reads or stops a "!"
// command of the person. The agent of its conversation has tools for that; this
// way would reach those of every other conversation too.
func (s *Server) notOwnToPrograms(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.shells != nil {
			if info, ok := s.shells.Get(pathID(r, "shell_id")); ok && info.Own && s.fromProgram(r) {
				respondError(w, r, s.onlyThePerson(r))
				return
			}
		}
		next(w, r)
	}
}
