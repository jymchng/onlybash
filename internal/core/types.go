// Package core defines the shared domain model of OnlyBash: agents, sessions,
// tasks, artifacts, checkpoints and the message envelope used by the
// Distributed Agent Session Fabric (DASF).
//
// The types here are deliberately transport- and storage-agnostic. The API
// layer, the session fabric and the Freehand runtime all agree on these
// structures so that a session can move between machines without changing
// its logical identity.
package core

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// ProtocolVersion is the version of the OnlyBash Agent Message Protocol (AMP)
// envelope. It is stamped on every message.
const ProtocolVersion = "1.0"

// AutonomyMode selects how much scaffolding the runtime applies.
type AutonomyMode string

const (
	// ModeGuided prescribes tools and workflows (weak models, predictable tasks).
	ModeGuided AutonomyMode = "guided"
	// ModeAdaptive lets the model choose tools and workflow inside constraints.
	ModeAdaptive AutonomyMode = "adaptive"
	// ModeAutonomous lets the model control execution, memory and delegation.
	ModeAutonomous AutonomyMode = "autonomous"
)

// Valid reports whether the mode is recognised.
func (m AutonomyMode) Valid() bool {
	switch m {
	case ModeGuided, ModeAdaptive, ModeAutonomous:
		return true
	}
	return false
}

// ParseAutonomyMode validates and normalises a mode string.
func ParseAutonomyMode(s string) (AutonomyMode, error) {
	m := AutonomyMode(strings.ToLower(strings.TrimSpace(s)))
	if !m.Valid() {
		return "", errs.Errorf("unknown autonomy mode %q (want guided, adaptive or autonomous)", s)
	}
	return m, nil
}

// SessionStatus is the lifecycle status of a running session.
type SessionStatus string

const (
	SessionStarting SessionStatus = "starting"
	SessionRunning  SessionStatus = "running"
	SessionIdle     SessionStatus = "idle"
	SessionBusy     SessionStatus = "busy"
	SessionPaused   SessionStatus = "paused"
	SessionStopping SessionStatus = "stopping"
	SessionStopped  SessionStatus = "stopped"
	SessionOffline  SessionStatus = "offline"
	SessionFailed   SessionStatus = "failed"
)

// TaskState is the lifecycle state of a task. It mirrors the state machine
// documented in the PRD:
//
//	CREATED -> ACCEPTED -> RUNNING -> {WAITING_FOR_APPROVAL, WAITING_FOR_AGENT, RECOVERING}
//	                                 -> COMPLETED | FAILED | CANCELLED
type TaskState string

const (
	TaskCreated         TaskState = "CREATED"
	TaskAccepted        TaskState = "ACCEPTED"
	TaskRunning         TaskState = "RUNNING"
	TaskWaitingApproval TaskState = "WAITING_FOR_APPROVAL"
	TaskWaitingAgent    TaskState = "WAITING_FOR_AGENT"
	TaskRecovering      TaskState = "RECOVERING"
	TaskCompleted       TaskState = "COMPLETED"
	TaskFailed          TaskState = "FAILED"
	TaskCancelled       TaskState = "CANCELLED"
)

// Terminal reports whether no further state transition is expected.
//
//go:noinline
func (s TaskState) Terminal() bool {
	switch s {
	case TaskCompleted, TaskFailed, TaskCancelled:
		return true
	}
	return false
}

// Valid reports whether the state is recognised.
func (s TaskState) Valid() bool {
	switch s {
	case TaskCreated, TaskAccepted, TaskRunning, TaskWaitingApproval,
		TaskWaitingAgent, TaskRecovering, TaskCompleted, TaskFailed, TaskCancelled:
		return true
	}
	return false
}

