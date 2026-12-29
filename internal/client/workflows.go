package client

// Workflow runs (PRD-024): start, follow and steer a /goal-max run, and
// change its goal list as the person.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
)

// WorkflowInfo is one registered workflow.
type WorkflowInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Phases      []string `json:"phases"`
}

// StartWorkflowRequest starts a run.
type StartWorkflowRequest struct {
	Workflow string   `json:"workflow,omitempty"`
	Intent   string   `json:"intent"`
	Goals    []string `json:"goals,omitempty"`
	// Checks are checks of those goals, by index (PRD-064); such a goal is
	// sent as {text, check}.
	Checks      map[int]WorkflowCheck `json:"-"`
	SkipClarify bool                  `json:"skip_clarify,omitempty"`
	// Settings: per-task settings (project_dir, tools, …) for phase tasks
	// when the session has no task yet.
	Settings map[string]string `json:"settings,omitempty"`
}

// MarshalJSON sends each goal as a string, or with its check.
func (r StartWorkflowRequest) MarshalJSON() ([]byte, error) {
	type plain StartWorkflowRequest
	if len(r.Checks) == 0 {
		return json.Marshal(plain(r))
	}
	goals := make([]any, len(r.Goals))
	for i, g := range r.Goals {
		goals[i] = g
		if c, ok := r.Checks[i]; ok {
			goals[i] = map[string]any{"text": g, "check": c.body()}
		}
	}
	return json.Marshal(struct {
		plain
		Goals []any `json:"goals"`
	}{plain(r), goals})
}

// WorkflowCheck is a goal's check: a shell command that must exit 0 before
// the goal is verified. Source (person or model) is set by the server.
type WorkflowCheck struct {
	Command        string `json:"command"`
	TimeoutSeconds *int   `json:"timeout_seconds,omitempty"`
	Source         string `json:"source,omitempty"`
}

func (c WorkflowCheck) body() map[string]any {
	b := map[string]any{"command": c.Command}
	if c.TimeoutSeconds != nil {
		b["timeout_seconds"] = *c.TimeoutSeconds
	}
	return b
}

