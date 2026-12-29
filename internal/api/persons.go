package api

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// A program that a command, a hook or an MCP server started (fromProgram) may
// use OnlyBash: start conversations, go on with them, and in those that only
// such programs wrote in, all that a person may do. In a conversation of the
// person it does not decide for them: it answers no question there, loosens no
// permission mode and does not rewrite what was said.

// onlyThePerson refuses the request of a program.
func (s *Server) onlyThePerson(r *http.Request) error {
	why := s.whyNoPerson(r)
	if !ofProgram(why) { // what ran has ended since the first look
		why = FromHidden
	}
	return NewError(http.StatusForbidden, "only_the_person", "nothing is changed: only you can do this, from a terminal or a script of your own, and "+why)
}

// programsSessions are the conversations that programs made and in which
// nobody has sent a prompt yet.
type programsSessions struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (p *programsSessions) add(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		p.ids = map[string]bool{}
	}
	p.ids[id] = true
}

func (p *programsSessions) has(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ids[id]
}

// persons reports whether a conversation is the person's: anything but one in
// which programs sent every prompt. A subagent's is that of the conversation
// above it.
func (s *Server) persons(ctx context.Context, id string) (bool, error) {
	for range 32 {
		tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{SessionID: id})
		if err != nil {
			return true, err
		}
		if len(tasks) == 0 {
			return !s.programs.has(id), nil
		}
		above := ""
		for _, t := range tasks {
			if t.ParentTaskID != "" {
				above = t.ParentTaskID
			} else if t.Metadata[core.MetaFromProgram] == "" {
				return true, nil
			}
		}
		if above == "" {
			return false, nil
		}
		t, err := s.deps.Store.GetTask(ctx, above)
		if err != nil {
			return true, err
		}
		if t.SessionID == id {
			return false, nil // a subagent in the conversation itself, all else is said
		}
		id = t.SessionID
	}
	return true, nil
}

// decidesFor refuses a request of a program that decides for the person in the
// conversation id, and says why.
func (s *Server) decidesFor(r *http.Request, id string) error {
	if !s.fromProgram(r) {
		return nil
	}
	switch is, err := s.persons(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound) || err == nil && is:
		return s.onlyThePerson(r)
	default:
		return err
	}
}

// decidesAbout is decidesFor for the conversation of a task.
func (s *Server) decidesAbout(r *http.Request, taskID string) error {
	if !s.fromProgram(r) {
		return nil
	}
	t, err := s.deps.Store.GetTask(r.Context(), taskID)
	if err != nil {
		return s.onlyThePerson(r)
	}
	return s.decidesFor(r, t.SessionID)
}

// decidesForAgent is decidesFor for every conversation with an agent.
func (s *Server) decidesForAgent(r *http.Request, agentID string) error {
	if !s.fromProgram(r) {
		return nil
	}
	sessions, err := s.deps.Store.ListSessions(r.Context(), store.SessionFilter{AgentID: agentID})
	for _, sess := range sessions {
		if err == nil {
			err = s.decidesFor(r, sess.ID)
		}
	}
	return err
}

// loosens reports whether the mode m permits more than the one of a
// conversation; more than manual, when that is not known.
func (s *Server) loosens(ctx context.Context, id string, m core.PermissionMode) bool {
	was := s.sessionPermissionMode(ctx, id)
	if was == "" {
		was = core.PermManual
	}
	return m != "" && m != was && core.NarrowPermissionMode(m, was) == was
}

// personsOwn wraps a handler that decides something in the conversation of its
// path, or, without one there, something that holds for more than one.
func (s *Server) personsOwn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := error(nil)
		if id := pathID(r, "session_id"); id != "" {
			err = s.decidesFor(r, id)
		} else if run := pathID(r, "run_id"); run != "" && s.workflows != nil && s.fromProgram(r) {
			got, werr := s.workflows.Get(r.Context(), run)
			if err = werr; err == nil {
				err = s.decidesFor(r, got.SessionID)
			}
		} else if s.fromProgram(r) {
			err = s.onlyThePerson(r)
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		next(w, r)
	}
}

// onlyPerson wraps a handler that approves what may hold for every later
// conversation too.
func (s *Server) onlyPerson(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.fromProgram(r) {
			respondError(w, r, s.onlyThePerson(r))
			return
		}
		next(w, r)
	}
}

// takesNoMessages refuses what an agent or its program sends to a restricted
// conversation (--restricted).
func (s *Server) takesNoMessages(ctx context.Context, id string) error {
	sess, err := s.deps.Store.GetSession(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case sess.Restricted:
		return errUnprocessable("this conversation is restricted (--restricted): it takes no messages from others")
	}
	return nil
}