// CanTransitionTo encodes the permitted task state machine.
func (s TaskState) CanTransitionTo(next TaskState) bool {
	if s == next {
		return false
	}
	if s.Terminal() {
		return false
	}
	switch s {
	case TaskCreated:
		return next == TaskAccepted || next == TaskCancelled || next == TaskFailed
	case TaskAccepted:
		return next == TaskRunning || next == TaskCancelled || next == TaskFailed
	case TaskRunning:
		return next == TaskWaitingApproval || next == TaskWaitingAgent ||
			next == TaskRecovering || next == TaskCompleted ||
			next == TaskFailed || next == TaskCancelled
	case TaskWaitingApproval:
		return next == TaskRunning || next == TaskFailed || next == TaskCancelled
	case TaskWaitingAgent:
		return next == TaskRunning || next == TaskFailed || next == TaskCancelled
	case TaskRecovering:
		return next == TaskRunning || next == TaskFailed || next == TaskCancelled
	}
	return false
}

// ErrInvalidTransition is returned when a task state transition is rejected.
var ErrInvalidTransition = errors.New("invalid task state transition")

// TransitionTo validates and returns the next state, or an error.
func (s TaskState) TransitionTo(next TaskState) (TaskState, error) {
	if !next.Valid() {
		return s, errs.Errorf("%w: unknown state %q", ErrInvalidTransition, next)
	}
	if !s.CanTransitionTo(next) {
		return s, errs.Errorf("%w: %s -> %s", ErrInvalidTransition, s, next)
	}
	return next, nil
}

// ExecutionConfig describes the resource and autonomy boundaries of an agent.
// It defines desired outcomes and permitted bounds, never a workflow.
type ExecutionConfig struct {
	Mode           AutonomyMode `json:"mode" yaml:"mode"`
	MaxRuntimeSec  int          `json:"max_runtime" yaml:"max_runtime"`
	MaxBudgetUSD   float64      `json:"max_budget" yaml:"max_budget"`
	MaxTokens      int64        `json:"max_tokens" yaml:"max_tokens"`
	MaxTurns       int          `json:"max_turns" yaml:"max_turns"`
	MaxToolOutput  int          `json:"max_tool_output" yaml:"max_tool_output"`
	ApprovalPolicy string       `json:"approval_policy" yaml:"approval_policy"` // never | sensitive | always
	// PermissionMode is Claude Code's permission mode for the run (empty:
	// auto). See PermissionMode.
	PermissionMode PermissionMode `json:"permission_mode,omitempty" yaml:"permission_mode,omitempty"`
	// Unlimited removes every limit (tokens, cost, turns, wall time). A
	// delegated subagent runs unlimited so a long research task is never cut
	// off mid-turn by an inherited budget.
	Unlimited bool `json:"unlimited,omitempty" yaml:"unlimited,omitempty"`
}

// PermissionMode decides which actions run without asking, as Claude
// Code's permission modes (shift+tab cycles them).
type PermissionMode string

const (
	// PermAuto runs everything except actions judged risky, which are
	// refused with a reason.
	PermAuto PermissionMode = "auto"
	// PermManual asks before file edits, commands that change anything and
	// web requests.
	PermManual PermissionMode = "manual"
	// PermAcceptEdits edits files without asking; commands still ask
	// unless read-only or simple file operations.
	PermAcceptEdits PermissionMode = "acceptEdits"
	// PermPlan is read-only: the agent researches and presents a plan
	// (exit_plan_mode) before changing anything.
	PermPlan PermissionMode = "plan"
	// PermBypass asks only before removing the home folder, the disk or the
	// working folder (PRD-075). Offered only when enabled at launch.
	PermBypass PermissionMode = "bypassPermissions"
	// PermDontAsk is manual without prompts: what manual would ask about
	// is refused unless an allow rule permits it (Claude Code's dontAsk).
	PermDontAsk PermissionMode = "dontAsk"
)

// ParsePermissionMode reads a mode by its OnlyBash or Claude Code name
// ("default" is Claude Code's name for manual).
func ParsePermissionMode(s string) (PermissionMode, bool) {
	if strings.EqualFold(strings.TrimSpace(s), "default") {
		return PermManual, true
	}
	m := PermissionMode(strings.TrimSpace(s))
	return m, m.Valid()
}

