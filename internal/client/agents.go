package client

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// AgentCreate is the request body for creating an agent.
type AgentCreate struct {
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Model        string               `json:"model"`
	Provider     string               `json:"provider,omitempty"`
	Runtime      string               `json:"runtime,omitempty"`
	Capabilities []string             `json:"capabilities,omitempty"`
	SystemPrompt string               `json:"system_prompt,omitempty"`
	Execution    core.ExecutionConfig `json:"execution"`
	Sandbox      core.SandboxConfig   `json:"sandbox"`
	Labels       map[string]string    `json:"labels,omitempty"`
}

// AgentUpdate is a partial update; nil fields are left unchanged.
type AgentUpdate struct {
	Name         *string               `json:"name,omitempty"`
	Description  *string               `json:"description,omitempty"`
	Model        *string               `json:"model,omitempty"`
	Provider     *string               `json:"provider,omitempty"`
	SystemPrompt *string               `json:"system_prompt,omitempty"`
	Execution    *core.ExecutionConfig `json:"execution,omitempty"`
	Version      int64                 `json:"version"`
}

// CreateAgent creates an agent.
func (c *Client) CreateAgent(ctx context.Context, in AgentCreate) (*core.Agent, error) {
	var out core.Agent
	if err := c.do(ctx, "POST", "/v1/agents", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAgent fetches an agent by ID.
func (c *Client) GetAgent(ctx context.Context, id string) (*core.Agent, error) {
	var out core.Agent
	if err := c.do(ctx, "GET", "/v1/agents/"+id, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentListFilter narrows ListAgents. Labels are sent as repeated
// ?label=k=v values, so the store filters on all of them.
type AgentListFilter struct {
	Name   string
	Labels map[string]string
	// HideAuto sends auto=false: agents a CLI or collaboration run created
	// for itself are left out (PRD-035).
	HideAuto bool
	Limit    int
}

func (f AgentListFilter) query() string {
	q := url.Values{}
	if f.Name != "" {
		q.Set("name", f.Name)
	}
	if f.HideAuto {
		q.Set("auto", "false")
	}
	if f.Limit > 0 {
		q.Set("limit", itoa(f.Limit))
	}
	for k, v := range f.Labels {
		q.Add("label", k+"="+v)
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// ListAgents lists agents, optionally filtered.
func (c *Client) ListAgents(ctx context.Context, f AgentListFilter) ([]*core.Agent, error) {
	var out struct {
		Agents []*core.Agent `json:"agents"`
	}
	if err := c.do(ctx, "GET", "/v1/agents"+f.query(), nil, &out); err != nil {
		return nil, err
	}
	return out.Agents, nil
}

// UpdateAgent patches an agent. The version field enables optimistic
// concurrency; a mismatch returns a conflict error.
func (c *Client) UpdateAgent(ctx context.Context, id string, in AgentUpdate) (*core.Agent, error) {
	var out core.Agent
	if err := c.do(ctx, "PATCH", "/v1/agents/"+id, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteAgent deletes an agent.
func (c *Client) DeleteAgent(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/agents/"+id, nil, nil)
}

// RuntimeInfo describes the server's runtime configuration.
type RuntimeInfo struct {
	Version   string `json:"version"`
	Provider  string `json:"provider"`
	Runtime   string `json:"runtime"`
	Transport string `json:"transport"`
	// APIVersion, MachineID and Capabilities let another host check that
	// this server speaks a compatible API (PRD-011). Older servers omit them.
	APIVersion   int      `json:"api_version"`
	MachineID    string   `json:"machine_id"`
	Capabilities []string `json:"capabilities"`
	// BuildID, RunningTasks and BackgroundShells come from the per-user
	// daemon (PRD-052); other servers omit them.
	BuildID          string `json:"build_id,omitempty"`
	RunningTasks     int    `json:"running_tasks,omitempty"`
	BackgroundShells int    `json:"background_shells,omitempty"`
	// Unsaved is why something is in the daemon's memory only, nil when all is
	// saved.
	Unsaved *struct{ Reason, Remedy string } `json:"unsaved,omitempty"`
	// ActiveSchedules and NextScheduleAt describe its schedules (PRD-063).
	ActiveSchedules int        `json:"active_schedules,omitempty"`
	NextScheduleAt  *time.Time `json:"next_schedule_at,omitempty"`
	// Retries is nil from an older server.
	Retries *Retries `json:"retries,omitempty"`
}

// Retries is how often a server sends a model request again.
type Retries struct {
	Requests  int   `json:"requests"`    // refused, or the connection failed
	Streams   int   `json:"streams"`     // the answer broke off
	MaxWaitMS int64 `json:"max_wait_ms"` // in all, between the tries of one request
}

// StaysOpen reports whether a daemon that is asked to make way goes on taking
// prompts until it goes (api.CapabilityHandover).
func (i *RuntimeInfo) StaysOpen() bool { return slices.Contains(i.Capabilities, "handover.open") }

// Handover asks the per-user daemon to exit once nothing runs, so the next
// connect starts the newer binary (POST /v1/runtime/handover, PRD-052).
func (c *Client) Handover(ctx context.Context) error {
	return c.do(ctx, "POST", "/v1/runtime/handover", map[string]any{}, nil)
}

// RuntimeInfo fetches server runtime information.
func (c *Client) RuntimeInfo(ctx context.Context) (*RuntimeInfo, error) {
	var out RuntimeInfo
	if err := c.do(ctx, "GET", "/v1/runtime/info", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FromProgram reports that the server takes this process for one that a
// command, a hook or an MCP server of OnlyBash started.
func (c *Client) FromProgram(ctx context.Context) (bool, error) {
	var out struct {
		FromProgram bool `json:"from_program"`
	}
	err := c.do(ctx, "GET", "/v1/runtime/caller", nil, &out)
	return out.FromProgram, err
}

// Health reports server health.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.do(ctx, "GET", "/healthz", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func agentPath(id string) string { return "/v1/agents/" + id }

// TaskSubmit is the request body for submitting a task.
type TaskSubmit struct {
	Input     string                `json:"input"`
	Execution *core.ExecutionConfig `json:"execution,omitempty"`
	Metadata  map[string]string     `json:"metadata,omitempty"`
	// SessionID continues an existing session so the task sees its transcript.
	SessionID string `json:"session_id,omitempty"`
}

// TaskRef is the response to a task submission.
type TaskRef struct {
	TaskID string         `json:"task_id"`
	State  core.TaskState `json:"state"`
	// FromProgram says that the daemon took the caller for a program that it
	// started itself, so the prompt does not count as the person's.
	FromProgram bool `json:"from_program"`
	// LeftOut names the flags that do not count: a program may not give them in
	// a conversation that it did not begin.
	LeftOut []string `json:"left_out"`
}

// GetTask fetches a task.
func (c *Client) GetTask(ctx context.Context, id string) (*core.Task, error) {
	var out core.Task
	if err := c.do(ctx, "GET", "/v1/tasks/"+id, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTasks lists tasks, optionally filtered.
func (c *Client) ListTasks(ctx context.Context, filter map[string]string) ([]*core.Task, error) {
	var out struct {
		Tasks []*core.Task `json:"tasks"`
	}
	if err := c.do(ctx, "GET", "/v1/tasks"+query(filter), nil, &out); err != nil {
		return nil, err
	}
	return out.Tasks, nil
}

// conversationFilter selects what a person can resume in dir. A server that
// does not know a parameter ignores it and sends more, so callers still check
// each task.
func conversationFilter(dir string) map[string]string {
	return map[string]string{"project_dir": dir, "exact_dir": "true", "resumable": "true", "slim": "true"}
}

// Conversations returns the newest task of each conversation started in dir,
// and the titles of the sessions that have one.
func (c *Client) Conversations(ctx context.Context, dir string) ([]*core.Task, map[string]string, error) {
	f := conversationFilter(dir)
	f["latest_per_session"] = "true"
	tasks, err := c.ListTasks(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	// Those that went into a worktree of dir are still its own.
	f["project_dir"] = filepath.Join(dir, ".onlybash", "worktrees")
	delete(f, "exact_dir")
	inTrees, err := c.ListTasks(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range inTrees {
		if t.Metadata["worktree_from"] == dir {
			t.Metadata["project_dir"] = dir
			tasks = append(tasks, t)
		}
	}
	// By name, not by folder: most session records have no workspace.
	sessions, err := c.ListSessions(ctx, map[string]string{"named": "true", "slim": "true"})
	if err != nil {
		return nil, nil, err
	}
	titles := make(map[string]string, len(sessions))
	for _, s := range sessions {
		titles[s.ID] = s.Title
	}
	return tasks, titles, nil
}

// AllConversations is Conversations for every folder. A conversation that went
// into a worktree is one of the folder it came from.
func (c *Client) AllConversations(ctx context.Context) ([]*core.Task, error) {
	tasks, err := c.ListTasks(ctx, map[string]string{"latest_per_session": "true", "resumable": "true", "slim": "true"})
	for _, t := range tasks {
		if from := t.Metadata["worktree_from"]; from != "" {
			t.Metadata["project_dir"] = from
		}
	}
	return tasks, err
}

// SessionDetails tells what a list shows beside the titles of ids. A server
// from before it says that the path is not there (IsNotFound).
func (c *Client) SessionDetails(ctx context.Context, ids []string) (map[string]core.SessionDetails, error) {
	var in struct {
		Sessions []core.SessionDetails `json:"sessions"`
	}
	if err := c.do(ctx, "POST", "/v1/sessions/details", map[string]any{"session_ids": ids}, &in); err != nil {
		return nil, err
	}
	out := make(map[string]core.SessionDetails, len(in.Sessions))
	for _, d := range in.Sessions {
		out[d.SessionID] = d
	}
	return out, nil
}

// Archived tells which sessions are archived. A server that does not know the
// filter sends them all.
func (c *Client) Archived(ctx context.Context) (map[string]bool, error) {
	sessions, err := c.ListSessions(ctx, map[string]string{"archived": "true", "slim": "true"})
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, s := range sessions {
		if s.Archived {
			out[s.ID] = true
		}
	}
	return out, nil
}

// Archive hides a session in the list of --resume, or shows it again.
func (c *Client) Archive(ctx context.Context, id string, on bool) error {
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]any{"archived": on}, nil)
}

// RecentConversationTasks calls visit with the tasks of dir's conversations,
// newest first and a page at a time, until visit returns false.
func (c *Client) RecentConversationTasks(ctx context.Context, dir string, visit func([]*core.Task) bool) error {
	f := conversationFilter(dir)
	f["order"], f["limit"] = "desc", "20"
	for {
		var out struct {
			Tasks []*core.Task `json:"tasks"`
			Next  string       `json:"next_cursor"`
		}
		if err := c.do(ctx, "GET", "/v1/tasks"+query(f), nil, &out); err != nil {
			return err
		}
		if !visit(out.Tasks) || out.Next == "" {
			return nil
		}
		f["after"] = out.Next
	}
}

// Subagents lists the child tasks spawned by a parent task via the `task` tool.
func (c *Client) Subagents(ctx context.Context, taskID string) ([]*core.Task, error) {
	var out struct {
		Subagents []*core.Task `json:"subagents"`
	}
	if err := c.do(ctx, "GET", "/v1/tasks/"+taskID+"/subagents", nil, &out); err != nil {
		return nil, err
	}
	return out.Subagents, nil
}

// CancelTask requests cancellation.
//
//go:noinline
func (c *Client) CancelTask(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/tasks/"+id+"/cancel", nil, nil)
}

// Interrupt is CancelTask from the conversation's own terminal, for the
// Interrupt hooks. reason is stop, permission_denied or, when the program
// ends and none run, exit.
//
//go:noinline
func (c *Client) Interrupt(ctx context.Context, id, reason string) error {
	return c.do(ctx, "POST", "/v1/tasks/"+id+"/cancel?via=terminal&reason="+reason, nil, nil)
}

// ResumeTask resumes a task from its latest checkpoint.
func (c *Client) ResumeTask(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/tasks/"+id+"/resume", nil, nil)
}

// TaskResult is the final result of a task.
type TaskResult struct {
	TaskID string `json:"task_id"`
	State  string `json:"state"`
	Output string `json:"output"`
}

// Result fetches a task's final result. It returns a conflict error while the
// task is still running.
func (c *Client) Result(ctx context.Context, id string) (*TaskResult, error) {
	var out TaskResult
	if err := c.do(ctx, "GET", "/v1/tasks/"+id+"/result", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Events lists recorded events for a task.
func (c *Client) Events(ctx context.Context, id string, afterSeq int64) ([]*core.Event, error) {
	q := map[string]string{}
	if afterSeq > 0 {
		q["after_seq"] = itoa(int(afterSeq))
	}
	var out struct {
		Events []*core.Event `json:"events"`
	}
	if err := c.do(ctx, "GET", "/v1/tasks/"+id+"/events"+query(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Events, nil
}

// Artifacts lists artifacts produced by a task.
func (c *Client) Artifacts(ctx context.Context, taskID string) ([]*core.Artifact, error) {
	var out struct {
		Artifacts []*core.Artifact `json:"artifacts"`
	}
	if err := c.do(ctx, "GET", "/v1/tasks/"+taskID+"/artifacts", nil, &out); err != nil {
		return nil, err
	}
	return out.Artifacts, nil
}

// CreateApprovalDecision records a decision on an approval.
func (c *Client) DecideApproval(ctx context.Context, id, decision, by string) error {
	return c.do(ctx, "POST", "/v1/approvals/"+id+"/decision", map[string]string{
		"decision": decision,
		"by":       by,
	}, nil)
}

// AnswerQuestions answers a question approval (the agent's
// ask_user_question call); answers maps each question's text to the answer.
// To decline, use DecideApproval with core.ApprovalDenied. comment is only
// for a permission prompt's option that takes one, else "", or AwayAnswer.
func (c *Client) AnswerQuestions(ctx context.Context, id string, answers map[string]string, comment string) error {
	in := map[string]any{"answers": answers, "by": "user"}
	if comment == core.AwayAnswer {
		in["by"] = "timeout"
	} else if comment != "" { // an older daemon refuses the field
		in["comment"] = comment
	}
	return c.do(ctx, "POST", "/v1/approvals/"+id+"/answer", in, nil)
}

// AnswerPlan answers the question about a plan (exit_plan_mode): plan is the
// plan as the person changed it, "" for unchanged, and clear says that the
// caller carries it out in a new conversation.
func (c *Client) AnswerPlan(ctx context.Context, id, question, answer, plan string, comments []core.PlanComment, clear bool) error {
	in := map[string]any{"answers": map[string]string{question: answer}, "by": "user"}
	if plan != "" { // an older daemon refuses the fields
		in["plan"] = plan
	}
	if len(comments) > 0 {
		in["plan_comments"] = comments
	}
	if clear {
		in["clear_context"] = true
	}
	return c.do(ctx, "POST", "/v1/approvals/"+id+"/answer", in, nil)
}

// HoldQuestion lifts the time limit of a question that has one.
func (c *Client) HoldQuestion(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/approvals/"+id+"/hold", map[string]any{}, nil)
}

// AutoBlocks lists what auto mode blocked in a session, newest first.
func (c *Client) AutoBlocks(ctx context.Context, sessionID string) ([]core.AutoBlock, error) {
	var out struct {
		Blocks []core.AutoBlock `json:"blocks"`
	}
	err := c.do(ctx, "GET", "/v1/sessions/"+sessionID+"/blocks", nil, &out)
	return out.Blocks, err
}

// ApproveBlock lets a blocked action run once, or for the session.
func (c *Client) ApproveBlock(ctx context.Context, sessionID, blockID string, always bool) error {
	return c.do(ctx, "POST", "/v1/sessions/"+sessionID+"/blocks/"+blockID+"/approve", map[string]any{"always": always}, nil)
}

// ListApprovals lists approvals, optionally filtered by task or state.
func (c *Client) ListApprovals(ctx context.Context, taskID, state string) ([]*core.Approval, error) {
	var out struct {
		Approvals []*core.Approval `json:"approvals"`
	}
	q := map[string]string{}
	if taskID != "" {
		q["task_id"] = taskID
	}
	if state != "" {
		q["state"] = state
	}
	if err := c.do(ctx, "GET", "/v1/approvals"+query(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Approvals, nil
}

// CreateArtifact registers an artifact reference.
func (c *Client) CreateArtifact(ctx context.Context, a *core.Artifact) (*core.Artifact, error) {
	var out core.Artifact
	if err := c.do(ctx, "POST", "/v1/artifacts", a, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetArtifact fetches artifact metadata.
func (c *Client) GetArtifact(ctx context.Context, id string) (*core.Artifact, error) {
	var out core.Artifact
	if err := c.do(ctx, "GET", "/v1/artifacts/"+id, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSession starts a session for an agent.
func (c *Client) CreateSession(ctx context.Context, agentID string) (*core.Session, error) {
	return c.CreateProjectSession(ctx, agentID, "")
}

// CreateProjectSession opens a session in the given workspace before its first task.
func (c *Client) CreateProjectSession(ctx context.Context, agentID, workspace string) (*core.Session, error) {
	var out core.Session
	if err := c.do(ctx, "POST", agentPath(agentID)+"/sessions", map[string]string{"workspace": workspace}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSessionOn is CreateProjectSession with the model that the session is to
// use from its first turn on.
func (c *Client) CreateSessionOn(ctx context.Context, agentID, workspace, model, provider string) (*core.Session, error) {
	var out core.Session
	if err := c.do(ctx, "POST", agentPath(agentID)+"/sessions", map[string]string{"workspace": workspace, "model": model, "provider": provider}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSession fetches a session.
func (c *Client) GetSession(ctx context.Context, id string) (*core.Session, error) {
	var out core.Session
	if err := c.do(ctx, "GET", "/v1/sessions/"+id, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSessions lists sessions.
func (c *Client) ListSessions(ctx context.Context, filter map[string]string) ([]*core.Session, error) {
	var out struct {
		Sessions []*core.Session `json:"sessions"`
	}
	if err := c.do(ctx, "GET", "/v1/sessions"+query(filter), nil, &out); err != nil {
		return nil, err
	}
	return out.Sessions, nil
}

// Heartbeat extends a session lease.
func (c *Client) Heartbeat(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+id+"/heartbeat", nil, nil)
}

// PauseSession pauses a session between turns.
func (c *Client) PauseSession(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+id+"/pause", nil, nil)
}

// CloseSession terminates and unregisters a session.
func (c *Client) CloseSession(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+id+"/close", nil, nil)
}

// PostMessage hands text typed during a turn to the session's running turn,
// which reads it at its next tool boundary. It reports false (no error)
// when no turn is running: send the text as a task then. taskID names the
// turn; "" is the session's newest.
//
//go:noinline
func (c *Client) PostMessage(ctx context.Context, sessionID, taskID, id, text string) (bool, error) {
	return c.PostTyped(ctx, sessionID, taskID, id, text, nil, nil)
}

// PostFromAgent is PostMessage for a text that another agent or a script
// wrote: it authorizes nothing. from is the message_from of the turn it starts
// when the running one does not read it. With the same id it can be sent again
// to a server that has the capability messages.once.
//
//go:noinline
func (c *Client) PostFromAgent(ctx context.Context, sessionID, taskID, id, from, text string) (bool, error) {
	return c.post(ctx, "/v1/sessions/"+sessionID+"/messages?from_agent=true&from="+url.QueryEscape(from)+"&task_id="+url.QueryEscape(taskID), map[string]any{"id": id, "text": text})
}

// MessageState is where a message is that was posted to a running turn.
type MessageState struct {
	Status  string `json:"status"`  // "queued", or "read"
	TaskID  string `json:"task_id"` // the turn that read it
	Blocked bool   `json:"blocked"` // a hook kept it from the model
}

// MessageState asks for it. The server has the capability messages.turn.
func (c *Client) MessageState(ctx context.Context, sessionID, id string) (*MessageState, error) {
	var out MessageState
	if err := c.do(ctx, "GET", "/v1/sessions/"+url.PathEscape(sessionID)+"/messages/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PostTyped is PostMessage for a text that a person typed, with the "@file"
// mentions and the absolute paths in it. A server that does not know them
// refuses the message, which then goes as the next turn.
func (c *Client) PostTyped(ctx context.Context, sessionID, taskID, id, text string, mentions, named []string) (bool, error) {
	path := "/v1/sessions/" + sessionID + "/messages"
	if taskID != "" {
		path += "?task_id=" + url.QueryEscape(taskID)
	}
	return c.postTyped(ctx, path, id, text, mentions, named)
}

func (c *Client) postTyped(ctx context.Context, path, id, text string, mentions, named []string) (bool, error) {
	body := map[string]any{"id": id, "text": text}
	if len(mentions) > 0 {
		body["file_mentions"], body["named_files"] = mentions, named
	}
	return c.post(ctx, path, body)
}

// PostAndLeave is PostTyped from a terminal that does not wait: when the turn
// ends without reading the text, the server starts one for it. An older server
// drops it then.
func (c *Client) PostAndLeave(ctx context.Context, sessionID, taskID, id, text string, mentions, named []string) (bool, error) {
	return c.postTyped(ctx, "/v1/sessions/"+sessionID+"/messages?stays=true&task_id="+url.QueryEscape(taskID), id, text, mentions, named)
}

// LeaveMessages is said by a terminal that leaves: it will not send these
// messages again.
func (c *Client) LeaveMessages(ctx context.Context, sessionID string, ids []string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+sessionID+"/messages/leave?"+url.Values{"id": ids}.Encode(), nil, nil)
}

// PostShellOutput is PostMessage for a "!" command with its output: nobody
// typed it, so it authorizes nothing.
func (c *Client) PostShellOutput(ctx context.Context, sessionID, taskID, id, text string) (bool, error) {
	return c.post(ctx, "/v1/sessions/"+sessionID+"/messages?from_agent=true&shell_output=true&task_id="+url.QueryEscape(taskID), map[string]any{"id": id, "text": text})
}

// KeepShellOutput puts a "!" command with its output into a conversation that
// the person leaves. While a turn starts or ends there it tries again, as long
// as ctx lasts. id is that of the post to a turn which may not have read it, or "".
func (c *Client) KeepShellOutput(ctx context.Context, sessionID, id, text string) error {
	path := "/v1/sessions/" + sessionID + "/shell-output"
	if id != "" {
		path += "?id=" + url.QueryEscape(id)
	}
	for {
		err := c.do(ctx, "POST", path, map[string]any{"text": text}, nil)
		if !IsConflict(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// WithdrawMessages takes back messages posted to a running turn and returns the
// IDs of those that it had not read, and now will not.
func (c *Client) WithdrawMessages(ctx context.Context, sessionID string, ids []string) ([]string, error) {
	var out struct {
		Withdrawn []string `json:"withdrawn"`
	}
	err := c.do(ctx, "DELETE", "/v1/sessions/"+sessionID+"/messages?"+url.Values{"id": ids}.Encode(), nil, &out)
	return out.Withdrawn, err
}

func (c *Client) post(ctx context.Context, path string, body map[string]any) (bool, error) {
	err := c.do(ctx, "POST", path, body, nil)
	if IsConflict(err) {
		return false, nil
	}
	return err == nil, err
}

// DeleteSession deletes a session completely: its tasks, events,
// subagents and folder go with it.
//
//go:noinline
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/sessions/"+id, nil, nil)
}

// Transcript fetches the model-editable working memory.
func (c *Client) Transcript(ctx context.Context, id string) (map[string]any, error) {
	var out map[string]any
	if err := c.do(ctx, "GET", "/v1/sessions/"+id+"/transcript", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// EachTranscriptEntry reads a transcript as it arrives: entry is called for
// each one, in order, and must decode exactly one value. Memory follows one
// entry. An error of entry is returned as it is.
func (c *Client) EachTranscriptEntry(ctx context.Context, id string, entry func(*json.Decoder) error) error {
	var own error
	err := c.do(ctx, "GET", "/v1/sessions/"+id+"/transcript", nil, func(r io.Reader) error {
		dec := json.NewDecoder(r)
		if t, err := dec.Token(); err != nil || t != json.Delim('{') {
			return cmp.Or(err, errors.New("not an object"))
		}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			if key != "entries" {
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return err
				}
				continue
			}
			switch t, err := dec.Token(); {
			case err != nil:
				return err
			case t == nil: // "entries": null
				continue
			case t != json.Delim('['):
				return errors.New("entries is not a list")
			}
			for dec.More() {
				if own = entry(dec); own != nil {
					return own
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
		}
		_, err := dec.Token() // the end: an answer cut short is an error
		return err
	})
	if own != nil {
		return own
	}
	return err
}

// TranscriptPage is some of a transcript's entries and where they sit:
// Offset is the index of the first, Total how many there are (PRD-049).
type TranscriptPage struct {
	Entries []map[string]any `json:"entries"`
	Total   int              `json:"total"`
	Offset  int              `json:"offset"`
}

// TranscriptTail returns the last n entries. An older server, which does
// not know tail, returns the whole transcript: then Total is the entry
// count and Offset 0, so callers need not tell the two apart.
func (c *Client) TranscriptTail(ctx context.Context, id string, n int) (*TranscriptPage, error) {
	var out TranscriptPage
	if err := c.do(ctx, "GET", "/v1/sessions/"+id+"/transcript?tail="+strconv.Itoa(n), nil, &out); err != nil {
		return nil, err
	}
	if out.Total < out.Offset+len(out.Entries) {
		out.Total, out.Offset = len(out.Entries), 0
	}
	return &out, nil
}

// TranscriptWindow returns limit entries from offset. An older server,
// which knows neither, returns the whole transcript: then Offset is 0 and
// Total the entry count, which callers detect by Offset != offset.
func (c *Client) TranscriptWindow(ctx context.Context, id string, offset, limit int) (*TranscriptPage, error) {
	var out TranscriptPage
	path := "/v1/sessions/" + id + "/transcript?offset=" + strconv.Itoa(offset) + "&limit=" + strconv.Itoa(limit)
	if err := c.do(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	if out.Total < out.Offset+len(out.Entries) {
		out.Total, out.Offset = len(out.Entries), 0
	}
	return &out, nil
}

// PutTranscript replaces the transcript.
func (c *Client) PutTranscript(ctx context.Context, id string, t map[string]any) error {
	return c.do(ctx, "PUT", "/v1/sessions/"+id+"/transcript", t, nil)
}

// CopyTranscript gives session to the entries of session from, with the
// images they show.
func (c *Client) CopyTranscript(ctx context.Context, from, to string, entries []map[string]any) error {
	body := map[string]any{"entries": entries}
	for _, e := range entries {
		// Named only when needed: an older server does not know the field.
		if e["images"] != nil {
			body["images_from"] = from
			break
		}
	}
	src, err := c.GetSession(ctx, from)
	if err != nil {
		return err
	}
	if len(src.SkillHooks)+len(src.SkillFolders) > 0 || src.Restricted {
		body["images_from"] = from // its skills, their hooks and --restricted go on in the copy
	}
	return c.PutTranscript(ctx, to, body)
}

// Checkpoints lists infrastructure checkpoints for a session.
func (c *Client) Checkpoints(ctx context.Context, id string) ([]*core.Checkpoint, error) {
	var out struct {
		Checkpoints []*core.Checkpoint `json:"checkpoints"`
	}
	if err := c.do(ctx, "GET", "/v1/sessions/"+id+"/checkpoints", nil, &out); err != nil {
		return nil, err
	}
	return out.Checkpoints, nil
}

// FabricSessions returns the live registry view.
func (c *Client) FabricSessions(ctx context.Context) ([]map[string]any, error) {
	var out struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := c.do(ctx, "GET", "/v1/fabric/sessions", nil, &out); err != nil {
		return nil, err
	}
	return out.Sessions, nil
}

// SendMessage sends an AMP envelope through the fabric.
func (c *Client) SendMessage(ctx context.Context, m *core.Message) error {
	return c.do(ctx, "POST", "/v1/fabric/messages", m, nil)
}

// ModelCatalog is GET /v1/models: every provider and its models.
type ModelCatalog struct {
	Provider  string           `json:"provider"`
	Model     string           `json:"model"`
	Providers []ProviderModels `json:"providers"`
	Detecting bool             `json:"detecting,omitempty"`
}

// ProviderModels is one provider in the catalog.
type ProviderModels struct {
	Name         string   `json:"name"`
	Title        string   `json:"title"`
	Active       bool     `json:"active"`
	Configured   bool     `json:"configured"`
	Local        bool     `json:"local,omitempty"`
	KeyEnv       []string `json:"key_env,omitempty"`
	Auth         string   `json:"auth,omitempty"`
	DefaultModel string   `json:"default_model,omitempty"`
	Models       []string `json:"models"`
	Source       string   `json:"source,omitempty"`
	Error        string   `json:"error,omitempty"`
	// Reachable and Detected are what a look for a server on this computer
	// found; nil when nobody has looked. Start is the command to start it.
	Reachable *bool  `json:"reachable,omitempty"`
	Detected  *bool  `json:"detected,omitempty"`
	Start     string `json:"start,omitempty"`
	// NoVision are the models known to take no images: the provider's list
	// says so, or one refused an image since the daemon started.
	NoVision []string `json:"no_vision,omitempty"`
	// NoTools are the models that take no tools, as the provider's list says.
	NoTools []string `json:"no_tools,omitempty"`
}

// ListModels returns the server's model catalog.
func (c *Client) ListModels(ctx context.Context) (*ModelCatalog, error) {
	return c.FindModels(ctx, "")
}

// FindModels is ListModels that says what to do about servers on the server's
// own computer: "now" looks for them again, "off" does not look.
func (c *Client) FindModels(ctx context.Context, detect string) (*ModelCatalog, error) {
	path := "/v1/models"
	if detect != "" {
		path += "?detect=" + detect
	}
	var out ModelCatalog
	if err := c.do(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CompactResult reports a session compaction.
type CompactResult struct {
	Trigger      string `json:"trigger"`
	TokensBefore int    `json:"tokens_before"`
	TokensAfter  int    `json:"tokens_after"`
	Entries      int    `json:"entries_before"`
	Summary      string `json:"summary"`
	Tokens       int64  `json:"tokens"`
	// CostUSD is nil when the model has no known price.
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// HookMessages is what PreCompact and SessionStart hooks had to say.
	HookMessages []string `json:"hook_messages,omitempty"`
}

// CompactUsage is what a failed compaction used (APIError.Usage).
type CompactUsage struct {
	Tokens int64 `json:"tokens"`
	// CostUSD is nil when the model has no known price.
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// CompactSession summarises a session's transcript in place, so the next
// turn starts from the summary. instructions, if any, steer the summary.
func (c *Client) CompactSession(ctx context.Context, sessionID, instructions string) (*CompactResult, error) {
	var out CompactResult
	body := map[string]string{"instructions": instructions}
	if err := c.do(ctx, "POST", "/v1/sessions/"+sessionID+"/compact", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SessionHookResult is what a session's hooks had to say.
type SessionHookResult struct {
	TerminalSequence string   `json:"terminal_sequence,omitempty"`
	Messages         []string `json:"messages,omitempty"`
	// Later: the hooks run when the turn that still works has ended.
	Later bool `json:"later,omitempty"`
}

// SessionHook tells the server that a session has ended (event SessionEnd,
// kind its reason) or that a person is needed (Notification), for the hooks.
func (c *Client) SessionHook(ctx context.Context, sessionID, event, kind, message string) (*SessionHookResult, error) {
	var out SessionHookResult
	body := map[string]string{"event": event, "kind": kind, "message": message}
	if err := c.do(ctx, "POST", "/v1/sessions/"+sessionID+"/hooks", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SkillList is the GET /v1/skills response.
type SkillList struct {
	Skills   []skills.Skill `json:"skills"`
	Problems []string       `json:"problems,omitempty"`
	Locked   bool           `json:"locked,omitempty"` // they come from plugins only
	Uses     *skills.Uses   `json:"uses,omitempty"`
}

// HookList is the GET /v1/hooks response.
type HookList struct {
	hooks.Set
	Pending int `json:"pending"`
}

// MCPList is the GET /v1/mcp response.
type MCPList struct {
	Servers []mcp.Status `json:"servers"`
	Error   string       `json:"error,omitempty"`
}

// extensionQuery names a project and the --plugin-dir folders of a
// conversation.
func extensionQuery(projectDir string, pluginDirs []string) url.Values {
	return url.Values{"project_dir": {projectDir}, "plugin_dir": pluginDirs}
}

// Folders are those of a conversation's --plugin-dir and --add-dir, and its
// --setting-sources.
type Folders struct {
	Plugins, Added []string
	Sources        string
}

func (f Folders) query(projectDir string) url.Values {
	q := extensionQuery(projectDir, f.Plugins)
	q["add_dir"] = f.Added
	if f.Sources != "" {
		q.Set("setting_sources", f.Sources)
	}
	return q
}

// ListSkills returns the skills runs get for projectDir ("" = none; the
// server honours it only as the per-user daemon).
func (c *Client) ListSkills(ctx context.Context, projectDir, session string, more Folders) (*SkillList, error) {
	var out SkillList
	q := more.query(projectDir)
	q.Set("session_id", session)
	if err := c.do(ctx, "GET", "/v1/skills?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentDefinitionList is the GET /v1/agent-definitions response.
type AgentDefinitionList struct {
	Definitions []agentdefs.Definition `json:"definitions"`
	Problems    []string               `json:"problems,omitempty"`
}

// MainAgent looks up the agent of a file that a conversation is to run as.
func (c *Client) MainAgent(ctx context.Context, in *agentdefs.MainRequest) (*agentdefs.Main, error) {
	var out agentdefs.Main
	if err := c.do(ctx, "POST", "/v1/agent-definitions/main", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAgentDefinitions returns the agents defined in files for projectDir.
func (c *Client) ListAgentDefinitions(ctx context.Context, projectDir string, more Folders) (*AgentDefinitionList, error) {
	var out AgentDefinitionList
	if err := c.do(ctx, "GET", "/v1/agent-definitions?"+more.query(projectDir).Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListHooks returns the command hooks configured for projectDir and what was
// decided about each. It changes nothing: approving is done on the daemon's
// machine.
func (c *Client) ListHooks(ctx context.Context, projectDir string) (*HookList, error) {
	var out HookList
	if err := c.do(ctx, "GET", "/v1/hooks?project_dir="+url.QueryEscape(projectDir), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListMCP returns the MCP servers configured for projectDir and their live
// state; the server connects each one to report it.
func (c *Client) ListMCP(ctx context.Context, projectDir string, pluginDirs ...string) (*MCPList, error) {
	var out MCPList
	if err := c.do(ctx, "GET", "/v1/mcp?"+extensionQuery(projectDir, pluginDirs).Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReconnectMCP is ListMCP after connecting again to a server, or for "all" to
// those that are not connected.
func (c *Client) ReconnectMCP(ctx context.Context, projectDir, server string, pluginDirs ...string) (*MCPList, error) {
	var out MCPList
	if err := c.do(ctx, "POST", "/v1/mcp/"+url.PathEscape(server)+"/reconnect?"+extensionQuery(projectDir, pluginDirs).Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenameSession sets a session's title ("" clears it).
//
//go:noinline
func (c *Client) RenameSession(ctx context.Context, id, title string) error {
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]string{"title": title}, nil)
}

// Subtask starts a subagent with a copy of the session's conversation. The
// title is what it is called on screen.
func (c *Client) Subtask(ctx context.Context, sessionID, task, title string) (*Subtask, error) {
	var out Subtask
	return &out, c.do(ctx, "POST", "/v1/sessions/"+sessionID+"/subtasks", map[string]string{"task": task, "description": title}, &out)
}

// Subtask is what Client.Subtask started.
type Subtask struct {
	TaskID       string `json:"task_id"`
	ParentTaskID string `json:"parent_task_id"`
	AgentID      string `json:"agent_id"`
}

// PinSession keeps a session on top of the agents hub and from being deleted
// for its age.
func (c *Client) PinSession(ctx context.Context, id string, pinned bool) error {
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]bool{"pinned": pinned}, nil)
}

// CleanupPlan lists what the next cleanup deletes.
func (c *Client) CleanupPlan(ctx context.Context) (*core.CleanupPlan, error) {
	var out core.CleanupPlan
	return &out, c.do(ctx, "GET", "/v1/cleanup", nil, &out)
}

// PurgePlan lists what is kept about the project in the folder path, or about
// core.EveryProject.
func (c *Client) PurgePlan(ctx context.Context, path string) (*core.PurgePlan, error) {
	var out core.PurgePlan
	query := "path=" + url.QueryEscape(path)
	if path == core.EveryProject {
		query = "all=1"
	}
	return &out, c.do(ctx, "GET", "/v1/purge?"+query, nil, &out)
}

// Purge deletes items, by the ids of a PurgePlan, however long it takes.
func (c *Client) Purge(ctx context.Context, path string, items []string) (*core.PurgePlan, error) {
	hc := *c.http
	hc.Timeout = 0
	slow := *c
	slow.http = &hc
	var out core.PurgePlan
	in := map[string]any{"path": path, "items": items}
	if path == core.EveryProject {
		in = map[string]any{"all": true, "items": items}
	}
	return &out, slow.do(ctx, "POST", "/v1/purge", in, &out)
}

// SetSessionBackground keeps a session listed between tasks and optionally sets its title.
func (c *Client) SetSessionBackground(ctx context.Context, id string, background bool, title string) error {
	body := map[string]any{"background": background}
	if title != "" {
		body["title"] = title
	}
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, body, nil)
}

// MarkCopy says which session a background session is a copy of. A server
// before it had the field refuses it.
func (c *Client) MarkCopy(ctx context.Context, id, from string) error {
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]any{"background": true, "copy_of": from}, nil)
}

// MarkBranch says which session a copy that the person goes on in was made
// from, and the mode it has ("" leaves it): what works with the conversation
// before the copy's first turn takes the rest from there. An older server
// refuses it.
func (c *Client) MarkBranch(ctx context.Context, id, from string, mode core.PermissionMode) error {
	body := map[string]any{"copy_of": from}
	if mode != "" {
		body["permission_mode"] = mode
	}
	return c.do(ctx, "PATCH", "/v1/sessions/"+id, body, nil)
}

// SetPermissionMode changes a session's permission mode (auto, manual,
// acceptEdits, plan, bypassPermissions), effective at its next tool call.
func (c *Client) SetPermissionMode(ctx context.Context, id, mode string) error {
	_, err := c.ChangePermissionMode(ctx, id, mode)
	return err
}

// ChangePermissionMode is SetPermissionMode that also says what the person
// should know: the mode applies, but could not be stored yet.
func (c *Client) ChangePermissionMode(ctx context.Context, id, mode string) (unsaved string, err error) {
	var sess struct {
		Unsaved string `json:"permission_mode_unsaved"`
	}
	err = c.do(ctx, "PATCH", "/v1/sessions/"+id, map[string]string{"permission_mode": mode}, &sess)
	return sess.Unsaved, err
}

// SetSessionModel stores the model and provider a session runs on for its
// future turns (the TUI's /model session-only choice). An empty model or
// provider falls back to the session's agent.
//
//go:noinline
func (c *Client) SetSessionModel(ctx context.Context, id, model, provider string) error {
	_, err := c.SwitchModel(ctx, id, map[string]any{"model": model, "provider": provider})
	return err
}

// SwitchModel is SetSessionModel with what the hooks around a switch need:
// source (command or picker) and confirmed. It returns what they have to say.
func (c *Client) SwitchModel(ctx context.Context, id string, fields map[string]any) ([]string, error) {
	var out struct {
		Messages []string `json:"hook_messages"`
	}
	err := c.do(ctx, "PATCH", "/v1/sessions/"+id, fields, &out)
	return out.Messages, err
}

// AsksToSwitch is the question of a PreModelSwitch hook in err, or "".
func AsksToSwitch(err error) string {
	var refused *APIError
	if errors.As(err, &refused) && refused.Code == "model_switch_ask" {
		return refused.Message
	}
	return ""
}

// Page fetches one page of a list, whose next_cursor the methods for whole
// lists leave out.
func (c *Client) Page(ctx context.Context, path string, filter map[string]string, out any) error {
	return c.do(ctx, "GET", path+query(filter), nil, out)
}

// AnswerFrom is AnswerQuestions for somebody at by, such as a browser.
func (c *Client) AnswerFrom(ctx context.Context, id, by string, answers map[string]string, comment string) error {
	in := map[string]any{"answers": answers, "by": by}
	if comment != "" {
		in["comment"] = comment
	}
	return c.do(ctx, "POST", "/v1/approvals/"+id+"/answer", in, nil)
}

// Opened tells the server the flags with which a terminal opened a
// conversation, as the metadata of a prompt.
func (c *Client) Opened(ctx context.Context, sessionID string, metadata map[string]string) error {
	return c.do(ctx, "POST", "/v1/sessions/"+url.PathEscape(sessionID)+"/opened", map[string]any{"metadata": metadata}, nil)
}