// WorkflowCheckResult is the last result of a goal's check.
type WorkflowCheckResult struct {
	_          [0]func()
	Outcome    string `json:"outcome"`
	ExitCode   int    `json:"exit_code"`
	OutputTail string `json:"output_tail,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Failed     int    `json:"failed"`
	NotRun     int    `json:"not_run"`
}

// CheckOutcome is the goal's check in words: "passed", "failed (exit 1)",
// "not run" or, before the first run, "not run yet". "" without a check.
func (g *WorkflowGoal) CheckOutcome() string {
	switch {
	case g.Check == nil:
		return ""
	case g.CheckResult == nil:
		return "not run yet"
	case g.CheckResult.Outcome == "failed":
		return fmt.Sprintf("failed (exit %d)", g.CheckResult.ExitCode)
	case g.CheckResult.Outcome == "not_run":
		return "not run"
	}
	return g.CheckResult.Outcome
}

// WorkflowGoal is one goal of a run's list.
type WorkflowGoal struct {
	ID                    string   `json:"goal_id"`
	Text                  string   `json:"text"`
	Status                string   `json:"status"`
	Attempts              int      `json:"attempts"`
	ImplementationSummary string   `json:"implementation_summary,omitempty"`
	VerificationEvidence  string   `json:"verification_evidence,omitempty"`
	Files                 []string `json:"files,omitempty"`
	CreatedRevision       int64    `json:"created_revision"`
	CreatedBy             string   `json:"created_by"`
	Reason                string   `json:"reason,omitempty"`
	ControlRequest        *struct {
		Operation string `json:"operation"`
		Reason    string `json:"reason"`
		Source    string `json:"source"`
	} `json:"control_request,omitempty"`
	Check       *WorkflowCheck       `json:"check,omitempty"`
	CheckResult *WorkflowCheckResult `json:"check_result,omitempty"`
}

// GoalReceipt records one change to the list.
type GoalReceipt struct {
	_              [0]func()
	Revision       int64  `json:"revision"`
	Operation      string `json:"operation"`
	GoalID         string `json:"goal_id"`
	Index          int    `json:"index"`
	Phase          string `json:"phase"`
	Source         string `json:"source"`
	PreviousStatus string `json:"previous_status,omitempty"`
	NewStatus      string `json:"new_status,omitempty"`
	Reason         string `json:"reason,omitempty"`
	HadPersonCheck bool   `json:"had_person_check,omitempty"`
}

// GoalList is GET /v1/workflow-runs/{id}/goals, and the answer to a goal
// change (with Receipt, Goal and Requested).
type GoalList struct {
	Revision     int64          `json:"revision"`
	ActiveGoalID string         `json:"active_goal_id,omitempty"`
	Phase        string         `json:"phase"`
	Goals        []WorkflowGoal `json:"goals"`
	Receipts     []GoalReceipt  `json:"receipts,omitempty"`
	Receipt      *GoalReceipt   `json:"receipt,omitempty"`
	Goal         *WorkflowGoal  `json:"goal,omitempty"`
	// Requested: a control of the active goal, applied when its turn ends.
	Requested bool `json:"requested,omitempty"`
}

// Visible is the list without deleted goals, in schedule order: the
// positions the person sees (1-based in the TUI).
//
//go:noinline
func (l *GoalList) Visible() []WorkflowGoal {
	out := make([]WorkflowGoal, 0, len(l.Goals))
	for _, g := range l.Goals {
		if g.Status != "deleted" {
			out = append(out, g)
		}
	}
	return out
}

// IsRevisionConflict reports a goal change refused because the list moved
// on (409 revision_conflict): show the list again instead of guessing.
func IsRevisionConflict(err error) bool { return errorCode(err) == "revision_conflict" }

// IsWorkflowRunActive reports a start refused because the session already
// has an active run.
func IsWorkflowRunActive(err error) bool { return errorCode(err) == "workflow_run_active" }

// ErrorCode is the API's machine code of err ("" for other errors).
func ErrorCode(err error) string { return errorCode(err) }

//go:noinline
func errorCode(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// ListWorkflows lists the registered workflows.
func (c *Client) ListWorkflows(ctx context.Context) ([]WorkflowInfo, error) {
	var out struct {
		Workflows []WorkflowInfo `json:"workflows"`
	}
	err := c.do(ctx, "GET", "/v1/workflows", nil, &out)
	return out.Workflows, err
}

// StartWorkflow starts a run on the session.
func (c *Client) StartWorkflow(ctx context.Context, sessionID string, req StartWorkflowRequest) (*core.WorkflowRun, error) {
	var run core.WorkflowRun
	if err := c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(sessionID)+"/workflows", req, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

// ListWorkflowRuns lists every session's runs (sessionID "": all), newest
// first, optionally by comma-separated states (PRD-026).
func (c *Client) ListWorkflowRuns(ctx context.Context, sessionID, states string) ([]*core.WorkflowRun, error) {
	q := url.Values{}
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	if states != "" {
		q.Set("state", states)
	}
	var out struct {
		Runs []*core.WorkflowRun `json:"workflow_runs"`
	}
	path := "/v1/workflow-runs"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	err := c.do(ctx, "GET", path, nil, &out)
	return out.Runs, err
}

// ListSessionWorkflows lists the session's runs, newest first; states
// filters ("running,paused").
func (c *Client) ListSessionWorkflows(ctx context.Context, sessionID, states string) ([]*core.WorkflowRun, error) {
	var out struct {
		Runs []*core.WorkflowRun `json:"workflow_runs"`
	}
	path := "/v1/sessions/" + url.PathEscape(sessionID) + "/workflows"
	if states != "" {
		path += "?state=" + url.QueryEscape(states)
	}
	err := c.do(ctx, "GET", path, nil, &out)
	return out.Runs, err
}

// GetWorkflowRun reads a run.
func (c *Client) GetWorkflowRun(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	var run core.WorkflowRun
	if err := c.do(ctx, "GET", "/v1/workflow-runs/"+url.PathEscape(runID), nil, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

// WorkflowRunEvents lists the run's events after afterSeq; wait > 0
// long-polls that many seconds (at most 30) for the next ones.
func (c *Client) WorkflowRunEvents(ctx context.Context, runID string, afterSeq int64, wait int) ([]*core.Event, error) {
	var out struct {
		Events []*core.Event `json:"events"`
	}
	path := fmt.Sprintf("/v1/workflow-runs/%s/events?after_seq=%d", url.PathEscape(runID), afterSeq)
	if wait > 0 {
		path += "&wait=" + strconv.Itoa(wait)
	}
	err := c.do(ctx, "GET", path, nil, &out)
	return out.Events, err
}

func (c *Client) runAction(ctx context.Context, runID, action string, body any) (*core.WorkflowRun, error) {
	var run core.WorkflowRun
	if err := c.do(ctx, "POST", "/v1/workflow-runs/"+url.PathEscape(runID)+"/"+action, body, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

// PauseWorkflowRun pauses a run at its next boundary.
func (c *Client) PauseWorkflowRun(ctx context.Context, runID, reason string) (*core.WorkflowRun, error) {
	var body any
	if reason != "" {
		body = map[string]string{"reason": reason}
	}
	return c.runAction(ctx, runID, "pause", body)
}

// ResumeWorkflowRun resumes a paused or failed run.
func (c *Client) ResumeWorkflowRun(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	return c.runAction(ctx, runID, "resume", nil)
}

// CancelWorkflowRun ends a run for good.
//
//go:noinline
func (c *Client) CancelWorkflowRun(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	return c.runAction(ctx, runID, "cancel", nil)
}

// Goals reads the run's goal list.
func (c *Client) Goals(ctx context.Context, runID string) (*GoalList, error) {
	var l GoalList
	if err := c.do(ctx, "GET", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals", nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// goalWrite sends a goal change with If-Match: revision.
func (c *Client) goalWrite(ctx context.Context, method, path string, revision int64, body any) (*GoalList, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL()+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/json")
	calls.SetHeader(req.Header, "Accept", "application/json")
	sayProgram(req)
	calls.SetHeader(req.Header, "If-Match", strconv.FormatInt(revision, 10))
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	resp, err := roundTrip(c.http, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, decodeError(resp)
	}
	var l GoalList
	if err := json.NewDecoder(c.answer(resp.Body)).Decode(&l); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return &l, nil
}

// AddGoal adds a pending goal at a 0-based index (nil: the end).
func (c *Client) AddGoal(ctx context.Context, runID string, revision int64, text string, index *int) (*GoalList, error) {
	body := map[string]any{"text": text}
	if index != nil {
		body["index"] = *index
	}
	return c.goalWrite(ctx, "POST", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals", revision, body)
}

// EditGoal changes a pending or postponed goal's text.
func (c *Client) EditGoal(ctx context.Context, runID string, revision int64, goalID, text string) (*GoalList, error) {
	return c.goalWrite(ctx, "PATCH", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals/"+url.PathEscape(goalID), revision, map[string]any{"text": text})
}

// MoveGoal moves an unresolved goal to a 0-based index.
func (c *Client) MoveGoal(ctx context.Context, runID string, revision int64, goalID string, index int) (*GoalList, error) {
	return c.goalWrite(ctx, "POST", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals/"+url.PathEscape(goalID)+"/move", revision, map[string]any{"index": index})
}

// ControlGoal runs postpone, skip, delete or bring_forward on a goal.
func (c *Client) ControlGoal(ctx context.Context, runID string, revision int64, goalID, op, reason string) (*GoalList, error) {
	return c.goalWrite(ctx, "POST", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals/"+url.PathEscape(goalID)+"/"+op, revision, map[string]any{"reason": reason})
}

// SetGoalCheck sets or replaces an unfinished goal's check.
func (c *Client) SetGoalCheck(ctx context.Context, runID string, revision int64, goalID string, check WorkflowCheck) (*GoalList, error) {
	return c.goalWrite(ctx, "PUT", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals/"+url.PathEscape(goalID)+"/check", revision, check.body())
}

// ClearGoalCheck removes a goal's check.
func (c *Client) ClearGoalCheck(ctx context.Context, runID string, revision int64, goalID string) (*GoalList, error) {
	return c.goalWrite(ctx, "DELETE", "/v1/workflow-runs/"+url.PathEscape(runID)+"/goals/"+url.PathEscape(goalID)+"/check", revision, nil)
}