// Valid reports whether m is a known mode (empty counts as auto).
func (m PermissionMode) Valid() bool {
	switch m {
	case "", PermAuto, PermManual, PermAcceptEdits, PermPlan, PermBypass, PermDontAsk:
		return true
	}
	return false
}

// DefaultExecutionConfig returns the defaults for an agent. The owner wants no
// limit of any kind by default: tokens, cost, turns and wall time are all
// unlimited (0 means unlimited throughout the meter and loop). A caller that
// wants a cap sets it explicitly (--max-turns, --max-budget-usd, config
// execution limits). The per-tool output cap stays, since it bounds a single
// tool result rather than the run.
func DefaultExecutionConfig() ExecutionConfig {
	return ExecutionConfig{
		Mode:           ModeAutonomous,
		MaxRuntimeSec:  0, // unlimited
		MaxBudgetUSD:   0, // unlimited
		MaxTokens:      0, // unlimited
		MaxTurns:       0, // unlimited
		MaxToolOutput:  64 * 1024,
		ApprovalPolicy: ApprovalSensitive,
	}
}

// Approval policies.
const (
	ApprovalNever     = "never"
	ApprovalSensitive = "sensitive"
	ApprovalAlways    = "always"
)

// SandboxConfig controls infrastructure-level execution boundaries.
type SandboxConfig struct {
	// Executor selects the execution backend: "local", "docker" or "none".
	Executor string `json:"executor" yaml:"executor"`
	// Image is the container image used by the docker executor.
	Image string `json:"image" yaml:"image"`
	// Network permits outbound network access from the sandbox.
	Network bool `json:"network" yaml:"network"`
	// AllowHostFS permits access outside the workspace (denied by default).
	AllowHostFS bool `json:"allow_host_fs" yaml:"allow_host_fs"`
	// CPULimit is the Docker CPU quota (e.g. "2").
	CPULimit string `json:"cpu_limit" yaml:"cpu_limit"`
	// MemoryLimit is the Docker memory limit (e.g. "2g").
	MemoryLimit string `json:"memory_limit" yaml:"memory_limit"`
	// PidsLimit caps process count inside the sandbox.
	PidsLimit int `json:"pids_limit" yaml:"pids_limit"`
	// AllowedEnv lists environment variables forwarded into the sandbox.
	AllowedEnv []string `json:"allowed_env" yaml:"allowed_env"`
}

