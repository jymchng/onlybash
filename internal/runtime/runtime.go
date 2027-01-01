// Package runtime implements the Freehand execution loop: a deliberately
// minimal harness that gives the model a general-purpose Bash tool, an
// editable transcript, a resource meter and a checkpointed workspace, and
// leaves strategy to the model.
package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/snapshot"
	"github.com/jymchng/onlybash/internal/telemetry"
	"github.com/jymchng/onlybash/internal/workflow/saved"
)

// Errors surfaced by the runtime.
var (
	ErrBudgetExceeded = errors.New("budget exceeded")
	ErrCancelled      = errors.New("task cancelled")
	ErrMaxTurns       = errors.New("max turns reached")
	ErrPaused         = errors.New("run paused")
	ErrApprovalDenied = errors.New("approval denied")
	ErrNoModel        = errors.New("no model provider configured")
)

// EventSink receives execution events. Implementations must be fast; the loop
// calls it inline.
type EventSink func(e core.Event)

// CheckpointStore persists operational state independent of the transcript.
type CheckpointStore interface {
	Save(ctx context.Context, c *core.Checkpoint) error
	Latest(ctx context.Context, sessionID string) (*core.Checkpoint, error)
}

// ApprovalGate asks for human authorisation for a sensitive action.
// Returning nil allows the action; returning an error denies it.
type ApprovalGate func(ctx context.Context, task *core.Task, action, detail string) error

