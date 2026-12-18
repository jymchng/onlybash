package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// taskSubmit is the request body for POST /v1/agents/{id}/tasks.
type taskSubmit struct {
	Input     string                `json:"input"`
	Execution *core.ExecutionConfig `json:"execution"`
	Metadata  map[string]string     `json:"metadata"`
	// SessionID continues an existing session so the task inherits its
	// transcript (conversation memory). Empty starts a fresh session.
	SessionID string `json:"session_id,omitempty"`
}

// taskRef is the response to a task submission.
type taskRef struct {
	TaskID    string         `json:"task_id"`
	State     core.TaskState `json:"state"`
	SessionID string         `json:"session_id,omitempty"`
}

func (s *Server) mountTaskRoutes(r chi.Router) {
	r.Post("/agents/{agent_id}/tasks", s.submitTask)
	r.Get("/tasks", s.listTasks)
	r.Get("/tasks/{task_id}", s.getTask)
	r.Get("/tasks/{task_id}/events", s.listTaskEvents)
	r.Get("/tasks/{task_id}/events/stream", s.streamTaskEvents)
	r.Get("/tasks/{task_id}/result", s.getTaskResult)
	r.Post("/tasks/{task_id}/cancel", s.cancelTask)
	r.Post("/tasks/{task_id}/resume", s.resumeTask)
	r.Get("/tasks/{task_id}/artifacts", s.listTaskArtifacts)
	r.Get("/tasks/{task_id}/subagents", s.listTaskSubagents)
}

func (s *Server) submitTask(w http.ResponseWriter, r *http.Request) {
	agentID := pathID(r, "agent_id")
	agent, err := s.deps.Store.GetAgent(r.Context(), agentID)
	if err != nil {
		respondError(w, r, err)
		return
	}

	var in taskSubmit
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Input == "" {
		respondError(w, r, errBadRequest("input is required"))
		return
	}

	execution := agent.Execution
	if in.Execution != nil {
		m, ok := core.ParsePermissionMode(string(in.Execution.PermissionMode))
		if !ok {
			respondError(w, r, errBadRequest("execution.permission_mode must be auto, manual, acceptEdits, plan, dontAsk or bypassPermissions"))
			return
		}
		in.Execution.PermissionMode = m
	}
	if in.Execution != nil {
		execution = *in.Execution
		if execution.Mode == "" {
			execution.Mode = agent.Execution.Mode
		}
		mode, merr := core.ParseAutonomyMode(string(execution.Mode))
		if merr != nil {
			respondError(w, r, errUnprocessable(merr.Error()))
			return
		}
		execution.Mode = mode
		if execution.ApprovalPolicy == "" {
			execution.ApprovalPolicy = agent.Execution.ApprovalPolicy
		}
	}

	key := idempotencyKey(r)
	now := core.Now()
	task := &core.Task{
		ID:             core.NewID(core.PrefixTask),
		AgentID:        agent.ID,
		IdempotencyKey: key,
		State:          core.TaskCreated,
		Input:          in.Input,
		Execution:      execution,
		Metadata:       in.Metadata,
		CreatedAt:      now,
		Version:        1,
	}
	// Continuing a session preserves the conversation transcript; validate it
	// exists and belongs to this agent so a bad id fails fast.
	if in.SessionID != "" && in.Metadata["new_session_id"] == "true" {
		// Claude Code's --session-id: the caller names a new session.
		if !newSessionIDPattern.MatchString(in.SessionID) {
			respondError(w, r, errUnprocessable("session_id must be a UUID for a new session"))
			return
		}
		if _, err := s.deps.Store.GetSession(r.Context(), in.SessionID); err == nil {
			respondError(w, r, errConflict("session ID "+in.SessionID+" is already in use"))
			return
		}
		task.SessionID = in.SessionID
	} else if in.SessionID != "" {
		sess, serr := s.deps.Store.GetSession(r.Context(), in.SessionID)
		if serr != nil {
			respondError(w, r, serr)
			return
		}
		if sess.AgentID != agent.ID {
			respondError(w, r, errUnprocessable("session belongs to a different agent"))
			return
		}
		task.SessionID = sess.ID
	}

	if key != "" {
		claimed, cerr := s.deps.Store.ClaimIdempotency(r.Context(), "task.submit:"+key, 24*time.Hour)
		if cerr != nil {
			respondError(w, r, cerr)
			return
		}
		if !claimed {
			// Replay: return the original task.
			existing, lerr := s.findTaskByKey(r.Context(), key)
			if lerr != nil {
				respondError(w, r, lerr)
				return
			}
			writeJSON(w, http.StatusAccepted, taskRef{TaskID: existing.ID, State: existing.State, SessionID: existing.SessionID})
			return
		}
	}

	// Transition through the state machine rather than assigning directly.
	accepted, terr := task.State.TransitionTo(core.TaskAccepted)
	if terr != nil {
		respondError(w, r, terr)
		return
	}
	task.State = accepted
	task.AcceptedAt = &now

	if err := s.deps.Store.CreateTask(r.Context(), task); err != nil {
		respondError(w, r, err)
		return
	}
	s.PublishNotification(Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(task.State)})

	if s.Exec != nil {
		// Launch asynchronously; the executor records its own state changes.
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if err := s.Exec(ctx, id); err != nil {
				// The executor records the failure; nothing to do here.
				_ = err
			}
		}(task.ID)
	}

	writeJSON(w, http.StatusAccepted, taskRef{TaskID: task.ID, State: task.State, SessionID: task.SessionID})
}