// Agent is the logical identity, configuration and capability definition.
type Agent struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Model        string            `json:"model"`
	Provider     string            `json:"provider"`
	Runtime      string            `json:"runtime"`
	Capabilities []string          `json:"capabilities"`
	SystemPrompt string            `json:"system_prompt,omitempty"`
	Execution    ExecutionConfig   `json:"execution"`
	Sandbox      SandboxConfig     `json:"sandbox"`
	Labels       map[string]string `json:"labels,omitempty"`
	Version      int64             `json:"version"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// RuntimeName identifies the execution runtime implementation.
const RuntimeFreehand = "freehand"

// Endpoint is a transport-agnostic communication address for a session.
type Endpoint struct {
	Transport string `json:"transport"` // uds | nats | grpc | a2a
	Address   string `json:"address,omitempty"`
	Subject   string `json:"subject,omitempty"`
}

// Resources is the resource meter / budget attached to a session.
type Resources struct {
	MaxTokens  int64     `json:"max_tokens"`
	MaxRuntime int       `json:"max_runtime"`
	MaxCost    float64   `json:"max_cost"`
	UsedTokens int64     `json:"used_tokens"`
	UsedCost   float64   `json:"used_cost"`
	StartedAt  time.Time `json:"started_at"`
	ElapsedSec int64     `json:"elapsed_sec"`
}

// Remaining reports the remaining budget values. A zero limit is unlimited:
// it reports the maximum (math.MaxInt64, +Inf cost) rather than a negative
// remainder, so a run with no budget never looks exhausted.
func (r Resources) Remaining(now time.Time) (tokens int64, cost float64, runtime time.Duration) {
	if r.MaxTokens > 0 {
		tokens = r.MaxTokens - r.UsedTokens
	} else {
		tokens = math.MaxInt64
	}
	if r.MaxCost > 0 {
		cost = r.MaxCost - r.UsedCost
	} else {
		cost = math.Inf(1)
	}
	if r.MaxRuntime <= 0 {
		runtime = time.Duration(math.MaxInt64)
	} else if r.StartedAt.IsZero() {
		runtime = time.Duration(r.MaxRuntime) * time.Second
	} else {
		runtime = r.StartedAt.Add(time.Duration(r.MaxRuntime) * time.Second).Sub(now)
	}
	return tokens, cost, runtime
}

// SessionOpened are flags as the metadata of a prompt has them, those that
// take something away, and when the conversation was opened with them.
type SessionOpened struct {
	At       time.Time         `json:"at"`
	Metadata map[string]string `json:"metadata"`
}

// SessionWorktree is a worktree that a conversation works in.
type SessionWorktree struct {
	Path string `json:"path"` // its top
	Dir  string `json:"dir"`  // the folder in it
	// From is the folder the conversation came from, and goes back to, and
	// SettingsDir the one whose settings it had there, "" for the same.
	From        string `json:"from"`
	SettingsDir string `json:"settings_dir,omitempty"`
	Repo        string `json:"repo,omitempty"` // the main checkout, "" outside git
	Branch      string `json:"branch,omitempty"`
	Base        string `json:"base,omitempty"` // the commit it started from, when that is known
	// Made is set when it was made for the conversation, which may then
	// remove it, and Hooked when a WorktreeCreate hook did that.
	Made   bool `json:"made,omitempty"`
	Hooked bool `json:"hooked,omitempty"`
}

// Session is one running or resumable execution instance of an agent.
type Session struct {
	ID         string `json:"session_id"`
	AgentID    string `json:"agent_id"`
	Background bool   `json:"background,omitempty"` // kept in the agents hub between turns
	// KeepsFlags is set for good once it was in the background: opened again, it
	// goes on with the flags that it was started with, also after a stop.
	KeepsFlags bool `json:"keeps_flags,omitempty"`
	Pinned     bool `json:"pinned,omitempty"` // on top of the hub, and never deleted for its age
	// Title names the session in the hub (ctrl+r renames it); empty uses
	// the agent's name.
	Title string `json:"title,omitempty"`
	// TitleAuto says that Title was made from the first prompt: no name that
	// a person or a hook gave.
	TitleAuto bool `json:"title_auto,omitempty"`
	// Branch is the git branch its folder was on at the last turn.
	Branch    string `json:"branch,omitempty"`
	MachineID string `json:"machine_id"`
	RuntimeID string `json:"runtime_id,omitempty"`
	Runtime   string `json:"runtime"`
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	// PermissionMode is the session's current permission mode: set with
	// PATCH, by a turn that names one, or by an approval. It outlives the
	// server. Empty when nothing named one: the settings decide.
	PermissionMode PermissionMode `json:"permission_mode,omitempty"`
	// PermissionModeAt is when PermissionMode was stored. A version that
	// does not keep the mode drops it, or runs turns after it.
	PermissionModeAt time.Time     `json:"permission_mode_at,omitzero"`
	Status           SessionStatus `json:"status"`
	Endpoint         Endpoint      `json:"endpoint"`
	Resources        Resources     `json:"resources"`
	Workspace        string        `json:"workspace,omitempty"`
	MemoryRef        string        `json:"memory_ref,omitempty"`
	Capabilities     []string      `json:"capabilities,omitempty"`
	LeaseExpiry      time.Time     `json:"lease_expiry"`
	HeartbeatAt      time.Time     `json:"last_heartbeat"`
	Version          int64         `json:"version"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
	// Goal is the session's /goal condition, so every terminal showing the
	// session (attach, the agents hub, --resume) sees and can clear it.
	Goal *SessionGoal `json:"goal,omitempty"`
	// SkillHooks are the skills in use whose hooks run, and the once hooks
	// that ran, so that a restart does not end them. A copy of the
	// conversation takes them over.
	SkillHooks []string `json:"skill_hooks,omitempty"`
	// SkillFolders are the folders below the start folder whose skills the
	// conversation has, since it used a file there. A copy takes them over.
	SkillFolders []string `json:"skill_folders,omitempty"`
	// MainAgent is the agent definition the conversation runs as, "" for none.
	MainAgent string `json:"main_agent,omitempty"`
	// Worktree is the worktree the conversation went into and has not left.
	Worktree *SessionWorktree `json:"worktree,omitempty"`
	// PullRequests are the addresses of those the conversation opened or
	// worked on with gh or glab, the latest last. --from-pr finds it by them.
	PullRequests []string `json:"pull_requests,omitempty"`
	// CopyOf is the session this one was copied from, by /fork, /branch or
	// --fork-session.
	CopyOf string `json:"copy_of,omitempty"`
	// Branched is set when the person went on in the copy (/branch,
	// --fork-session). Without it the copy is /fork's: it works beside the
	// original, whose /tasks lists it.
	Branched bool `json:"branched,omitempty"`
	// Restricted is --restricted: every turn of the session is, whoever
	// starts it, and so is a copy.
	Restricted bool `json:"restricted,omitempty"`
	// Opened are the flags of a terminal that opened the conversation and in
	// which nothing was typed since. What else runs there obeys them as well.
	Opened *SessionOpened `json:"opened,omitempty"`
	// Archived hides the session in the list of --resume and from --continue,
	// until a message is sent to it. It is deleted for its age like any other.
	Archived bool `json:"archived,omitempty"`
	// SpawnedBy records the run that started this session with
	// spawn_session. It is lineage only: the session takes nothing else
	// from its spawner (no permissions, settings, budget or lifecycle).
	SpawnedBy *SpawnOrigin `json:"spawned_by,omitempty"`
	// Remote marks a local mirror of a session that runs on another
	// OnlyBash host (PRD-012); its id is "<host>:<remote session id>".
	Remote *RemoteRef `json:"remote,omitempty"`
	// ControlSocket is the session's control-socket address (uds:…), set
	// in API responses by the per-user daemon; never stored.
	ControlSocket string `json:"control_socket,omitempty"`
	// PermissionModeUnsaved says for a person that the mode applies but is not
	// stored yet. Only the answer to a change of it has it.
	PermissionModeUnsaved string `json:"permission_mode_unsaved,omitempty"`

	// EffectiveMode is the mode of the session's turns with the settings
	// counted, for whoever sends to it from another host (response only).
	EffectiveMode PermissionMode `json:"effective_mode,omitempty"`

	// ControlSocketError says why the session has no control socket
	// although the server opens them (response only).
	ControlSocketError string `json:"control_socket_error,omitempty"`
}

