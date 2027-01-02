package client

import (
	"context"
	"encoding/json"
	"github.com/jymchng/onlybash/internal/core"
	"net/url"
	"strconv"
	"time"
)

// Shell is a background shell (GET /v1/sessions/{id}/shells, GET
// /v1/shells/{id}).
type Shell struct {
	_           [0]func()
	ID          string     `json:"id"`
	SessionID   string     `json:"session_id"`
	TaskID      string     `json:"task_id"`
	ToolCallID  string     `json:"tool_call_id,omitempty"`
	Command     string     `json:"command"`
	Description string     `json:"description,omitempty"`
	State       string     `json:"state"` // running | completed | failed | killed
	Background  bool       `json:"background"`
	Unsandboxed bool       `json:"unsandboxed,omitempty"` // approved to run outside the sandbox
	ExitCode    *int       `json:"exit_code,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	ElapsedMS   *int64     `json:"elapsed_ms,omitempty"` // Ran reads it
	Notified    bool       `json:"notified"`
	WakeHeld    bool       `json:"wake_held,omitempty"` // told with the next prompt only (PRD-065)
	Output      string     `json:"output,omitempty"`
	Truncated   bool       `json:"output_truncated,omitempty"`
	OutputPath  string     `json:"output_path,omitempty"`
	OutputBytes int64      `json:"output_bytes,omitempty"`
	// NextOffset and Gap answer GetShellFrom (PRD-048).
	NextOffset *int64 `json:"next_offset,omitempty"`
	Gap        bool   `json:"gap,omitempty"`
	// The notify_on pattern, its matches so far, and whether the agent has
	// yet to hear of some or of the end (PRD-065).
	NotifyOn      string `json:"notify_on,omitempty"`
	Matches       int    `json:"matches,omitempty"`
	PendingNotice bool   `json:"pending_notice,omitempty"`
	// MCP marks a call to an MCP server that went to the background.
	MCP bool `json:"mcp,omitempty"`
	// Monitor is the plugin whose monitor this is.
	Monitor string `json:"monitor,omitempty"`
	// Own is a "!" command that the person moved to the background.
	Own bool `json:"own,omitempty"`
	// Workflow is set for the run of a workflow script (PRD-081).
	Workflow *WorkflowRun `json:"workflow,omitempty"`

	read time.Time
}

// WorkflowRun is what a workflow script's run did so far. GetShell alone has
// the prompts and results.
type WorkflowRun struct {
	_       [0]func()
	Name    string          `json:"name"`
	File    string          `json:"file,omitempty"`
	Phases  []WorkflowPhase `json:"phases,omitempty"`
	Agents  []WorkflowAgent `json:"agents,omitempty"`
	Tokens  int64           `json:"tokens,omitempty"`
	CostUSD float64         `json:"cost_usd,omitempty"`
	Large   bool            `json:"large,omitempty"`
	Result  string          `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
	// Paused, Resumable and ResumedAs, the shell of the run that went on from
	// this one, are for p; SaveTo, the files that s offers, comes with one run.
	Paused    bool        `json:"paused,omitempty"`
	Resumable bool        `json:"resumable,omitempty"`
	ResumedAs string      `json:"resumed_as,omitempty"`
	SaveTo    *SavePlaces `json:"save_to,omitempty"`
}

// SavePlaces are a project's file, "" without a project, and the person's own.
type SavePlaces struct {
	Project string `json:"project,omitempty"`
	User    string `json:"user,omitempty"`
}

