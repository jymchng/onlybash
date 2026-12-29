package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// Workflows serves the workflow-run routes (PRD-024). The server wires
// the workflow driver in; without it the routes answer 404.
type Workflows interface {
	// Catalog lists the registered workflows.
	Catalog() []WorkflowInfo
	// Start begins a run on the session.
	Start(ctx context.Context, sessionID string, req StartWorkflowRequest) (*core.WorkflowRun, error)
	// List is the session's runs, newest first, optionally by state.
	List(ctx context.Context, sessionID string, states []core.WorkflowRunState) ([]*core.WorkflowRun, error)
	Get(ctx context.Context, runID string) (*core.WorkflowRun, error)
	Pause(ctx context.Context, runID, reason string) (*core.WorkflowRun, error)
	Resume(ctx context.Context, runID string) (*core.WorkflowRun, error)
	Cancel(ctx context.Context, runID string) (*core.WorkflowRun, error)
	// Goals is the run's goal list (its revision and the JSON body).
	Goals(ctx context.Context, runID string) (int64, any, error)
	// GoalOp runs a person-side goal operation; the result carries the new
	// revision.
	GoalOp(ctx context.Context, runID string, op GoalOp) (int64, any, error)
}

// WorkflowInfo describes a registered workflow.
type WorkflowInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Phases      []string `json:"phases"`
}

// StartWorkflowRequest is POST /v1/sessions/{id}/workflows.
type StartWorkflowRequest struct {
	Workflow    string      `json:"workflow"`
	Intent      string      `json:"intent"`
	Goals       []GoalInput `json:"goals,omitempty"`
	SkipClarify bool        `json:"skip_clarify,omitempty"`
	// Settings are per-task settings (project_dir, tools, …), as the metadata
	// of a prompt has them. The phase tasks run with these, or, where there are
	// none or the person has sent a prompt since, with that prompt's.
	Settings map[string]string `json:"settings,omitempty"`
}

// GoalCheck is a goal's check as a client gives it (PRD-064). It has no
// source: a check that comes through the API is the person's.
type GoalCheck struct {
	Command        string `json:"command"`
	TimeoutSeconds *int   `json:"timeout_seconds,omitempty"`
}

// GoalInput is one goal of a start: a string, or {text, check}.
type GoalInput struct {
	Text  string     `json:"text"`
	Check *GoalCheck `json:"check,omitempty"`
}

// UnmarshalJSON accepts both forms and refuses unknown fields.
func (g *GoalInput) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		type plain GoalInput
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		return dec.Decode((*plain)(g))
	}
	g.Check = nil
	return json.Unmarshal(b, &g.Text)
}

// GoalOp is one person-side goal operation (020 §3, 021 §5).
type GoalOp struct {
	_ [0]func()
	// Op is add, edit, move, postpone, skip, delete, bring_forward,
	// check_set or check_cleared.
	Op      string
	GoalID  string
	Text    string
	Index   *int // 0-based
	Reason  string
	IfMatch int64
	Check   *GoalCheck // add, check_set
}

// SetWorkflows installs the workflow-run routes' backend.
func (s *Server) SetWorkflows(w Workflows) { s.workflows = w }

func (s *Server) mountWorkflowRoutes(r chi.Router) {
	r.Get("/workflows", s.listWorkflows)
	r.Post("/sessions/{session_id}/workflows", s.personsOwn(s.startWorkflow))
	r.Get("/sessions/{session_id}/workflows", s.listSessionWorkflows)
	r.Get("/workflow-runs", s.listAllWorkflows)
	r.Get("/workflow-runs/{run_id}", s.getWorkflowRun)
	r.Get("/workflow-runs/{run_id}/events", s.workflowRunEvents)
	r.Post("/workflow-runs/{run_id}/pause", s.pauseWorkflowRun)
	r.Post("/workflow-runs/{run_id}/resume", s.resumeWorkflowRun)
	r.Post("/workflow-runs/{run_id}/cancel", s.cancelWorkflowRun)
	r.Get("/workflow-runs/{run_id}/goals", s.listGoals)
	r.Post("/workflow-runs/{run_id}/goals", s.personsOwn(s.addGoal))
	r.Patch("/workflow-runs/{run_id}/goals/{goal_id}", s.personsOwn(s.editGoal))
	r.Post("/workflow-runs/{run_id}/goals/{goal_id}/{op}", s.personsOwn(s.goalAction))
	r.Put("/workflow-runs/{run_id}/goals/{goal_id}/check", s.personsOwn(s.putGoalCheck))
	r.Delete("/workflow-runs/{run_id}/goals/{goal_id}/check", s.personsOwn(s.deleteGoalCheck))
}