// SpawnOrigin is who started a session with spawn_session.
// RemoteRef is what a local mirror knows about a session on another host.
type RemoteRef struct {
	Host      string `json:"host"`
	SessionID string `json:"session_id"`
	// Status is running, idle, needs_input, stopped, failed or unreachable.
	Status        string    `json:"status"`
	LastTaskID    string    `json:"last_task_id,omitempty"`
	LastTaskState TaskState `json:"last_task_state,omitempty"`
	LastBrief     string    `json:"last_brief,omitempty"`
	// LastStarted and LastFinished are the last turn's times, by the clock of
	// the machine that said them; only their difference is compared.
	LastStarted  time.Time `json:"last_started,omitzero"`
	LastFinished time.Time `json:"last_finished,omitzero"`
	ProjectDir   string    `json:"project_dir,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	// Notified lists remote task ids whose completion notice was already
	// delivered, so a reconnect never sends one twice.
	Notified []string `json:"notified,omitempty"`
	// Askers are the sessions here that wrote to it: with the one that started
	// it, those that get its answers and may hear from it. Joined are messages
	// into a running turn, whose answer goes to their writers too.
	Askers    []string     `json:"askers,omitempty"`
	Joined    []JoinedTurn `json:"joined,omitempty"`
	UpdatedAt time.Time    `json:"updated_at"`
	// Via is "fabric" for a session started through the cluster fabric
	// (PRD-014): Host is then a machine id, and updates arrive as response
	// envelopes instead of over the host's API.
	Via string `json:"via,omitempty"`
	// LastOutput is the latest answer a fabric session reported (capped).
	LastOutput string `json:"last_output,omitempty"`
}

// JoinedTurn is a session's message into a running turn on another host.
type JoinedTurn struct {
	TaskID    string `json:"task_id"`
	SessionID string `json:"session_id"`
}

type SpawnOrigin struct {
	SessionID  string    `json:"session_id"`
	TaskID     string    `json:"task_id"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
	Host       string    `json:"host,omitempty"` // the spawner's host, when spawned remotely
	At         time.Time `json:"at"`
	// Notify: the spawner gets a notice when one of this session's turns
	// ends (spawn_session notify, default true).
	Notify bool `json:"notify"`
	// ReadsMessages: Host fetches what this session sends to its sessions.
	ReadsMessages bool `json:"reads_messages,omitempty"`
}

