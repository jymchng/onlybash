package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow/saved"
)

// ShellList is the GET /v1/sessions/{session_id}/shells response.
type ShellList struct {
	Shells []runtime.ShellInfo `json:"shells"`
}

// SetShells installs the background-shell registry the shell routes serve.
func (s *Server) SetShells(r *runtime.Shells) { s.shells = r }

// MessagePost is the POST /v1/sessions/{session_id}/messages body.
type MessagePost struct {
	// ID, when set, comes back in the user.message event that reports the
	// message was read; a new one is made otherwise.
	ID   string `json:"id,omitempty"`
	Text string `json:"text"`
	// FileMentions and NamedFiles are the "@file" mentions and the absolute
	// paths that the person typed in Text (see the task metadata of the same
	// names).
	FileMentions []string `json:"file_mentions,omitempty"`
	NamedFiles   []string `json:"named_files,omitempty"`
}

func (s *Server) mountShellRoutes(r chi.Router) {
	// A message typed while a turn runs: the run reads it at its next tool
	// boundary (user.message event). 409 when no turn is running; send it
	// as a task then. ?task_id= names the turn, for a session with two; it is
	// not in the body because older servers refuse unknown fields; nor are
	// ?from_agent=true, for a message that no person wrote, and
	// ?shell_output=true, for a "!" command with its output. ?from= says which
	// agent; ?stays=true that nobody will send the message again.
	r.Post("/sessions/{session_id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var body MessagePost
		if err := decodeJSON(w, r, &body); err != nil {
			respondError(w, r, err)
			return
		}
		if strings.TrimSpace(body.Text) == "" {
			respondError(w, r, errBadRequest("text is required"))
			return
		}
		if r.URL.Query().Get("from_agent") == "true" && r.URL.Query().Get("shell_output") != "true" || s.fromProgram(r) {
			if err := s.takesNoMessages(r.Context(), chi.URLParam(r, "session_id")); err != nil {
				respondError(w, r, err)
				return
			}
		}
		if _, err := s.limitOf(r, chi.URLParam(r, "session_id"), true); err != nil {
			respondError(w, r, err)
			return
		}
		if body.ID == "" {
			body.ID = core.NewID("msg_")
		} else if r.URL.Query().Get("from_agent") == "true" && r.URL.Query().Get("shell_output") != "true" && s.countedBefore(r.Context(), chi.URLParam(r, "session_id"), body.ID) {
			writeJSON(w, http.StatusAccepted, map[string]string{"id": body.ID, "status": "queued"})
			return
		}
		if s.shells == nil || !s.shells.PostUserMessage(chi.URLParam(r, "session_id"), runtime.UserMessage{ID: body.ID, Text: body.Text, TaskID: r.URL.Query().Get("task_id"), NotTyped: r.URL.Query().Get("from_agent") == "true" || s.fromProgram(r), Shell: r.URL.Query().Get("shell_output") == "true", FileMentions: body.FileMentions, NamedFiles: body.NamedFiles, From: r.URL.Query().Get("from"), Stays: r.URL.Query().Get("stays") == "true"}) {
			respondError(w, r, errConflict("no turn is running in this session; submit the message as a task"))
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"id": body.ID, "status": "queued"})
	})
	// Takes back messages that the turn has not read yet; ?id= for each. The
	// answer names those that it will not read.
	r.Delete("/sessions/{session_id}/messages", func(w http.ResponseWriter, r *http.Request) {
		ids := r.URL.Query()["id"]
		if len(ids) == 0 {
			respondError(w, r, errBadRequest("id is required"))
			return
		}
		writeJSON(w, http.StatusOK, map[string][]string{"withdrawn": s.shells.WithdrawUserMessages(chi.URLParam(r, "session_id"), ids)})
	})
	// The terminal that sent these messages leaves; ?id= for each. One that the
	// turn does not read gets a turn of its own.
	r.Post("/sessions/{session_id}/messages/leave", func(w http.ResponseWriter, r *http.Request) {
		s.shells.LeaveUserMessages(chi.URLParam(r, "session_id"), r.URL.Query()["id"])
		w.WriteHeader(http.StatusNoContent)
	})
	r.Post("/sessions/{session_id}/shell-output", s.personsOwn(s.keepShellOutput))
	r.Get("/sessions/{session_id}/team-tasks", s.getTeamTasks)
	r.Get("/sessions/{session_id}/shells", func(w http.ResponseWriter, r *http.Request) {
		out := ShellList{Shells: []runtime.ShellInfo{}}
		if s.shells != nil {
			sid := chi.URLParam(r, "session_id")
			out.Shells = s.shells.List(sid)
			if s.turns != nil && s.turns.WakeHeld(r.Context(), sid) {
				for i := range out.Shells {
					out.Shells[i].WakeHeld = out.Shells[i].Background && out.Shells[i].EndedAt != nil && !out.Shells[i].Notified
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	r.Post("/sessions/{session_id}/own-commands", s.onlyPerson(s.takeOwnCommand))
	r.Get("/shells/{shell_id}", s.notOwnToPrograms(func(w http.ResponseWriter, r *http.Request) {
		if s.shells == nil {
			respondError(w, r, errNotFound("shell"))
			return
		}
		id := chi.URLParam(r, "shell_id")
		var (
			info runtime.ShellInfo
			ok   bool
		)
		if q := r.URL.Query(); q.Has("offset") {
			// Only the output since offset (PRD-048).
			offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
			if err != nil || offset < 0 {
				respondError(w, r, errBadRequest("offset must be a non-negative integer"))
				return
			}
			most := 0
			if v := q.Get("max_bytes"); v != "" {
				if most, err = strconv.Atoi(v); err != nil || most < 0 {
					respondError(w, r, errBadRequest("max_bytes must be a non-negative integer"))
					return
				}
			}
			info, ok = s.shells.ReadOutput(id, offset, most)
		} else {
			info, ok = s.shells.Get(id)
		}
		if !ok {
			respondError(w, r, errNotFound("shell"))
			return
		}
		writeJSON(w, http.StatusOK, info)
	}))
	r.Post("/shells/{shell_id}/kill", s.notOwnToPrograms(func(w http.ResponseWriter, r *http.Request) {
		if s.shells == nil {
			respondError(w, r, errNotFound("shell"))
			return
		}
		info, ok := s.shells.Get(chi.URLParam(r, "shell_id"))
		if !ok {
			respondError(w, r, errNotFound("shell"))
			return
		}
		info, _ = s.shells.Kill(info.ID) // an ended shell is left as it is
		writeJSON(w, http.StatusOK, info)
	}))
	// A workflow's run (PRD-081): p, r and s in /workflows.
	r.Post("/shells/{shell_id}/pause", s.onRun(func(id string, _ *http.Request) (any, error) { return s.shells.PauseScript(id) }))
	r.Post("/shells/{shell_id}/resume", s.onRun(func(id string, _ *http.Request) (any, error) { return s.shells.ResumeScript(id) }))
	r.Post("/shells/{shell_id}/agents/{agent}/restart", s.onRun(func(id string, r *http.Request) (any, error) {
		n, err := strconv.Atoi(chi.URLParam(r, "agent"))
		if err != nil {
			return nil, errBadRequest("the agent is a number")
		}
		return map[string]int{"restarted": n}, s.shells.RestartScriptAgent(id, n)
	}))
	r.Post("/shells/{shell_id}/save", func(w http.ResponseWriter, r *http.Request) {
		var body WorkflowSave
		if err := decodeJSON(w, r, &body); err != nil {
			respondError(w, r, err)
			return
		}
		s.onRun(func(id string, _ *http.Request) (any, error) {
			path, err := s.shells.SaveScript(id, body.Project, body.Overwrite)
			if errors.Is(err, saved.ErrExists) {
				return map[string]any{"path": path, "exists": true}, nil
			}
			return map[string]any{"path": path}, err
		})(w, r)
	})
	// ctrl+b: move the shells the task's turn is waiting on to the background.
	r.Post("/tasks/{task_id}/background", func(w http.ResponseWriter, r *http.Request) {
		n := 0
		if s.shells != nil {
			n = s.shells.Background(chi.URLParam(r, "task_id"))
		}
		writeJSON(w, http.StatusOK, map[string]int{"backgrounded": n})
	})
}

// WorkflowSave is the POST /v1/shells/{shell_id}/save body: keep the script of
// a workflow's run in the project, or else in the person's own folder.
type WorkflowSave struct {
	Project bool `json:"project"`
	// Overwrite replaces another script in the file.
	Overwrite bool `json:"overwrite"`
}

func (s *Server) onRun(do func(id string, r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.shells == nil {
			respondError(w, r, errNotFound("shell"))
			return
		}
		out, err := do(chi.URLParam(r, "shell_id"), r)
		var known *apiError
		switch {
		case errors.Is(err, runtime.ErrNoRun):
			err = errNotFound("workflow run")
		case err != nil && !errors.As(err, &known):
			err = errConflict(err.Error())
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