func (s *Server) wf(w http.ResponseWriter, r *http.Request) Workflows {
	if s.workflows == nil {
		respondError(w, r, NewError(http.StatusNotFound, "workflows_unavailable", "workflows are not enabled on this server"))
		return nil
	}
	return s.workflows
}

func (s *Server) listWorkflows(w http.ResponseWriter, r *http.Request) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	list(w, "workflows", wf.Catalog())
}

// startIdem remembers Idempotency-Key → run id for POST …/workflows.
var startIdem sync.Map

func (s *Server) startWorkflow(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) {
		return
	}
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	sid := pathID(r, "session_id")
	key := r.Header.Get("Idempotency-Key")
	if key != "" {
		if id, ok := startIdem.Load(sid + "/" + key); ok {
			if run, err := wf.Get(r.Context(), id.(string)); err == nil {
				writeJSON(w, http.StatusOK, run)
				return
			}
		}
	}
	var req StartWorkflowRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if strings.TrimSpace(req.Intent) == "" {
		respondError(w, r, NewError(http.StatusBadRequest, "intent_empty", "intent is required"))
		return
	}
	if err := s.personal(r, "", req.Settings); err != nil {
		respondError(w, r, err)
		return
	}
	if req.Workflow == "" {
		req.Workflow = "goal_flow"
	}
	run, err := wf.Start(r.Context(), sid, req)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if key != "" {
		startIdem.Store(sid+"/"+key, run.ID)
	}
	writeJSON(w, http.StatusCreated, run)
}

// listAllWorkflows is GET /v1/workflow-runs[?session_id=&state=]: every
// session's runs, newest first (onlybash goal-max list, PRD-026).
func (s *Server) listAllWorkflows(w http.ResponseWriter, r *http.Request) {
	s.listWorkflowRuns(w, r, r.URL.Query().Get("session_id"))
}

func (s *Server) listSessionWorkflows(w http.ResponseWriter, r *http.Request) {
	s.listWorkflowRuns(w, r, pathID(r, "session_id"))
}

func (s *Server) listWorkflowRuns(w http.ResponseWriter, r *http.Request, sessionID string) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	var states []core.WorkflowRunState
	for _, st := range strings.Split(r.URL.Query().Get("state"), ",") {
		if st = strings.TrimSpace(st); st != "" {
			states = append(states, core.WorkflowRunState(st))
		}
	}
	runs, err := wf.List(r.Context(), sessionID, states)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if runs == nil {
		runs = []*core.WorkflowRun{}
	}
	list(w, "workflow_runs", runs)
}

func (s *Server) getWorkflowRun(w http.ResponseWriter, r *http.Request) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	run, err := wf.Get(r.Context(), pathID(r, "run_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// workflowRunEvents lists the run's workflow.* and goal.* events after
// after_seq; wait (seconds, at most 30) long-polls for the next ones.
func (s *Server) workflowRunEvents(w http.ResponseWriter, r *http.Request) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	id := pathID(r, "run_id")
	if _, err := wf.Get(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	after, err := queryInt64(r, "after_seq", 0, math.MaxInt64)
	if err != nil {
		respondError(w, r, err)
		return
	}
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	wait, err := queryInt(r, "wait", 0, math.MaxInt)
	if err != nil {
		respondError(w, r, err)
		return
	}
	events, err := s.deps.Store.ListEvents(r.Context(), id, after, limit)
	if err == nil && len(events) == 0 {
		if wait > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), time.Duration(min(wait, 30))*time.Second)
			defer cancel()
			if n, ok := s.deps.Store.(store.EventNotifier); ok {
				events, err = n.WaitEvents(ctx, id, after, limit)
			} else {
				for len(events) == 0 && err == nil && ctx.Err() == nil {
					select {
					case <-ctx.Done():
					case <-time.After(250 * time.Millisecond):
						events, err = s.deps.Store.ListEvents(r.Context(), id, after, limit)
					}
				}
			}
			if ctx.Err() != nil && r.Context().Err() == nil {
				err = nil // the wait ran out: nothing new
			}
		}
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	if events == nil {
		events = []*core.Event{}
	}
	list(w, "events", events)
}