// Goal statuses: the loop works toward it, checks it, or waits for a message.
const (
	GoalActive   = "active"
	GoalChecking = "checking"
	GoalPaused   = "paused"
)

// CodeProviderAway is the error code of a goal check that the provider failed
// in a way that ends by itself.
const CodeProviderAway = "provider_away"

// GoalKept is the Driver of a goal that the server drives itself: that of a
// session in the background, which goes on without a terminal.
const GoalKept = "server"

// SessionGoal is a /goal set on a session. The client named by Driver runs
// its check-and-continue loop, or the server when it is GoalKept; any client
// may read or clear it, and the driver stops once it is cleared or replaced.
type SessionGoal struct {
	_         [0]func()
	Condition string    `json:"condition"`
	Status    string    `json:"status"`
	Driver    string    `json:"driver,omitempty"`
	Turns     int       `json:"turns,omitempty"`
	Tokens    int64     `json:"tokens,omitempty"`
	SetAt     time.Time `json:"set_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsAlive reports whether the session registration is still within its lease.
//
//go:noinline
func (s *Session) IsAlive(now time.Time) bool {
	return s.LeaseExpiry.IsZero() || now.Before(s.LeaseExpiry)
}

// Task is a unit of work submitted to an agent and executed in a session.
type Task struct {
	ID             string            `json:"task_id"`
	AgentID        string            `json:"agent_id"`
	SessionID      string            `json:"session_id,omitempty"`
	ParentTaskID   string            `json:"parent_task_id,omitempty"`
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
	State          TaskState         `json:"state"`
	Input          string            `json:"input"`
	Result         string            `json:"result,omitempty"`
	Error          string            `json:"error,omitempty"`
	Execution      ExecutionConfig   `json:"execution"`
	Artifacts      []string          `json:"artifact_refs,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	AcceptedAt     *time.Time        `json:"accepted_at,omitempty"`
	StartedAt      *time.Time        `json:"started_at,omitempty"`
	FinishedAt     *time.Time        `json:"finished_at,omitempty"`
	// Spent is set when the task ends; nil when it made no model call.
	Spent   *TaskSpending `json:"spent,omitempty"`
	Version int64         `json:"version"`
}

// Event is a recorded task/session event (progress stream and audit trail).
type Event struct {
	ID        string         `json:"event_id"`
	TaskID    string         `json:"task_id,omitempty"`
	SessionID string         `json:"session_id,omitempty"`
	Seq       int64          `json:"seq"`
	Type      string         `json:"type"`
	Data      map[string]any `json:"data,omitempty"`
	At        time.Time      `json:"at"`
}

// EventInterrupted marks, in its data, a task.failed event written for a run
// that a crash cut short: the run itself never got to end.
const EventInterrupted = "interrupted"