func (s *Server) findTaskByKey(ctx context.Context, key string) (*core.Task, error) {
	if l, ok := s.deps.Store.(store.TaskLookupStore); ok {
		t, err := l.FindTaskByIdempotencyKey(ctx, key)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("%w: idempotent task", store.ErrNotFound)
		}
		return t, err
	}
	tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{})
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.IdempotencyKey == key {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: idempotent task", store.ErrNotFound)
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	f := store.TaskFilter{
		AgentID:      r.URL.Query().Get("agent_id"),
		SessionID:    r.URL.Query().Get("session_id"),
		State:        core.TaskState(r.URL.Query().Get("state")),
		ParentTaskID: r.URL.Query().Get("parent_task_id"),
		Limit:        intQuery(r, "limit", 0),
	}
	tasks, err := s.deps.Store.ListTasks(r.Context(), f)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if tasks == nil {
		tasks = []*core.Task{}
	}
	if boolQuery(r, "slim", false) {
		for _, t := range tasks {
			t.Result = ""
		}
	}
	list(w, "tasks", tasks)
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.deps.Store.GetTask(r.Context(), pathID(r, "task_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) listTaskEvents(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	if _, err := s.deps.Store.GetTask(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	events, err := s.deps.Store.ListEvents(r.Context(), id, int64Query(r, "after_seq", 0), intQuery(r, "limit", 0))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if events == nil {
		events = []*core.Event{}
	}
	list(w, "events", events)
}

func (s *Server) getTaskResult(w http.ResponseWriter, r *http.Request) {
	task, err := s.deps.Store.GetTask(r.Context(), pathID(r, "task_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	switch task.State {
	case core.TaskCompleted:
		writeJSON(w, http.StatusOK, map[string]any{
			"task_id": task.ID,
			"state":   task.State,
			"output":  task.Result,
		})
	case core.TaskFailed:
		writeJSON(w, http.StatusOK, map[string]any{
			"task_id": task.ID,
			"state":   task.State,
			"error":   task.Error,
		})
	case core.TaskCancelled:
		writeJSON(w, http.StatusOK, map[string]any{
			"task_id": task.ID,
			"state":   task.State,
		})
	default:
		respondError(w, r, errConflict("task is not finished (state "+string(task.State)+")"))
	}
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	task, err := s.deps.Store.GetTask(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	next, terr := task.State.TransitionTo(core.TaskCancelled)
	if terr != nil {
		respondError(w, r, terr)
		return
	}
	prevState, prevVersion := task.State, task.Version
	task.State = next
	task.Version++
	now := core.Now()
	task.FinishedAt = &now
	if err := s.deps.Store.CompareAndSwapTask(r.Context(), task, prevState, prevVersion); err != nil {
		respondError(w, r, err)
		return
	}
	if s.CancelTask != nil {
		s.CancelTask(id)
	}
	_ = s.deps.Store.AppendEvent(r.Context(), &core.Event{
		ID: core.NewID(core.PrefixEvent), TaskID: id, Type: "task.cancelled", At: now,
	})
	s.PublishNotification(Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(task.State)})
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) resumeTask(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	task, err := s.deps.Store.GetTask(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	// A task that is not terminal is resumed in place; a finished task cannot
	// be resumed.
	if task.State.Terminal() {
		respondError(w, r, errConflict("task is already "+string(task.State)))
		return
	}
	s.PublishNotification(Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(task.State)})
	if s.Exec != nil {
		go func(tid string) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			_ = s.Exec(ctx, tid)
		}(id)
	}
	writeJSON(w, http.StatusAccepted, task)
}

// listTaskSubagents returns the child tasks a task spawned through the `task`
// tool. Stores that implement store.SubagentStore answer from a parent index;
// others use the ParentTaskID filter (which also scans, but only for stores
// without indexes). The parent must exist (404 otherwise).
func (s *Server) listTaskSubagents(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	if _, err := s.deps.Store.GetTask(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	limit := intQuery(r, "limit", 0)
	var subs []*core.Task
	var err error
	if ss, ok := s.deps.Store.(store.SubagentStore); ok {
		subs, err = ss.ListSubagents(r.Context(), id, limit)
	} else {
		subs, err = s.deps.Store.ListTasks(r.Context(), store.TaskFilter{ParentTaskID: id, Limit: limit})
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	if subs == nil {
		subs = []*core.Task{}
	}
	list(w, "subagents", subs)
}

func (s *Server) listTaskArtifacts(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	if _, err := s.deps.Store.GetTask(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	arts, err := s.deps.Store.ListArtifacts(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if arts == nil {
		arts = []*core.Artifact{}
	}
	list(w, "artifacts", arts)
}

// newSessionIDPattern is the form a caller-chosen session id must take.
var newSessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