// Config defines one Freehand run. It states environment and constraints; it
// never contains a workflow.
type Config struct {
	Session *core.Session
	Agent   *core.Agent
	Task    *core.Task

	// Provider is the model backend for this run.
	Provider model.Provider
	// Executor is the isolation backend for shell commands.
	Executor sandbox.Executor
	// Pricing is used by the meter to compute spend.
	Pricing model.Pricing
	// PricingFor prices each reply by the model that wrote it, so a fallback
	// model costs what it costs. It is asked once per run and model. Nil:
	// Pricing applies to every model.
	PricingFor func(model string) model.Pricing
	// Spent, when set, is told what each reply used and cost. priced is
	// false when its model has no known price.
	Spent func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool)
	// Telemetry counts for the person's own collector; nil while it is off.
	Telemetry *telemetry.Run
	// Ended, when set, is given the last request of a run that ended well,
	// for a question beside the conversation (Aside).
	Ended func(*Ended)
	// SessionBudget limits the whole conversation when the run has no dollar
	// budget of its own. The model is not told of it.
	SessionBudget *SessionBudget
	// Within is the budget of the run that started this one, which this one
	// spends from too (BudgetOf); nil for none.
	Within *BudgetMeter
	// Script is that budget for an agent of a workflow, for which the workflow
	// counts what it spends.
	Script *BudgetMeter
	// Workflows are the saved workflow scripts, NoWorkflows switches them off,
	// and WorkflowsIn is the folder an answer about one is kept for.
	Workflows   []saved.Workflow
	NoWorkflows bool
	// WorkflowSize is how many agents the model should aim for: small, medium,
	// large, or "".
	WorkflowSize string
	WorkflowsIn  string
	// SaveWorkflowsIn are the project's and the person's folder for a script
	// that the person saves; "" for none.
	SaveWorkflowsIn [2]string
	// meter is this run's (set by Run).
	meter *BudgetMeter
	// RepeatNotice lists the counts of identical tool calls in a row at which
	// the result says so (settings repeatCallNotice). Empty: never.
	RepeatNotice []int
	// complete makes a metered model call for this run (set by Run).
	complete CompleteFunc
	// AgentTurns ends a subagent after so many turns with what it has, marked as
	// partial (maxTurns of its definition). 0 is no limit.
	AgentTurns int
	// PreloadSkills are skills whose text goes before the prompt.
	PreloadSkills []string
	// careful asks about everything that may change something, whatever the
	// mode and the rules: the run is about the person's own settings.
	careful bool
	// batch is set in a turn of /batch: no agent starts until the person agreed
	// to the plan, and then it is true.
	batch *atomic.Bool
	said  *Transcript // of this run
	// loaded are the skills that the prompt of this run has in it.
	loaded []carried
	// effort replaces the task's for this run (/code-review high).
	effort string
	// Crashes keeps the stack of a tool that panicked. Optional.
	Crashes *crash.Log
	// DefaultTimeout applies when the model does not request one.
	DefaultTimeout time.Duration

	// TaskAgents lists the built-in agents and those of files for the task tool's
	// description, one per line; empty without any (PRD-066).
	TaskAgents string

	Workspace      string // absolute workspace root
	TranscriptPath string // editable working-memory file (transcript.json)
	// Unsaved keeps the transcript when it cannot be written. Optional:
	// without it the run fails.
	Unsaved *Unsaved
	// Conversations lists the transcripts of this project's latest
	// conversations, for /fewer-permission-prompts. Optional.
	Conversations func(ctx context.Context) []string
	// Past lists the conversations used since then, the newest first, of this
	// project or of all, for /insights and /team-onboarding. Nil: not for this
	// run, which no person started here.
	Past func(ctx context.Context, everywhere bool, since time.Time) ([]Past, error)
	// AutoCompactTokens compacts the transcript (see Compact) before a turn
	// whose context has reached this many tokens; 0 disables it. A request
	// the provider rejects as too long is compacted and retried either way.
	AutoCompactTokens int
	// CompactWarm makes an automatic compaction reuse the turn's request, and
	// so its cached prefix (settings compactMethod "warm", PRD-057).
	CompactWarm bool
	// NoThinking is alwaysThinkingEnabled: false.
	NoThinking bool
	// ThinkingSummary is showThinkingSummaries, for a person who watches.
	ThinkingSummary bool
	// FallbackModels are tried in order when the model is not available.
	FallbackModels []string
	// CompactKeepTokens keeps about this many tokens of the newest messages
	// word for word when compacting; 0 keeps none.
	CompactKeepTokens int
	// MaxOutputTokens caps each reply; 0 uses Options.MaxTokensPerTurn. A
	// model that rejects it is retried at the limit its error names.
	MaxOutputTokens int
	// PromptCache is the caching policy; an empty Key is filled with the
	// session id so every turn of a conversation shares a cache.
	PromptCache model.PromptCache
	Prompt      string // the task input; "/<skill> args" invokes a skill
	// SkillUsed is told each skill that the person or the model uses.
	SkillUsed func(name string)
	// Skills are the agent skills this run may load (see internal/skills).
	Skills []skills.Skill
	// SkillsAgain reads them again, for a SessionStart hook that installed some.
	SkillsAgain func(context.Context) []skills.Skill
	resumesCall bool // the run begins with a call that waited (defer.go)
	// NoPrompt says that Prompt is only a placeholder: a SessionStart hook
	// must supply the first message.
	NoPrompt bool
	// next is the prompt that waits behind a SessionStart hook's message.
	next *nextPrompt
	// SkillsBelow are those of the folders between the start folder and the
	// file at path, which the conversation has from then on; for "" all that it
	// has. SkillsDir is the folder that a skill's paths are relative to.
	SkillsBelow func(ctx context.Context, path string) []skills.Skill
	SkillsDir   string
	// ProjectTrusted says that the person trusts the folder the project's
	// skills came with; without it no command in them runs. NoSkillCommands
	// (settings "disableSkillShellExecution") runs none in any skill.
	ProjectTrusted, NoSkillCommands bool
	// Writing is what the settings language and attribution tell the model.
	Writing string
	// BashOutput is the setting bashOutputMaxChars; 0: the budget of any tool.
	BashOutput int
	// NoAutoInPlan has the person asked about commands in plan mode, not auto
	// mode's judge (the setting useAutoModeDuringPlan).
	NoAutoInPlan bool
	// OnlyReads is set for an agent made to only read, whatever the mode of
	// its conversation.
	OnlyReads bool
	// ConversationPlans says of a subagent whether the conversation it works
	// for is in plan mode, with a person who can be asked.
	ConversationPlans func() bool
	// FileChanges looks at the project's files before a command and returns
	// what to call after it, or nil. Optional. BashEditDiff is the setting
	// bashEditDiffEnabled: nil is only in auto mode and bypass mode.
	FileChanges  func(ctx context.Context, dir string) func(context.Context) *snapshot.Changes
	BashEditDiff *bool
	// MemoryFiles supply durable user and project instructions.
	MemoryFiles []memory.File
	// MemoryImports says what those may import with @path.
	MemoryImports memory.Imports
	// MemoryIndex lists scoped instruction files that are not loaded.
	MemoryIndex memory.Index
	// MemoryExcluded names the instruction files that the settings leave out.
	MemoryExcluded func(path string) bool
	// AutoMemory is the project notes document. Nil disables learned memory.
	AutoMemory *memory.Notes
	// Languages are the language servers for the lsp tool; nil without one.
	Languages *Languages
	// PluginBins are the bin folders of the plugins, for the end of the PATH.
	PluginBins []string
	// ExternalTools are offered beside the built-in tools (MCP servers').
	ExternalTools []ExternalTool
	// HookTools are the ones an mcp_tool hook may call, also where AgentTools
	// keeps them from the agent. HookModel is the model that a prompt hook's
	// name means, or why it cannot be asked.
	HookTools []ExternalTool
	// HookFields are further input fields of hooks; nil without a server.
	HookFields *HookFields
	HookModel  func(ctx context.Context, name string) (id, problem string)
	// MCP are the connected MCP servers, for their resources and prompts.
	// MCPCommands lets the prompt be a server's command: a person typed it.
	MCP         []*mcp.Live
	MCPCommands bool
	// MCPServers are the ones that connected, failed to or wait for an
	// approval: the model hears of those that are not there.
	MCPServers []MCPServer
	// MCPAgain returns ExternalTools and MCP as they are after a server
	// changed one of its lists.
	MCPAgain func(context.Context) MCPNow
	// MCPArrived reports whether a server that was starting has connected or
	// failed since; nil when there is none.
	MCPArrived func() bool
	// FilesSaved, when set, returns once the project's files are saved as they
	// were before the run. Every tool call waits for it (runToolCall), several
	// at once too; the model's reading of the prompt does not.
	FilesSaved func()
	// About, when set, goes out with task.started, and the names of the run's
	// tools in it: what the turn has, for a client that asked (MetaDescribe).
	About map[string]any
	// ModeCeiling, when set, narrows the run's permission mode to at most
	// this one (a workflow phase that must stay read-only runs with plan,
	// PRD-018), unless the person changed the session's mode during the
	// active workflow.
	ModeCeiling core.PermissionMode
	// InheritPermissionMode keeps Execution.PermissionMode as a fallback, not
	// an explicit turn choice that replaces the live session mode.
	InheritPermissionMode bool
	// TurnTools are offered for this run only (a workflow phase's tools,
	// PRD-018); see TurnTool.
	TurnTools []TurnTool
	// Ask, when set, offers the ask_user_question tool: it asks the user
	// and blocks until they answer. Nil for runs nobody is watching.
	Ask AskFunc
	// PermissionAsk asks the person for a permission when Ask is nil: a
	// subagent of an interactive conversation, which has no
	// ask_user_question tool but whose permission prompts must still reach
	// someone (otherwise they would wait in an approval queue).
	PermissionAsk AskFunc
	// Shells, when set, runs bash commands so they can move to the
	// background (run_in_background, or ctrl+b through the API) and offers
	// shell_output and kill_shell. Nil: bash runs and waits.
	Shells *Shells
	// Unread, when set, takes a message that the turn did not read and that no
	// client sends again: it gets a turn of its own. Nil: it stays in the
	// conversation, unanswered.
	Unread func(*UserMessage)
	// ProviderSearch has web_search ask the model provider, where its API can
	// search (setting webSearch).
	ProviderSearch bool
	// Web points web_fetch and web_search at their services (nil: the
	// public ones). NoWeb withholds both (settings "webTools": false).
	// They run in the server, not the sandbox, as Claude Code's do, so the
	// sandbox's network switch does not govern them.
	Web   *WebConfig
	NoWeb bool
	// ReviewChoices is the file with the level and limit typed for
	// /code-review last; "" remembers nothing.
	ReviewChoices string
	// StateDir holds the run's artifact/ and memory/ folders when the
	// workspace is the user's project (empty: inside the workspace).
	StateDir string
	// KeptGoal is the session's /goal when this server drives it (nil: a
	// terminal does, or nobody).
	KeptGoal KeptGoal
	// Remind offers the tool reminder and /loop (nil: neither).
	Remind func(ctx context.Context, r *Reminder) (map[string]any, error)
	// ShipTyped says that a person typed the prompt at a terminal: only that
	// starts /ship and /steward. CheckIn is a check-in of their watch. Watched
	// is a turn that nobody typed while a watch is on, such as after a command
	// in the background: what a watch may not do holds there too.
	ShipTyped, CheckIn, Watched bool
	ship                        *shipTurn
	// Team offers the shared task list (nil: todo_write instead).
	Team *Team
	// Messenger delivers send_message (nil: the tool is not offered).
	Messenger Messenger
	// StopAgent lets kill_shell stop a subagent that the run's conversation
	// started, and returns what it is called.
	StopAgent func(ctx context.Context, ref string) (string, error)
	// StopWaiting stops the subagents and workflows that a print-mode run has
	// waited for long enough, and returns what they are called.
	StopWaiting func(ctx context.Context) []string
	// Spawner starts and follows sessions for spawn_session and
	// session_status (nil: neither tool is offered).
	Spawner SessionSpawner
	// ControlSocket is the session's control socket path, if it has one:
	// stated in the system prompt so the model can give its address.
	ControlSocket string
	// Fork is set for a run that works on with another conversation's copy.
	Fork *Fork
	// Modes holds the sessions' permission modes (shift+tab), shared by
	// all runs so a change applies mid-run. Nil: the task's own mode.
	Modes *Modes
	// Rules are the settings' permission rules (allow/ask/deny).
	Rules *PermissionRules
	// RuleStore keeps a rule the person saves from the prompt. Nil: the
	// prompt does not offer it.
	RuleStore RuleStore
	// SettingsProblem, when set, is asked after each tool call and returns
	// text for the model when a settings file has become unreadable.
	SettingsProblem func() string
	// Hooks are the person's approved command hooks (PRD-058); nil: none.
	Hooks HookRunner
	// SessionStart is how the conversation starts with this run (StartStartup
	// …), for its hooks; empty when it just goes on.
	SessionStart string
	// MovedFrom is the folder of the last turn when /cd left it since.
	MovedFrom string
	// Setup is the trigger of the Setup hooks to run before that (SetupInit,
	// SetupMaintenance), SetupOnly ends the run after both.
	Setup     string
	SetupOnly bool
	// SwitchTexts takes what PostModelSwitch hooks said since the last turn.
	SwitchTexts func(context.Context) []string
	// Worktrees, when set, lets the main agent go on in a worktree.
	Worktrees Worktrees
	// Apart is set for a run in a worktree.
	Apart *Apart
	// OwnTree has the run make a worktree of its own (enter_worktree) before it
	// edits files here, and is what the model is told about it.
	OwnTree string
	// WatchPaths takes the files a SessionStart hook wants FileChanged for.
	WatchPaths func([]string)
	// SetTitle names the session, as a SessionStart or UserPromptSubmit hook may.
	SetTitle func(title string)
	// LinkPR notes a pull request the conversation worked on, by its address.
	LinkPR func(link string)
	// DefaultPermission is the mode when neither the session nor the task
	// names one (settings permissions.defaultMode; empty: auto).
	DefaultPermission core.PermissionMode
	// NoBypass and NoAuto are permissions.disableBypassPermissionsMode and
	// disableAutoMode: such a mode runs as manual instead.
	NoBypass, NoAuto bool
	// BlockReads and BlockWrites are permissions.block…OutsideWorkingDirectories
	// (outside.go), ManagedRulesOnly allowManagedPermissionRulesOnly,
	// HooksLocked strictPluginOnlyCustomization for hooks.
	BlockReads, BlockWrites, ManagedRulesOnly, HooksLocked bool
	// Restricted is --restricted (restricted.go); Task is set then.
	Restricted bool
	// EffortCap is the highest effort a model may run at (maxEffortLevel), ""
	// for no limit; may be nil.
	EffortCap func(model string) string
	// Judge reads calls before auto mode runs them (auto_judge.go).
	Judge *Judge
	// PlanModel is asked in place of Agent.Model while the mode is plan
	// (opusplan), "" for the same model in every mode.
	PlanModel string
	// ContextWindow is the model's in tokens, 0 when the provider did not say.
	ContextWindow int
	// NoPrompts is permissions.denyInsteadOfPrompting: what would ask is
	// refused, and 20 refusals in a row end the turn.
	NoPrompts bool
	// ExtraDirs are absolute folders outside the workspace that the file
	// tools may use (permissions.additionalDirectories).
	ExtraDirs []string
	// NamedFiles are absolute paths the person wrote in this run's prompt.
	// view_image may open these outside the workspace (PRD-073, section 2).
	NamedFiles []string
	// FileMentions are the "@file" mentions the person typed in this run's
	// prompt; the files go with it (mentions.go). MentionsOff only names
	// them. TypedHere lets messages typed during the run bring files too: the
	// people who write them may read this computer's files.
	FileMentions           []string
	MentionsOff, TypedHere bool
	// ShellOutput are the commands the person ran since the last prompt, with
	// their output, which nobody has answered (core.MetaShellOutput). Each is
	// an entry of its own before the prompt.
	ShellOutput []string
	// OutputStyle is the style in force; nil leaves the conversation's alone.
	OutputStyle *core.OutputStyle
	// Reply, when set, is the whole answer: the model is not asked.
	Reply string
	// Images are the pictures pasted into the prompt, kept in StateDir
	// (KeepImage).
	Images []ImageRef
	// Network is whether the settings (sandboxNetwork) allow the run's
	// commands to use the network, whatever the agent's own flag says.
	Network bool
	// NetworkOff is set when somebody turned the network off, and did not
	// only leave it off: auto mode's judge may not lift that.
	NetworkOff bool
	// Sandbox is what confines the run's commands (PRD-061); nil: nothing.
	Sandbox *SandboxInfo

	Execution core.ExecutionConfig

	Events      EventSink
	Checkpoints CheckpointStore
	Approvals   ApprovalGate
	Clock       func() time.Time
}