// EventPathClosed says that a sandboxed command met a path that
// sandbox.filesystem.ask closes; data has the path.
const EventPathClosed = "sandbox.path_closed"

// EventHostRefused says that a sandboxed command was not let connect to a
// host the person has not allowed; Data["host"].
const EventHostRefused = "sandbox.host_refused"

// InterruptedNext tells the person what a run cut short by a crash left, and
// what to do.
const InterruptedNext = "This turn was interrupted and is not started again by itself; the conversation is kept, so send a message to go on."

// InterruptedText is the error of a task that a crash or a stop cut short:
// why, what to do now, and the log that says more ("" without one).
func InterruptedText(why, log string) string {
	s := why + " " + InterruptedNext
	if log != "" {
		s += " Log: " + log
	}
	return s
}

// EventIsStreamFrame reports whether e is a display frame that can be
// reconstructed from the task result and the transcript, not a record of a
// state change: model.delta and model.restart today. Stream frames are the
// ones retention bounds (PRD-029).
func EventIsStreamFrame(e *Event) bool {
	if e == nil {
		return false
	}
	return e.Type == "model.delta" || e.Type == "model.restart"
}

// Artifact is a reference to a stored file produced or consumed by a task.
type Artifact struct {
	_           [0]func()
	ID          string    `json:"artifact_id"`
	URI         string    `json:"uri"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	Checksum    string    `json:"checksum,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Checkpoint is infrastructure-owned operational state. It is maintained
// independently of the model-editable transcript so that editing a transcript
// cannot destroy essential state.
type Checkpoint struct {
	_                 [0]func()
	ID                string    `json:"checkpoint_id"`
	SessionID         string    `json:"session_id"`
	TaskID            string    `json:"task_id"`
	TranscriptRef     string    `json:"transcript_ref"`
	WorkspaceRef      string    `json:"workspace_ref"`
	ExecutionState    string    `json:"execution_state"`
	LastCompletedStep string    `json:"last_completed_step"`
	Turn              int       `json:"turn"`
	Resources         Resources `json:"resources"`
	CreatedAt         time.Time `json:"created_at"`
}

// Approval is a human authorization request for a sensitive action.
type Approval struct {
	ID          string     `json:"approval_id"`
	TaskID      string     `json:"task_id"`
	SessionID   string     `json:"session_id,omitempty"`
	Action      string     `json:"action"`
	Detail      string     `json:"detail"`
	State       string     `json:"state"` // pending | approved | denied | expired
	RequestedAt time.Time  `json:"requested_at"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
	DecidedBy   string     `json:"decided_by,omitempty"`
	// Kind is "" for an action approval and ApprovalKindQuestion for the
	// ask_user_question tool: the agent asks, the user answers.
	Kind string `json:"kind,omitempty"`
	// Questions are what the agent asked (Kind question).
	Questions []Question `json:"questions,omitempty"`
	// Answers maps each question's text to the user's answer; several
	// choices of a multi-select question are joined with ", ".
	Answers map[string]string `json:"answers,omitempty"`
}

// AutoBlock is an action auto mode blocked, which the person may approve
// (PRD-076).
type AutoBlock struct {
	_    [0]func()
	ID   string `json:"id"`
	Tool string `json:"tool"`
	// Detail is the command, with characters that could hide a part of it
	// written as escapes.
	Detail string    `json:"detail"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
	// Refusal is Reason in parts, as in tool.end, for what auto mode blocked.
	Refusal map[string]any `json:"refusal,omitempty"`
	// Agent is the subagent that wanted it, "" for the conversation's own; Dir
	// is the only folder where an approval holds then.
	Agent string `json:"agent,omitempty"`
	Dir   string `json:"dir,omitempty"`
	// Approvable is false when Detail does not say all the action does.
	Approvable bool `json:"approvable"`
	// Write and Once are for a closed path: only writing is closed, and a
	// yes can only be for the session.
	Write bool `json:"write,omitempty"`
	Once  bool `json:"session_only,omitempty"`
	// Why is the reason that the person or the administrator gave for it.
	Why string `json:"why,omitempty"`
}

// ApprovalKindQuestion marks an approval that asks the user questions.
const ApprovalKindQuestion = "question"

// Question is one multiple-choice question for the user, in the shape of
// Claude Code's AskUserQuestion tool. The user may also answer in their own
// words instead of picking an option.
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect"`
	// Kind is empty for the agent's own questions (ask_user_question);
	// QuestionPermission and QuestionPlan mark the runtime's permission
	// prompt and exit_plan_mode's approval, which clients draw as Claude
	// Code does. QuestionServer marks one of the MCP server From.
	Kind string `json:"kind,omitempty"`
	From string `json:"from,omitempty"`
	// Closed says that only the options are answers.
	Closed bool `json:"closed,omitempty"`
	// Action names what a permission prompt is about when that is more than
	// the tool's usual use: "bash_unsandboxed" (PRD-061).
	Action string `json:"action,omitempty"`
	// ToolUseID is the call that waits for the answer: the tool_call_id of its
	// tool.start event. Only on a call's first question.
	ToolUseID string `json:"tool_use_id,omitempty"`
	// TimeoutSeconds is how long the question waits for an answer; 0: until
	// there is one. POST /v1/approvals/{id}/hold lifts it.
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// URL is what an MCP server wants the person to open. The client that gets
	// the answer AnswerOpenLink opens it, and nothing does before.
	URL string `json:"url,omitempty"`
}

