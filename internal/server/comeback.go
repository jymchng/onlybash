package server

import (
	"cmp"
	"context"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A finished subagent that the agent which started it writes to works on in a
// turn of its own. Its answer goes back like that of its first turn, and what
// the turn costs counts in the budget of who wrote.

type comeback struct {
	within *runtime.BudgetMeter
	// The answer of a session goes to one that reads it, in a conversation.
	of, to, conversation string
	ended                func(answer string, err error)
}

// comesBack has who wrote hear how task ends, a turn of the subagent r (see
// hears). Called before the task starts, so that from does not end its turn in
// between.
func (e *Executor) comesBack(ctx context.Context, r *recipient, from string, task *core.Task) {
	if r.last == nil || r.last.ParentTaskID == "" || e.srv.shells == nil || e.srv.teams.of(r.SessionID) != nil {
		return
	}
	to := e.hears(ctx, from, r)
	if to == "" {
		return
	}
	name := "subagent"
	if ag, err := e.srv.Store.GetAgent(ctx, task.AgentID); err == nil {
		name = cmp.Or(ag.Name, name)
	}
	back := &comeback{within: runtime.BudgetOf(ctx), ended: e.srv.shells.AgentResumes(to, r.last.Metadata["description"], name),
		of: r.SessionID, to: to, conversation: e.conversation(ctx, task, &core.Session{ID: r.SessionID})}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.comebacks == nil {
		e.comebacks = map[string]*comeback{}
	}
	e.comebacks[task.ID] = back
}

// comebackOf is the task's, nil for none.
func (e *Executor) comebackOf(taskID string) *comeback {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.comebacks[taskID]
}

// cameBack delivers the end of task, once. cause is why it did not start, nil
// when it did, and left what is to be said of its worktree.
func (e *Executor) cameBack(taskID, left string, cause error) {
	e.mu.Lock()
	back := e.comebacks[taskID]
	delete(e.comebacks, taskID)
	e.mu.Unlock()
	if back == nil {
		return
	}
	answer, err := "", cause
	if err == nil {
		var t *core.Task
		if t, err = e.srv.Store.GetTask(context.Background(), taskID); err == nil {
			answer, err = t.Result, taskFailure(t)
		}
	}
	if left != "" {
		if err != nil {
			err = errs.Errorf("%w\n\n%s", err, left)
		} else {
			answer += "\n\n" + left
		}
	}
	e.exchanges.answered(back.conversation, back.of, back.to)
	back.ended(answer, err)
}

// taskFailure is why an ended task has no answer, nil when it has one.
func taskFailure(t *core.Task) error {
	switch t.State {
	case core.TaskCompleted:
		return nil
	case core.TaskCancelled:
		return runtime.ErrCancelled
	}
	return errs.Errorf("%s", cmp.Or(t.Error, string(t.State)))
}
