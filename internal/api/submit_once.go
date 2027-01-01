package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// A request to start a turn is carried out once or not at all (card #500). One
// with an Idempotency-Key can be sent again after any error: the task's id
// comes from the key, so the store itself takes it only once, and what an
// earlier request made is found, whatever became of its answer.

// createWait is how long the store may take for a new task. The client's going
// away does not count: the task would be stored, and never start.
const createWait = 20 * time.Second

// createWaitNoKey is the same for a request without a key. A client repeats one
// that is refused as "overloaded", and that would start a second turn if the
// first was stored after all: it waits instead.
const createWaitNoKey = 5 * time.Minute

// keyedTaskPrefix begins the id of a task that a request with a key made.
const keyedTaskPrefix = core.PrefixTask + "k"

// submittedID is the id of the task that a request with key makes.
func submittedID(key string) string {
	if key == "" {
		return core.NewID(core.PrefixTask)
	}
	sum := sha256.Sum256([]byte("task.submit:" + key))
	return keyedTaskPrefix + hex.EncodeToString(sum[:12])
}

// submittedBefore answers a request that an earlier one with the same key
// made a task of. It comes before the checks of what is asked: the turn that
// runs may be the reason why they would fail now.
func (s *Server) submittedBefore(w http.ResponseWriter, r *http.Request, key, agent string, in *taskSubmit) bool {
	if key == "" {
		return false
	}
	t, err := s.findTaskByKey(r.Context(), key)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return false
	case err != nil:
		respondError(w, r, err)
	default:
		s.answerSubmitted(w, r, t, agent, in)
	}
	return true
}

// answerSubmitted answers with the task that an earlier request with this key
// made. A key that was used for something else is refused: the sender would
// take the other's turn for its own, and nobody would do what it asked.
func (s *Server) answerSubmitted(w http.ResponseWriter, r *http.Request, t *core.Task, agent string, in *taskSubmit) {
	if t.AgentID != agent || t.Input != in.Input || in.SessionID != "" && t.SessionID != in.SessionID {
		respondError(w, r, errConflict("the Idempotency-Key was used for another request; send a new one"))
		return
	}
	if t.State == core.TaskAccepted {
		s.launch(t, nil) // the request that made it may not have got that far
	}
	writeJSON(w, http.StatusAccepted, submittedRef(t))
}

// submittedRef is the answer to a request that starts a turn.
func submittedRef(t *core.Task) taskRef {
	ref := taskRef{TaskID: t.ID, State: t.State, SessionID: t.SessionID, FromProgram: t.Metadata[core.MetaFromProgram] != ""}
	if left := t.Metadata[core.MetaLeftOut]; left != "" {
		ref.LeftOut = strings.Split(left, "\n")
	}
	return ref
}

// createSubmitted stores a new task, or returns the one an earlier request with
// its key made meanwhile.
func (s *Server) createSubmitted(ctx context.Context, task *core.Task) (*core.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err // nobody waits for it any more
	}
	wait := createWait
	if task.IdempotencyKey == "" {
		wait = createWaitNoKey
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
	defer cancel()
	err := s.deps.Store.CreateTask(ctx, task)
	if errors.Is(err, store.ErrConflict) && task.IdempotencyKey != "" {
		return s.deps.Store.GetTask(ctx, task.ID)
	}
	return nil, err
}

// launch starts a submitted task beside the request; the executor records its
// own state changes, and refuses one that runs already. agent is the task's
// when it was just read, else nil.
func (s *Server) launch(task *core.Task, agent *core.Agent) {
	if s.Exec == nil {
		return
	}
	t := *task
	started := s.backlog.add(time.Now())
	s.starts.Go(func() {
		defer started()
		ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), submittedTo{}, agent), 5*time.Minute)
		defer cancel()
		if err := s.Exec(ctx, t.ID); err != nil {
			s.taskNotStarted(ctx, &t, err)
		}
	})
}

type submittedTo struct{}

// SubmittedTo is the agent with the id when the request that ctx starts a turn
// for has read it just now, else nil.
func SubmittedTo(ctx context.Context, id string) *core.Agent {
	if a, _ := ctx.Value(submittedTo{}).(*core.Agent); a != nil && a.ID == id {
		return a
	}
	return nil
}

// findTaskByKey finds the task a request with key made, also one of an older
// version, whose id does not come from the key.
func (s *Server) findTaskByKey(ctx context.Context, key string) (*core.Task, error) {
	if l, ok := s.deps.Store.(store.TaskLookupStore); ok {
		return l.FindTaskByIdempotencyKey(ctx, key)
	}
	return s.deps.Store.GetTask(ctx, submittedID(key))
}