// AnswerOpenLink is the answer that opens Question.URL.
const AnswerOpenLink = "Open the link"

// ActionMCPSignIn is the Question.Action that asks whether to sign in to the
// MCP server From. The client that gets AnswerSignIn signs in, in the person's
// browser, and sends the answer when that has worked.
const (
	ActionMCPSignIn = "mcp_sign_in"
	AnswerSignIn    = "Sign in (opens your browser)"
)

// Question kinds.
const (
	QuestionPermission = "permission"
	QuestionPlan       = "plan"
	QuestionServer     = "mcp_server"
)

// QuestionOption is one choice.
type QuestionOption struct {
	_           [0]func()
	Label       string `json:"label"`
	Description string `json:"description"`
	// Comment says that a permission prompt takes a comment with this answer.
	// A daemon that would drop the comment does not set it.
	Comment bool `json:"comment,omitempty"`
	// Selected says that a question with several answers starts with this one.
	Selected bool `json:"selected,omitempty"`
	// Scope says how far a choice goes: ScopeOnce or ScopeNo. It is empty when
	// the choice holds for longer, or when nobody said; a browser is not
	// offered such a one.
	Scope string `json:"scope,omitempty"`
}

// Values of QuestionOption.Scope.
const (
	ScopeOnce = "once" // allows this one action
	ScopeNo   = "no"   // refuses
)

// CommentAnswer is the key of Approval.Answers with the comment the person
// gave with the answer to a permission prompt.
const CommentAnswer = "comment"

// AwayAnswer is the key of Approval.Answers that says that nobody was there:
// the answers are what was selected until then, and some may be missing.
const AwayAnswer = " away"

// ProgramAnswer is the key of Approval.Answers that says that a program gave
// them, which a command, a hook or an MCP server had started: they are not the
// person's words.
const ProgramAnswer = " program"

// PlanAnswer and PlanClearAnswer are the keys of Approval.Answers with the
// plan as the person changed it before answering, and with "true" when the
// approved plan goes on in a new conversation, which the client starts.
const (
	PlanAnswer      = " plan"
	PlanClearAnswer = " clear"
)

// Approval states.
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
)

// SetBackground puts s in the background, or takes it out.
func (s *Session) SetBackground(on bool) {
	s.KeepsFlags = s.HasFlags() || on
	s.Background = on
}

// HasFlags says whether s goes on with the flags that it was started with.
func (s *Session) HasFlags() bool { return s.Background || s.KeepsFlags }
