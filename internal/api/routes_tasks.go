package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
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
	// FromProgram says that the prompt does not count as the person's.
	FromProgram bool `json:"from_program,omitempty"`
	// LeftOut names the flags that a program gave and that do not count, since it
	// did not begin the conversation.
	LeftOut []string `json:"left_out,omitempty"`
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

// SetPersonCheck installs what says why a request did not come from a person's
// terminal or script, "" when it did.
func (s *Server) SetPersonCheck(fn func(*http.Request) string) { s.notAPerson = fn }

// whyNoPerson says why a request did not come from a person's terminal or
// script, "" when it did.
func (s *Server) whyNoPerson(r *http.Request) string {
	if r.Header.Get(core.ProgramHeader) != "" {
		return FromCommand
	}
	if s.notAPerson == nil {
		return ""
	}
	return s.notAPerson(r)
}

// fromProgram reports a request of a program that a command, a hook or an MCP
// server started. Its words are not the person's.
func (s *Server) fromProgram(r *http.Request) bool { return ofProgram(s.whyNoPerson(r)) }

func ofProgram(why string) bool { return why == FromCommand || why == FromHidden }

// personal refuses the keys of --settings that only a person can give, when
// the request comes from somewhere else. Everything else that starts a run
// (a schedule, a tool of the agent, another computer) has no way to send
// settings: it gets those of the conversation it belongs to, or none. It
// refuses /ship and /steward too, when a command of an agent sends them.
func (s *Server) personal(r *http.Request, prompt string, meta map[string]string) error {
	if skills.Ships(prompt) && s.fromProgram(r) {
		return errUnprocessable("Nothing started. /ship and /steward start only from a line that a person types, and " + s.whyNoPerson(r))
	}
	keys := config.PersonalKeys(meta["settings"])
	if len(keys) == 0 {
		return nil
	}
	if why := s.whyNoPerson(r); why != "" {
		return errUnprocessable("--settings: " + strings.Join(keys, " and ") + " count only when you start OnlyBash yourself, and " + why)
	}
	return nil
}

