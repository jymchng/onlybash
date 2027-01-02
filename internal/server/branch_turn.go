package server

import (
	"context"
	"errors"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// maxCopiesBack is how many copies of copies without a turn are followed.
const maxCopiesBack = 20

// copiedTurn gives a copied session in which nobody has sent a prompt yet the
// last turn of the conversation it was copied from, as a turn of its own that
// is over: a subtask belongs to it, and it, its answer and the turn that the
// answer starts have that turn's flags, rules and folders. The original gets
// nothing. api.ErrNoConversation when there is no such turn.
func (e *Executor) copiedTurn(ctx context.Context, sessionID string) (*core.Task, error) {
	defer e.srv.turns.lock(sessionID)()
	own, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, err
	}
	if last := clientTask(own); last != nil {
		return last, nil // it came meanwhile
	}
	mode, set := e.srv.modes.Get(sessionID)
	from := sessionID
	for range maxCopiesBack {
		s, err := e.srv.Store.GetSession(ctx, from)
		if errors.Is(err, store.ErrNotFound) {
			break // the original was deleted
		} else if err != nil {
			return nil, err
		}
		if from = s.CopyOf; from == "" {
			break
		}
		if !set {
			mode, set = e.srv.modes.Get(from)
		}
		tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: from, Roots: true})
		if err != nil {
			return nil, err
		}
		last, _, _, err := standing(clientTask(tasks), tasks)
		if err != nil {
			return nil, err
		}
		if last == nil {
			continue
		}
		t := &core.Task{
			ID: core.NewID(core.PrefixTask), AgentID: last.AgentID, SessionID: sessionID, State: core.TaskCompleted,
			Input: last.Input, Execution: last.Execution, Metadata: NextTurnMetadata(last),
			CreatedAt: core.Now(), AcceptedAt: nowPtr(), StartedAt: nowPtr(), FinishedAt: nowPtr(), Version: 1,
		}
		for _, k := range []string{InteractiveKey, runtime.PipedInputKey, core.MetaFromProgram} {
			if v := last.Metadata[k]; v != "" {
				t.Metadata[k] = v
			}
		}
		// It is newer than the flags with which the copy was opened.
		if own, err := e.srv.Store.GetSession(ctx, sessionID); err != nil {
			return nil, err
		} else if own.Opened != nil {
			if err := stricter(t.Metadata, own.Opened.Metadata); err != nil {
				return nil, err
			}
		}
		if set {
			t.Execution.PermissionMode = mode
		}
		if err := e.srv.Store.CreateTask(ctx, t); err != nil {
			return nil, errs.Errorf("take over the conversation's last turn: %w", err)
		}
		return t, nil
	}
	return nil, api.ErrNoConversation
}