// Result is the outcome of a run.
type Result struct {
	Output    string
	Usage     model.Usage
	Cost      float64
	Turns     int
	Elapsed   time.Duration
	Cancelled bool
}

// Options configure an Engine. All per-run collaborators arrive in Config.
type Options struct {
	// MaxToolOutputBytes caps a single tool result (default 64 KiB).
	MaxToolOutputBytes int
	// Temperature is passed to the model (default 0.7).
	Temperature float64
	// MaxTokensPerTurn is the completion cap (default 8192).
	MaxTokensPerTurn int
	// FileTools offers the read, write and edit tools to the model. Off:
	// the owner removed them from the toolset (the agent reads, creates and
	// changes files with bash); their code stays, and tests use it.
	FileTools bool
}

// Engine runs Freehand sessions.
type Engine interface {
	Run(ctx context.Context, cfg Config) (*Result, error)
	// Pause requests a pause after the current turn completes.
	Pause()
	// Resume clears a pause.
	Resume()
	// Cancel stops the run at the next safe point.
	Cancel()
}

// Meter tracks tokens, cost, turns and wall time against budgets.
type Meter interface {
	// Add records usage and returns an error if a budget is exceeded.
	Add(u model.Usage, pricing model.Pricing, now time.Time) error
	// ReserveTurn increments the turn counter and checks MaxTurns.
	ReserveTurn() error
	// Snapshot returns the current resource usage.
	Snapshot(now time.Time) core.Resources
	// Remaining reports remaining budget.
	Remaining(now time.Time) (tokens int64, cost float64, runtime time.Duration)
}