func (s *Server) submitTask(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) || s.refuseTurn(w, r) {
		return
	}
	taken, ok := s.backlog.enter(time.Now())
	if !ok {
		refuseStart(w)
		return
	}
	defer taken()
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
	key := idempotencyKey(r)
	if s.submittedBefore(w, r, key, agent.ID, &in) {
		return
	}
	if err := s.personal(r, in.Input, in.Metadata); err != nil {
		respondError(w, r, err)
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

	now := core.Now()
	task := &core.Task{
		ID:             submittedID(key),
		AgentID:        agent.ID,
		IdempotencyKey: key,
		State:          core.TaskCreated,
		Input:          in.Input,
		Execution:      execution,
		Metadata:       in.Metadata,
		CreatedAt:      now,
		Version:        1,
	}
	delete(task.Metadata, core.MetaFromProgram)
	delete(task.Metadata, core.MetaSpeaksAtMost)
	delete(task.Metadata, core.MetaProgramOf)
	delete(task.Metadata, core.MetaLeftOut)
	if s.fromProgram(r) {
		if task.Metadata == nil {
			task.Metadata = map[string]string{}
		}
		task.Metadata[core.MetaFromProgram] = "true"
		speaks, err := s.speaksAtMost(r)
		if err != nil {
			respondError(w, r, err)
			return
		}
		task.Metadata[core.MetaSpeaksAtMost] = string(speaks)
		// In the person's conversation it runs in no looser mode than they gave it.
		of := s.conversationOf(r)
		if in.SessionID != "" {
			is, err := s.persons(r.Context(), in.SessionID)
			if err != nil {
				respondError(w, r, err)
				return
			}
			if is {
				if err := s.takesNoMessages(r.Context(), in.SessionID); err != nil {
					respondError(w, r, err)
					return
				}
			}
			if is && s.loosens(r.Context(), in.SessionID, task.Execution.PermissionMode) {
				task.Execution.PermissionMode = s.sessionPermissionMode(r.Context(), in.SessionID)
			}
			if is && in.Metadata["new_session_id"] != "true" {
				most, err := s.limitOf(r, in.SessionID, false)
				if err != nil {
					respondError(w, r, err)
					return
				}
				if most != "" {
					task.Metadata[s.ceilingKey] = string(most)
				}
			}
			if in.Metadata["new_session_id"] != "true" && s.programFlags != nil {
				own, err := s.madeBy(r.Context(), in.SessionID, of)
				if err != nil {
					respondError(w, r, err)
					return
				}
				if !own {
					left, err := s.programFlags(r.Context(), task, in.SessionID)
					if err != nil {
						respondError(w, r, errUnprocessable("nothing was started: "+err.Error()))
						return
					}
					if len(left) > 0 {
						task.Metadata[core.MetaLeftOut] = strings.Join(left, "\n")
					}
				}
			}
		}
		task.Metadata[core.MetaProgramOf] = of
	}
	archived := false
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
		task.SessionID, archived = sess.ID, sess.Archived
	}

	// Transition through the state machine rather than assigning directly.
	accepted, terr := task.State.TransitionTo(core.TaskAccepted)
	if terr != nil {
		respondError(w, r, terr)
		return
	}
	task.State = accepted
	task.AcceptedAt = &now

	// create stores the task, or returns the one an earlier request with the
	// same key made.
	create := func() (*core.Task, error) { return s.createSubmitted(r.Context(), task) }
	var existing *core.Task
	if s.turns != nil {
		existing, err = s.turns.Submit(r.Context(), task, create)
	} else {
		existing, err = create()
	}
	if errors.Is(err, context.DeadlineExceeded) && task.IdempotencyKey != "" {
		// Whether the task was made is not known. With the key it is found.
		slog.Warn("store a submitted task", "task_id", task.ID, "err", err)
		refuseBusy(w, "the store does not answer")
		return
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	if existing != nil {
		s.answerSubmitted(w, r, existing, agent.ID, &in)
		return
	}
	s.received.taken(task.Metadata[core.MetaPastedImages])
	if archived {
		s.unarchive(r.Context(), task.SessionID)
	}
	s.PublishNotification(Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(task.State)})

	s.launch(task, agent)
	writeJSON(w, http.StatusAccepted, submittedRef(task))
}

// WaitForStarts returns when no submitted task is about to start any more. The
// executor is closed first, so it refuses those that are left.
func (s *Server) WaitForStarts() { s.starts.Wait() }