func (s *Server) runAction(w http.ResponseWriter, r *http.Request, fn func(Workflows, string) (*core.WorkflowRun, error)) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	run, err := fn(wf, pathID(r, "run_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) pauseWorkflowRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason,omitempty"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			respondError(w, r, err)
			return
		}
	}
	s.runAction(w, r, func(wf Workflows, id string) (*core.WorkflowRun, error) {
		return wf.Pause(r.Context(), id, body.Reason)
	})
}

func (s *Server) resumeWorkflowRun(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) {
		return
	}
	s.runAction(w, r, func(wf Workflows, id string) (*core.WorkflowRun, error) { return wf.Resume(r.Context(), id) })
}

func (s *Server) cancelWorkflowRun(w http.ResponseWriter, r *http.Request) {
	s.runAction(w, r, func(wf Workflows, id string) (*core.WorkflowRun, error) { return wf.Cancel(r.Context(), id) })
}

func (s *Server) listGoals(w http.ResponseWriter, r *http.Request) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	rev, body, err := wf.Goals(r.Context(), pathID(r, "run_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	calls.SetHeader(w.Header(), "ETag", strconv.FormatInt(rev, 10))
	writeJSON(w, http.StatusOK, body)
}

// ifMatch reads the If-Match revision goal writes require (412 without).
func ifMatch(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v := strings.Trim(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("If-Match")), "W/"), `"`)
	if v == "" {
		respondError(w, r, NewError(http.StatusPreconditionRequired, "if_match_required", "goal changes need If-Match: <revision> (GET …/goals gives it as ETag)"))
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		respondError(w, r, errBadRequest("If-Match must be the goal list revision"))
		return 0, false
	}
	return n, true
}

func (s *Server) goalWrite(w http.ResponseWriter, r *http.Request, op GoalOp, status int) {
	wf := s.wf(w, r)
	if wf == nil {
		return
	}
	rev, ok := ifMatch(w, r)
	if !ok {
		return
	}
	op.IfMatch = rev
	next, body, err := wf.GoalOp(r.Context(), pathID(r, "run_id"), op)
	if err != nil {
		respondError(w, r, err)
		return
	}
	calls.SetHeader(w.Header(), "ETag", strconv.FormatInt(next, 10))
	writeJSON(w, status, body)
}

func (s *Server) addGoal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text  string     `json:"text"`
		Index *int       `json:"index,omitempty"`
		Check *GoalCheck `json:"check,omitempty"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		respondError(w, r, err)
		return
	}
	s.goalWrite(w, r, GoalOp{Op: "add", Text: body.Text, Index: body.Index, Check: body.Check}, http.StatusCreated)
}

func (s *Server) editGoal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		respondError(w, r, err)
		return
	}
	s.goalWrite(w, r, GoalOp{Op: "edit", GoalID: pathID(r, "goal_id"), Text: body.Text}, http.StatusOK)
}

// putGoalCheck sets or replaces a goal's check; deleteGoalCheck removes it.
func (s *Server) putGoalCheck(w http.ResponseWriter, r *http.Request) {
	var body GoalCheck
	if err := decodeJSON(w, r, &body); err != nil {
		respondError(w, r, err)
		return
	}
	s.goalWrite(w, r, GoalOp{Op: "check_set", GoalID: pathID(r, "goal_id"), Check: &body}, http.StatusOK)
}

func (s *Server) deleteGoalCheck(w http.ResponseWriter, r *http.Request) {
	s.goalWrite(w, r, GoalOp{Op: "check_cleared", GoalID: pathID(r, "goal_id")}, http.StatusOK)
}

func (s *Server) goalAction(w http.ResponseWriter, r *http.Request) {
	op := pathID(r, "op")
	var body struct {
		Index  *int   `json:"index,omitempty"`
		Reason string `json:"reason,omitempty"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			respondError(w, r, err)
			return
		}
	}
	switch op {
	case "move":
		if body.Index == nil {
			respondError(w, r, NewError(http.StatusBadRequest, "goal_index_invalid", "move needs index"))
			return
		}
	case "postpone", "skip", "delete", "bring_forward":
	default:
		respondError(w, r, errNotFound("goal operation "+op))
		return
	}
	s.goalWrite(w, r, GoalOp{Op: op, GoalID: pathID(r, "goal_id"), Index: body.Index, Reason: body.Reason}, http.StatusOK)
}