type WorkflowPhase struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// WorkflowAgent is one agent of a WorkflowRun; it has a task once it began.
type WorkflowAgent struct {
	_         [0]func()
	ID        int        `json:"id"`
	Label     string     `json:"label"`
	Phase     string     `json:"phase,omitempty"`
	State     string     `json:"state"` // queued, or a shell's state
	TaskID    string     `json:"task_id,omitempty"`
	Tokens    int64      `json:"tokens,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	ElapsedMS *int64     `json:"elapsed_ms,omitempty"`
	Prompt    string     `json:"prompt,omitempty"`
	Result    string     `json:"result,omitempty"`
	// Saved: its answer is from the run before. Tries: how often it began.
	Saved bool `json:"saved,omitempty"`
	Tries int  `json:"tries,omitempty"`

	read time.Time
}

// Title is the description, else the command.
func (s Shell) Title() string {
	if s.Description != "" {
		return s.Description
	}
	return s.Command
}

// UnmarshalJSON notes when the answer was read, for Ran.
func (s *Shell) UnmarshalJSON(b []byte) error {
	type plain Shell
	s.read = time.Now()
	return json.Unmarshal(b, (*plain)(s))
}

func (a *WorkflowAgent) UnmarshalJSON(b []byte) error {
	type plain WorkflowAgent
	a.read = time.Now()
	return json.Unmarshal(b, (*plain)(a))
}

// Ran is how long the shell ran, or runs so far. It is right when the
// computer's clock was set in between, or the shell is on a host with another
// time; a daemon of an older version says only the times.
func (s *Shell) Ran(now time.Time) time.Duration {
	return ran(now, &s.StartedAt, s.EndedAt, s.ElapsedMS, s.read)
}

// Ran is as a shell's.
func (a *WorkflowAgent) Ran(now time.Time) time.Duration {
	return ran(now, a.StartedAt, a.EndedAt, a.ElapsedMS, a.read)
}

func ran(now time.Time, started, ended *time.Time, elapsed *int64, read time.Time) time.Duration {
	switch {
	case elapsed != nil && ended != nil:
		return time.Duration(*elapsed) * time.Millisecond
	case elapsed != nil && !read.IsZero():
		return time.Duration(*elapsed)*time.Millisecond + max(0, now.Sub(read))
	case started == nil || started.IsZero():
		return 0
	case ended != nil:
		now = *ended
	}
	return max(0, now.Sub(*started))
}

// ListShells returns a session's shells, oldest first.
func (c *Client) ListShells(ctx context.Context, sessionID string) ([]Shell, error) {
	var out struct {
		Shells []Shell `json:"shells"`
	}
	if err := c.do(ctx, "GET", "/v1/sessions/"+url.PathEscape(sessionID)+"/shells", nil, &out); err != nil {
		return nil, err
	}
	return out.Shells, nil
}

// GetShell returns one shell with its output.
func (c *Client) GetShell(ctx context.Context, id string) (*Shell, error) {
	var out Shell
	if err := c.do(ctx, "GET", "/v1/shells/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetShellFrom returns a shell with only the output written since offset;
// Output holds those bytes and NextOffset where to read from next (PRD-048).
// An older server ignores offset and returns the whole log with no
// NextOffset.
func (c *Client) GetShellFrom(ctx context.Context, id string, offset int64) (*Shell, error) {
	var out Shell
	if err := c.do(ctx, "GET", "/v1/shells/"+url.PathEscape(id)+"?offset="+strconv.FormatInt(offset, 10), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TakeOwnCommand has the daemon take over the running "!" command id, which
// the caller offers (ownshell.Run.Offer), as a background shell of the session.
func (c *Client) TakeOwnCommand(ctx context.Context, sessionID, id string) (*Shell, error) {
	var out Shell
	if err := c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(sessionID)+"/own-commands", map[string]string{"id": id}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// KillShell stops a shell.
func (c *Client) KillShell(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/shells/"+url.PathEscape(id)+"/kill", nil, nil)
}

// PauseRun ends a workflow's run so that it can go on later, and ResumeRun
// starts one that goes on from it.
func (c *Client) PauseRun(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/shells/"+url.PathEscape(id)+"/pause", nil, nil)
}

func (c *Client) ResumeRun(ctx context.Context, id string) (*Shell, error) {
	var out Shell
	if err := c.do(ctx, "POST", "/v1/shells/"+url.PathEscape(id)+"/resume", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RestartRunAgent has a running agent of a workflow begin again.
func (c *Client) RestartRunAgent(ctx context.Context, id string, agent int) error {
	return c.do(ctx, "POST", "/v1/shells/"+url.PathEscape(id)+"/agents/"+strconv.Itoa(agent)+"/restart", nil, nil)
}

// SaveRun keeps the script of a run as a workflow of the project, or else of
// the person, and returns the file. exists: another workflow is in it, and
// nothing was saved.
func (c *Client) SaveRun(ctx context.Context, id string, project, overwrite bool) (path string, exists bool, err error) {
	var out struct {
		Path   string `json:"path"`
		Exists bool   `json:"exists"`
	}
	err = c.do(ctx, "POST", "/v1/shells/"+url.PathEscape(id)+"/save", map[string]bool{"project": project, "overwrite": overwrite}, &out)
	return out.Path, out.Exists, err
}

// BackgroundTask moves the shells a task's turn is waiting on to the
// background (ctrl+b) and returns how many moved.
func (c *Client) BackgroundTask(ctx context.Context, taskID string) (int, error) {
	var out struct {
		Backgrounded int `json:"backgrounded"`
	}
	err := c.do(ctx, "POST", "/v1/tasks/"+url.PathEscape(taskID)+"/background", nil, &out)
	return out.Backgrounded, err
}

// GoalCheck is a /goal verdict.
type GoalCheck struct {
	Met   bool `json:"met"`
	Limit bool `json:"limit,omitempty"` // only a limit in the goal's own words ended it
	// Impossible: nothing the agent can do would meet it.
	Impossible bool   `json:"impossible,omitempty"`
	Reason     string `json:"reason"`
	Tokens     int64  `json:"tokens"`
	// CostUSD is nil when the model has no known price.
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// CheckGoal asks whether the session's conversation has met goal.
func (c *Client) CheckGoal(ctx context.Context, sessionID, goal string) (*GoalCheck, error) {
	var out GoalCheck
	if err := c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(sessionID)+"/goal/check", map[string]string{"goal": goal}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Aside is the answer to a question beside a conversation. Skipped says why
// the model was not asked.
type Aside struct {
	Text    string   `json:"text"`
	Skipped string   `json:"skipped"`
	CostUSD *float64 `json:"cost_usd"`
}

// Aside asks for a "suggestion" of the next prompt or a "recap"
// (POST /v1/sessions/{id}/aside).
func (c *Client) Aside(ctx context.Context, sessionID, kind string) (*Aside, error) {
	var out Aside
	if err := c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(sessionID)+"/aside", map[string]string{"kind": kind}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetSessionGoal stores the session's /goal (PUT /v1/sessions/{id}/goal).
func (c *Client) SetSessionGoal(ctx context.Context, sessionID string, goal core.SessionGoal) error {
	return c.do(ctx, "PUT", "/v1/sessions/"+url.PathEscape(sessionID)+"/goal", goal, nil)
}

// ClearSessionGoal removes the session's /goal.
func (c *Client) ClearSessionGoal(ctx context.Context, sessionID string) error {
	return c.do(ctx, "DELETE", "/v1/sessions/"+url.PathEscape(sessionID)+"/goal", nil, nil)
}

// UpdateSessionGoal updates the progress of the session's stored goal
// (PATCH). It fails with a conflict (IsConflict) when the goal was cleared or
// replaced, and never recreates one.
func (c *Client) UpdateSessionGoal(ctx context.Context, sessionID string, goal core.SessionGoal) error {
	return c.do(ctx, "PATCH", "/v1/sessions/"+url.PathEscape(sessionID)+"/goal", goal, nil)
}

// HandGoalOver gives the session's goal to the server, which drives it from now
// on without a terminal. With set it is stored first, in place of any other;
// else it is the one that goal.Driver drives. An older server refuses.
func (c *Client) HandGoalOver(ctx context.Context, sessionID string, goal core.SessionGoal, set bool) error {
	method := "PATCH"
	if set {
		method = "PUT"
	}
	return c.do(ctx, method, "/v1/sessions/"+url.PathEscape(sessionID)+"/goal", struct {
		core.SessionGoal
		HandOver bool `json:"hand_over"`
	}{goal, true}, nil)
}
