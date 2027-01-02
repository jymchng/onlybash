package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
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
	ids map[string]string // and of which conversation
}

func (p *programsSessions) add(id, of string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		p.ids = map[string]string{}
	}
	p.ids[id] = of
}

func (p *programsSessions) has(id string) bool {
	_, ok := p.of(id)
	return ok
}

func (p *programsSessions) of(id string) (of string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	of, ok = p.ids[id]
	return of, ok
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

// ProgramLimit says which permission mode a turn may have at most that a
// program's request starts in a session, "" for no limit but the session's own
// mode, or why it may not. persons says that the session is a person's; one that only programs
// wrote in has no limit for a turn, but takes nothing from a program that
// speaks in a stricter mode than it does. Without a session it is the mode in
// which the program speaks.
type ProgramLimit func(r *http.Request, sessionID string, asks ProgramAsks, persons bool) (core.PermissionMode, error)

// ProgramAsks is what a program's request asks for in a session.
type ProgramAsks int

const (
	AsksTurn    ProgramAsks = iota // a turn, which can have a limit
	AsksSubtask                    // work whose answer starts one there
	AsksMessage                    // something for a turn that has its mode already
)

// SetProgramLimit installs that limit, and the metadata key of a task's mode
// ceiling.
func (s *Server) SetProgramLimit(fn ProgramLimit, ceilingKey string) {
	s.programLimit, s.ceilingKey = fn, ceilingKey
}

// SetProgramFlags installs of, the conversation whose command started the
// program that sent a request ("" when it is not known), and flags, which takes
// from a program's prompt what would allow more than the conversation does, and
// says what that was.
func (s *Server) SetProgramFlags(of func(*http.Request) string, flags func(ctx context.Context, t *core.Task, sessionID string) ([]string, error)) {
	s.programOf, s.programFlags = of, flags
}

func (s *Server) conversationOf(r *http.Request) string {
	if s.programOf == nil {
		return ""
	}
	return s.programOf(r)
}

// madeBy reports whether programs of the conversation of began the conversation
// id, and nobody but programs wrote in it.
func (s *Server) madeBy(ctx context.Context, id, of string) (bool, error) {
	if is, err := s.persons(ctx, id); is || err != nil {
		return false, err
	}
	tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{SessionID: id})
	if err != nil {
		return false, err
	}
	if len(tasks) == 0 {
		by, ok := s.programs.of(id)
		return ok && by == of, nil
	}
	first := slices.MinFunc(tasks, func(a, b *core.Task) int { return a.CreatedAt.Compare(b.CreatedAt) })
	by, ok := first.Metadata[core.MetaProgramOf]
	return ok && by == of && first.ParentTaskID == "", nil
}

// limitOf is the mode that limits what the sender of a request may have done in
// a conversation, "" for none. A program has the limits of the conversation it
// works for, as with send_message; the person, and conversations that only
// programs wrote in, have none.
func (s *Server) limitOf(r *http.Request, id string, asks ProgramAsks) (core.PermissionMode, error) {
	if s.programLimit == nil || !s.fromProgram(r) {
		return "", nil
	}
	is, err := s.persons(r.Context(), id)
	if err != nil {
		return "", err
	}
	return s.programLimit(r, id, asks, is)
}

// speaksAtMost is the mode in which the program that sent a request speaks, ""
// for a person's request.
func (s *Server) speaksAtMost(r *http.Request) (core.PermissionMode, error) {
	if s.programLimit == nil || !s.fromProgram(r) {
		return "", nil
	}
	return s.programLimit(r, "", AsksTurn, false)
}

type spokenKey struct{}

type programKey struct{}

// ProgramOf is the conversation of the program that sent a request that
// AcceptSpawn answers, "" when it is not known. ok is false for anybody else's.
func ProgramOf(ctx context.Context) (id string, ok bool) {
	id, ok = ctx.Value(programKey{}).(string)
	return id, ok
}

// SpeaksAtMost is that mode for a request that AcceptSpawn answers.
func SpeaksAtMost(ctx context.Context) core.PermissionMode {
	mode, _ := ctx.Value(spokenKey{}).(core.PermissionMode)
	return mode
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