// taskNotStarted records why a task just submitted could not be started, so its
// client does not wait for ever. One that runs already, resumed on another
// server meanwhile, is left alone.
func (s *Server) taskNotStarted(ctx context.Context, t *core.Task, cause error) {
	slog.Warn("start the submitted task", "task_id", t.ID, "err", cause)
	if errors.Is(cause, store.ErrConflict) || errors.Is(cause, core.ErrInvalidTransition) {
		return
	}
	prev, now := t.State, core.Now()
	next, err := prev.TransitionTo(core.TaskFailed)
	if err != nil {
		return
	}
	t.State, t.Error, t.FinishedAt = next, cause.Error(), &now
	if err := s.deps.Store.CompareAndSwapTask(ctx, t, prev, t.Version); err != nil {
		slog.Warn("record that the task did not start", "task_id", t.ID, "err", err)
		return
	}
	_ = s.deps.Store.AppendEvent(ctx, &core.Event{
		ID: core.NewID(core.PrefixEvent), TaskID: t.ID, SessionID: t.SessionID, Type: "task.failed", At: now,
		Data: map[string]any{"error": t.Error},
	})
	s.PublishNotification(Notification{Type: "task.changed", TaskID: t.ID, SessionID: t.SessionID, AgentID: t.AgentID, State: string(t.State)})
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	roots, err := queryBool(r, "roots", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	latest, err := queryBool(r, "latest_per_session", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	exact, err := queryBool(r, "exact_dir", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	resumable, err := queryBool(r, "resumable", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	slim, err := queryBool(r, "slim", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	q, err := parseListQuery(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	f := store.TaskFilter{
		AgentID:          queryString(r, "agent_id"),
		SessionID:        queryString(r, "session_id"),
		State:            core.TaskState(queryString(r, "state")),
		ParentTaskID:     queryString(r, "parent_task_id"),
		ProjectDir:       queryString(r, "project_dir"),
		ExactDir:         exact,
		Resumable:        resumable,
		Roots:            roots,
		LatestPerSession: latest,
		Descending:       q.desc,
		Page:             q.page,
		Limit:            limit,
	}
	tasks, err := s.deps.Store.ListTasks(r.Context(), f)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if tasks == nil {
		tasks = []*core.Task{}
	}
	next := nextCursor(tasks, limit, q.desc, func(t *core.Task) (time.Time, string) {
		return t.CreatedAt, t.ID
	})
	if slim {
		rows := make([]map[string]any, 0, len(tasks))
		for _, t := range tasks {
			row, err := slimObject(t, "result", "execution", "artifact_refs", "idempotency_key")
			if err != nil {
				respondError(w, r, err)
				return
			}
			rows = append(rows, row)
		}
		listPage(w, "tasks", rows, next)
		return
	}
	listPage(w, "tasks", tasks, next)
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
	afterSeq, err := queryInt64(r, "after_seq", 0, math.MaxInt64)
	if err != nil {
		respondError(w, r, err)
		return
	}
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if logged, ok := s.deps.Store.(store.LoggedEventStore); ok {
		if lines, ok, err := logged.LoggedEvents(r.Context(), id, afterSeq, limit); err == nil && ok {
			body := append([]byte(`{"events":[`), bytes.Join(lines, []byte{','})...)
			calls.SetHeader(w.Header(), "Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write(append(body, "]}\n"...))
			return
		}
	}
	events, err := s.deps.Store.ListEvents(r.Context(), id, afterSeq, limit)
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

// cancelTries is how often a request to cancel looks at a task that changes
// under it. A turn changes its state a few times, seconds apart.
const cancelTries = 10

// cancelWait is how long it waits for the store before it stops the turn all
// the same.
const cancelWait = 2 * time.Second

// notCancelled answers when the store did not mark a task as cancelled. A store
// that is slow or refuses does not keep a turn of this process from being
// stopped (card #500).
func (s *Server) notCancelled(w http.ResponseWriter, r *http.Request, id string, err error) {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) || errors.Is(err, core.ErrInvalidTransition) || s.StopUnstored == nil {
		respondError(w, r, err)
		return
	}
	if by, ok := interruptedBy(r); ok && s.Interrupted != nil {
		s.Interrupted(id, by)
	}
	if !s.StopUnstored(id) {
		respondError(w, r, err)
		return
	}
	slog.Warn("a turn is stopped, and the store does not take it yet", "task_id", id, "err", err)
	writeJSON(w, http.StatusOK, map[string]any{"task_id": id, "state": core.TaskCancelled,
		"unsaved": "The turn is stopped, but that could not be stored: " + err.Error() + ". OnlyBash goes on trying."})
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	task, err := s.cancel(r.Context(), id, func() {
		if by, ok := interruptedBy(r); ok && s.Interrupted != nil {
			s.Interrupted(id, by)
		}
	})
	if err != nil {
		s.notCancelled(w, r, id, err)
		return
	}
	if task.ParentTaskID != "" && task.Metadata["teammate"] == "" {
		s.cancelBelow(context.WithoutCancel(r.Context()), task)
	}
	writeJSON(w, http.StatusOK, task)
}

// cancelBelow stops what a stopped subagent had at work: the subagents that it
// started and their commands. Nobody would hear of them, and they would cost
// on. A conversation's own subagents go on when its turn is stopped.
func (s *Server) cancelBelow(ctx context.Context, task *core.Task) {
	for queue := []*core.Task{task}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		kids, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: at.ID})
		if err != nil {
			slog.Warn("stop the subagents of a subagent", "task_id", at.ID, "err", err)
		}
		for _, k := range kids {
			if !k.State.Terminal() {
				_, _ = s.cancel(ctx, k.ID, func() {})
			}
		}
		queue = append(queue, kids...)
		if s.shells == nil || at.SessionID == "" {
			continue
		}
		for _, sh := range s.shells.List(at.SessionID) {
			if sh.State == runtime.ShellRunning && sh.TaskID == at.ID {
				_, _ = s.shells.Kill(sh.ID)
			}
		}
	}
}

// cancel ends a task that runs or waits to; noted is called before its run is
// stopped.
func (s *Server) cancel(ctx context.Context, id string, noted func()) (*core.Task, error) {
	stored, done := context.WithTimeout(store.Urgent(ctx), cancelWait)
	defer done()
	var task *core.Task
	var now time.Time
	for try := 1; ; try++ {
		var err error
		if task, err = s.deps.Store.GetTask(stored, id); err != nil {
			return nil, err
		}
		next, err := task.State.TransitionTo(core.TaskCancelled)
		if err != nil {
			return nil, err
		}
		prevState, prevVersion := task.State, task.Version
		task.State = next
		task.Version++
		now = core.Now()
		task.FinishedAt = &now
		err = s.deps.Store.CompareAndSwapTask(stored, task, prevState, prevVersion)
		if err == nil {
			break
		}
		// The task moved on meanwhile, usually because its run just began: it
		// is to be stopped all the same. One that ended is refused above.
		if !errors.Is(err, store.ErrConflict) || try == cancelTries {
			return nil, err
		}
	}
	noted()
	if s.CancelTask != nil {
		s.CancelTask(id)
	}
	_ = s.deps.Store.AppendEvent(ctx, &core.Event{
		ID: core.NewID(core.PrefixEvent), TaskID: id, Type: "task.cancelled", At: now,
	})
	s.PublishNotification(Notification{Type: "task.changed", TaskID: task.ID, SessionID: task.SessionID, AgentID: task.AgentID, State: string(task.State)})
	return task, nil
}

func (s *Server) resumeTask(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) || s.refuseTurn(w, r) {
		return
	}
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
		// Exec returns once the run has started, or says that it runs already,
		// here or in another server. A run that fails later records that itself.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		if err := s.Exec(ctx, id); err != nil {
			respondError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, task)
}

// listTaskSubagents returns the child tasks a task spawned through the `task`
// tool. The parent index is used when the store has one; the ParentTaskID
// filter scans otherwise. The parent must exist (404 otherwise).
func (s *Server) listTaskSubagents(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "task_id")
	if _, err := s.deps.Store.GetTask(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	q, err := parseListQuery(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	var subs []*core.Task
	if q.page == nil && !q.desc {
		if ss, ok := s.deps.Store.(store.SubagentStore); ok {
			subs, err = ss.ListSubagents(r.Context(), id, limit)
		} else {
			subs, err = s.deps.Store.ListTasks(r.Context(), store.TaskFilter{ParentTaskID: id, Limit: limit})
		}
	} else {
		subs, err = s.deps.Store.ListTasks(r.Context(), store.TaskFilter{
			ParentTaskID: id,
			Descending:   q.desc,
			Page:         q.page,
			Limit:        limit,
		})
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	if subs == nil {
		subs = []*core.Task{}
	}
	next := nextCursor(subs, limit, q.desc, func(t *core.Task) (time.Time, string) {
		return t.CreatedAt, t.ID
	})
	listPage(w, "subagents", subs, next)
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
var newSessionIDPattern = lazyregexp.New(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
