package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/plugins"
)

// Settings files, modelled on Claude Code's settings.json hierarchy. From
// lowest to highest precedence:
//
//	built-in        internal/config/defaults/providers.json (embedded)
//	user            ~/.onlybash/settings.json
//	project         ./.onlybash/settings.json        (shared; commit it)
//	project local   ./.onlybash/settings.local.json  (personal; do not commit)
//	managed         /etc/onlybash/managed-settings.json (Linux),
//	                /Library/Application Support/OnlyBash/managed-settings.json (macOS),
//	                C:\ProgramData\OnlyBash\managed-settings.json (Windows)
//
// Environment variables (ONLYBASH_*) override every file. Keys are camelCase,
// as in Claude Code.
const (
	SettingsFile      = "settings.json"
	LocalSettingsFile = "settings.local.json"
	ManagedFile       = "managed-settings.json"
	// ProjectDir is the per-project settings directory in the working dir.
	ProjectDir = ".onlybash"
)

//go:embed defaults/providers.json
var builtinProviders []byte

// Settings is one settings file, or the merge of all of them.
type Settings struct {
	// Provider names the active provider (a key of Providers or an alias).
	Provider string `json:"provider,omitempty"`
	// Model is the default model for new agents.
	Model string `json:"model,omitempty"`
	// Mode is the TUI's initial autonomy mode (guided|adaptive|autonomous).
	Mode string `json:"mode,omitempty"`
	// Server is an OnlyBash API URL to use instead of the per-user daemon.
	Server string `json:"server,omitempty"`
	// APIToken is the bearer token for Server.
	APIToken string `json:"apiToken,omitempty"`

	// Env sets environment variables for OnlyBash and every command its
	// agents run, like Claude Code's "env" (see env_block.go).
	Env map[string]string `json:"env,omitempty"`

	// Providers defines model providers. Built-ins come from the embedded
	// defaults; any field may be overridden and new providers added.
	Providers map[string]ProviderSettings `json:"providers,omitempty"`

	APIAddr        string `json:"apiAddr,omitempty"`
	DataDir        string `json:"dataDir,omitempty"`
	Executor       string `json:"executor,omitempty"`
	SandboxImage   string `json:"sandboxImage,omitempty"`
	SandboxNetwork *bool  `json:"sandboxNetwork,omitempty"`
	// Sandbox confines the local executor's commands (PRD-060). User and
	// managed scope only: a project cannot loosen or enable it.
	Sandbox *SandboxSettings `json:"sandbox,omitempty"`
	// WebTools offers web_fetch and web_search (default on).
	WebTools *bool `json:"webTools,omitempty"`
	// WebSearch is who answers web_search: "provider" is the model provider's
	// own search, where its API has one.
	WebSearch string `json:"webSearch,omitempty"`
	// LocalModelDetection looks for the model servers on this computer when
	// /model opens (default on). A project may only turn it off.
	LocalModelDetection *bool `json:"localModelDetection,omitempty"`
	// ProjectWorkspace runs agents in the client's folder (default on);
	// off, each session works in its own folder under the data dir.
	ProjectWorkspace *bool `json:"projectWorkspace,omitempty"`
	// SubagentWorktrees gives each subagent its own git worktree of the
	// project (default on, when the project is a git repository).
	SubagentWorktrees *bool `json:"subagentWorktrees,omitempty"`
	// Worktree says how git worktrees are made, as in Claude Code.
	Worktree *WorktreeSettings `json:"worktree,omitempty"`
	// AgentDefinitions offers agents described in Markdown files as
	// subagents (default on, PRD-066). User and managed scope only.
	AgentDefinitions *bool `json:"agentDefinitions,omitempty"`
	// AgentModels maps a model name used in agent files, such as "haiku",
	// to "provider/model" or a model of the parent's provider. User and
	// managed scope only: a project cannot choose where code is sent.
	AgentModels map[string]string `json:"agentModels,omitempty"`
	// SpawnSessions offers spawn_session and session_status (default on).
	SpawnSessions *bool `json:"spawnSessions,omitempty"`
	// DisableSkillShellExecution runs none of the commands in skills
	// (Claude Code's key; default off). Any file can turn it on; a project's
	// cannot turn it off again.
	DisableSkillShellExecution *bool `json:"disableSkillShellExecution,omitempty"`
	// DisableWebUI forbids `onlybash web`, the browser UI. Read from the
	// managed settings and the person's own only.
	DisableWebUI *bool `json:"disableWebUI,omitempty"`
	// WebUINewConversations lets a browser begin conversations in folders
	// that the person has worked in and trusts (default off). Read from the
	// same two files only.
	WebUINewConversations *bool `json:"webUINewConversations,omitempty"`
	// DisableWorkflows switches workflow scripts off (PRD-081).
	DisableWorkflows *bool `json:"disableWorkflows,omitempty"`
	// EnableWorkflows false switches them off too (Claude Code's key for
	// oneself). True undoes no DisableWorkflows.
	EnableWorkflows *bool `json:"enableWorkflows,omitempty"`
	// AlwaysThinkingEnabled false has the model answer without thinking, where
	// it can (ThinkingOff).
	AlwaysThinkingEnabled *bool `json:"alwaysThinkingEnabled,omitempty"`
	// ShowThinkingSummaries asks Anthropic for a summary of what the model
	// thinks, to read with ctrl+o. It costs nothing.
	ShowThinkingSummaries *bool `json:"showThinkingSummaries,omitempty"`
	// NotifySpawner is how a spawned session's finished turn reaches the
	// session that spawned it, when that one is idle: "wake" (default: the
	// daemon starts a turn, as BackgroundWake says), "queue" (it waits for
	// the next prompt) or "turn" (a turn with the notice as its prompt).
	NotifySpawner string `json:"notifySpawner,omitempty"`
	// BackgroundWake lets the daemon start a turn in an idle interactive
	// session when its background work ends (default on), at most
	// BackgroundWakeLimit times in a row (default 10) without a prompt from
	// a person. A project's settings may lower these, not raise them.
	BackgroundWake      *bool `json:"backgroundWake,omitempty"`
	BackgroundWakeLimit *int  `json:"backgroundWakeLimit,omitempty"`
	// DefaultSessionBudgetUSD is what a conversation may cost when neither
	// its turn nor its agent has a budget (0: no limit). A project's
	// settings may lower it, not raise it.
	DefaultSessionBudgetUSD float64 `json:"defaultSessionBudgetUsd,omitempty"`
	// BudgetExceededCommand is run when a budget ends a turn, with the turn
	// as JSON on stdin. User and managed settings only.
	BudgetExceededCommand string `json:"budgetExceededCommand,omitempty"`
	// RemoteHosts names other OnlyBash servers runs may start sessions on
	// (PRD-011). Read from user (and managed) settings only: a project's
	// settings cannot point the person's agent at another server.
	RemoteHosts map[string]RemoteHost `json:"remoteHosts,omitempty"`
	// AcceptRemoteSpawn lets other OnlyBash hosts holding this server's
	// API token start sessions here (POST /v1/remote/spawn; default on).
	AcceptRemoteSpawn *bool `json:"acceptRemoteSpawn,omitempty"`
	// Fabric configures the cluster fabric's inbox consumers (PRD-014).
	// User and managed scope only, like remoteHosts.
	Fabric    *FabricSettings `json:"fabric,omitempty"`
	Transport string          `json:"transport,omitempty"`
	NATSURL   string          `json:"natsUrl,omitempty"`
	DBURL     string          `json:"dbUrl,omitempty"`
	LogLevel  string          `json:"logLevel,omitempty"`
	LogFormat string          `json:"logFormat,omitempty"`
	// DaemonIdleMinutes stops the per-user daemon after this many minutes
	// with no client and no running task (0 = default 60, -1 = never).
	DaemonIdleMinutes int `json:"daemonIdleMinutes,omitempty"`
	// DaemonAutoUpgrade says what a client does on finding the daemon runs
	// another build (PRD-052): "idle" (default) restarts it now when nothing
	// runs, else asks it to switch once idle; "prompt" only says so; "off"
	// says nothing beyond the notice.
	DaemonAutoUpgrade string `json:"daemonAutoUpgrade,omitempty"`
	// AgentRetentionDays is how long an unreferenced auto-created agent is
	// kept before the reaper deletes it (default 7, -1 = never, 0 = as soon
	// as it is unreferenced). Hand-made agents are never reaped.
	AgentRetentionDays *int `json:"agentRetentionDays,omitempty"`
	// CleanupPeriodDays deletes conversations and typed prompts not used for
	// that many days. Unset, unlike in Claude Code, nothing is ever deleted.
	// User and managed scope only.
	CleanupPeriodDays *int `json:"cleanupPeriodDays,omitempty"`
	// GoalFlow configures goal-max runs (PRD-026).
	GoalFlow *GoalFlowSettings `json:"goalFlow,omitempty"`
	// FileSnapshots records the project's files before and after each turn,
	// so /rewind can put them back (default on; PRD-059). Claude Code's
	// fileCheckpointingEnabled is read as this key.
	FileSnapshots *bool `json:"fileSnapshots,omitempty"`
	// AutoCompact summarises a conversation when its context reaches
	// AutoCompactTokens, as Claude Code does (default on). /autocompact
	// toggles it.
	AutoCompact *bool `json:"autoCompact,omitempty"`
	// AutoCompactTokens is the context size that triggers auto-compaction
	// (default 400000).
	AutoCompactTokens int `json:"autoCompactTokens,omitempty"`
	// CompactMethod is how automatic compaction asks for the summary: "text"
	// (default) or "warm", which reuses the provider's cached prompt.
	CompactMethod string `json:"compactMethod,omitempty"`
	// CompactKeepTokens keeps about this many tokens of the newest messages
	// word for word when a conversation is compacted (default 0).
	CompactKeepTokens *int `json:"compactKeepTokens,omitempty"`
	// EffortLevel is the reasoning effort of models with no level of their
	// own in ModelSettings, which /effort writes: low, medium, high, xhigh or a word of the
	// provider's own.
	EffortLevel string `json:"effortLevel,omitempty"`
	// MaxEffortLevel is the highest that is sent; the lowest of all files
	// counts (EffortCap).
	MaxEffortLevel string                  `json:"maxEffortLevel,omitempty"`
	ModelSettings  map[string]ModelSetting `json:"modelSettings,omitempty"`
	// Theme is the TUI's colour theme (/theme): dark, light,
	// dark-daltonized, light-daltonized, dark-contrast, light-contrast,
	// dark-ansi or light-ansi.
	Theme string `json:"theme,omitempty"`
	// StatusLine runs a command whose first output line shows under the
	// TUI's footer, as Claude Code's statusLine does (/statusline).
	StatusLine *StatusLine `json:"statusLine,omitempty"`
	// PreferredNotifChannel is how the TUI tells an absent person that it
	// finished or needs an answer (PRD-072): one of NotifChannels.
	PreferredNotifChannel string `json:"preferredNotifChannel,omitempty"`
	// AxScreenReader starts the TUI as plain lines of text for a screen
	// reader (docs/tui.md, Accessibility). Only the user's and the managed
	// file count, as in Claude Code.
	AxScreenReader *bool `json:"axScreenReader,omitempty"`
	// InterfaceLanguage is the language of the TUI's own texts, unlike Claude
	// Code's language, which is that of the answers: one of
	// InterfaceLanguages (docs/i18n.md). A repository cannot set it.
	InterfaceLanguage string `json:"interfaceLanguage,omitempty"`
	// PrefersReducedMotion keeps the working line still.
	PrefersReducedMotion *bool `json:"prefersReducedMotion,omitempty"`
	// What the TUI shows, with Claude Code's names (docs/tui.md, "Screen").
	SpinnerVerbs *SpinnerVerbs `json:"spinnerVerbs,omitempty"`
	// Spellcheck underlines unknown words of the prompt. The highest file that
	// has it counts as a whole; none of a project does.
	Spellcheck *Spellcheck `json:"spellcheck,omitempty"`
	// Ultracode has the model plan workflows without being asked, and
	// WorkflowKeywordTriggerEnabled lets the word in a prompt ask for one
	// (PRD-081). WorkflowSizeGuideline is how many agents it should aim for:
	// small, medium, large or unrestricted.
	Ultracode                     *bool  `json:"ultracode,omitempty"`
	WorkflowKeywordTriggerEnabled *bool  `json:"workflowKeywordTriggerEnabled,omitempty"`
	WorkflowSizeGuideline         string `json:"workflowSizeGuideline,omitempty"`

	// SpinnerTipsOverride and FooterLinksRegexes: screen_extras.go. The latter
	// and ExternalEditorContext (the last answer above the prompt in the
	// external editor) count in no project file.
	SpinnerTipsOverride   *SpinnerTips `json:"spinnerTipsOverride,omitempty"`
	FooterLinksRegexes    []FooterLink `json:"footerLinksRegexes,omitempty"`
	ExternalEditorContext *bool        `json:"externalEditorContext,omitempty"`
	// IdleCompaction false: a long conversation is not compacted before the
	// provider's one-hour cache of it expires.
	IdleCompaction *bool `json:"idleCompaction,omitempty"`

	SpinnerTipsEnabled         *bool  `json:"spinnerTipsEnabled,omitempty"`
	ShowTurnDuration           *bool  `json:"showTurnDuration,omitempty"`
	TimeFormat                 string `json:"timeFormat,omitempty"`
	TimeZone                   string `json:"timeZone,omitempty"`
	TerminalProgressBarEnabled *bool  `json:"terminalProgressBarEnabled,omitempty"`
	// ShowNotificationPreviews false: a notification names the folder only.
	ShowNotificationPreviews *bool `json:"showNotificationPreviews,omitempty"`
	// TerminalTitleFromRename shows a name that the person gave in the title.
	TerminalTitleFromRename *bool `json:"terminalTitleFromRename,omitempty"`
	EmojiCompletionEnabled  *bool `json:"emojiCompletionEnabled,omitempty"`
	// RespondToBashCommands false: the output of a "!" command only joins the
	// conversation, and the model reads it with the next prompt.
	RespondToBashCommands *bool `json:"respondToBashCommands,omitempty"`
	// DefaultShell runs the "!" commands: bash or powershell. Not from a
	// repository: it changes what a typed line means.
	DefaultShell string `json:"defaultShell,omitempty"`
	// BashEditDiffEnabled shows which files a command changed, in every mode;
	// nil is only in auto mode and bypass mode (BashEditDiff).
	BashEditDiffEnabled *bool `json:"bashEditDiffEnabled,omitempty"`
	// PromptSuggestionEnabled suggests a next prompt after an answer, and
	// AwaySummaryEnabled recaps for a person who was away (aside.go).
	PromptSuggestionEnabled *bool `json:"promptSuggestionEnabled,omitempty"`
	AwaySummaryEnabled      *bool `json:"awaySummaryEnabled,omitempty"`
	// UseAutoModeDuringPlan false asks about the commands in plan mode that
	// auto mode's judge looks at otherwise (AutoModeDuringPlan).
	UseAutoModeDuringPlan *bool `json:"useAutoModeDuringPlan,omitempty"`
	// AutoContinueAtUsageLimit goes on with a turn when the rate limit that
	// stopped it ends (on by default).
	AutoContinueAtUsageLimit *bool `json:"autoContinueAtUsageLimit,omitempty"`
	// SyntaxHighlightingDisabled draws code in answers and in /diff without
	// the colours of its language.
	SyntaxHighlightingDisabled *bool `json:"syntaxHighlightingDisabled,omitempty"`
	// ViewMode is what a conversation starts in: default, verbose or focus. It
	// goes before Verbose, which unfolds the tool calls, and the last /focus.
	ViewMode string `json:"viewMode,omitempty"`
	Verbose  *bool  `json:"verbose,omitempty"`
	// AutoScrollEnabled false leaves the view where it is while output arrives.
	AutoScrollEnabled *bool `json:"autoScrollEnabled,omitempty"`
	// WheelScrollAccelerationEnabled has a wheel that is turned fast go
	// further with each notch; nil is on, where the terminal does not do it.
	WheelScrollAccelerationEnabled *bool `json:"wheelScrollAccelerationEnabled,omitempty"`
	// MaxProseWidth is where the text of answers wraps in a wider window.
	MaxProseWidth ProseWidth `json:"maxProseWidth,omitempty"`
	// AskUserQuestionTimeout is how long the model's questions wait without a
	// sign of the person: 60s, 5m, 10m or never (default). Not from a project.
	AskUserQuestionTimeout string `json:"askUserQuestionTimeout,omitempty"`
	// EditorMode is how keys work in the TUI's prompt, as in Claude Code:
	// normal (default) or vim (/config, PRD-079).
	EditorMode string `json:"editorMode,omitempty"`
	// ShowClearContextOnPlanAccept offers to carry an approved plan out in a
	// new conversation that starts with nothing but the plan.
	ShowClearContextOnPlanAccept *bool `json:"showClearContextOnPlanAccept,omitempty"`
	// VimInsertModeRemaps are two-key sequences that leave vim's INSERT
	// mode, such as {"jj": "<Esc>"}. A project file cannot set them.
	VimInsertModeRemaps map[string]string `json:"vimInsertModeRemaps,omitempty"`
	// Agent is the agent definition that conversations run as.
	Agent string `json:"agent,omitempty"`
	// OutputStyle names the style of the model's answers (output_styles.go).
	OutputStyle string `json:"outputStyle,omitempty"`
	// Language is the language the model answers in, whatever its name.
	Language string `json:"language,omitempty"`
	// Attribution is what the model adds to commits and pull requests, and
	// IncludeCoAuthoredBy Claude Code's older switch for it.
	Attribution         *Attribution `json:"attribution,omitempty"`
	IncludeCoAuthoredBy *bool        `json:"includeCoAuthoredBy,omitempty"`
	// ClaudeMdExcludes are globs of instruction files to leave out, and
	// ClaudeMd is the administrator's own text (managed settings only).
	ClaudeMdExcludes []string `json:"claudeMdExcludes,omitempty"`
	ClaudeMd         string   `json:"claudeMd,omitempty"`
	// CompanyAnnouncements are shown when the TUI starts, one at a time.
	CompanyAnnouncements []string `json:"companyAnnouncements,omitempty"`
	// CopyFullResponse has /copy take the whole answer without a question.
	CopyFullResponse *bool `json:"copyFullResponse,omitempty"`
	// CopyOnSelect false: what the mouse marks is copied by ctrl+c only.
	CopyOnSelect *bool `json:"copyOnSelect,omitempty"`
	// RespectGitignore false lists ignored files after @, too.
	RespectGitignore *bool `json:"respectGitignore,omitempty"`
	// FileSuggestion is a command that lists the files after @ instead.
	FileSuggestion *StatusLine `json:"fileSuggestion,omitempty"`
	// BashOutputMaxChars is how much of a command's output the model reads.
	BashOutputMaxChars int `json:"bashOutputMaxChars,omitempty"`
	// AutoMode are the rules of auto mode's judge, in plain words. No file in
	// a project counts.
	AutoMode *core.AutoModeRules `json:"autoMode,omitempty"`
	// AutoMemoryEnabled controls loading and saving learned project notes.
	AutoMemoryEnabled *bool `json:"autoMemoryEnabled,omitempty"`
	// AutoMemoryDirectory is the parent for per-project memory directories.
	AutoMemoryDirectory string `json:"autoMemoryDirectory,omitempty"`
	// InstructionIndex lists scoped instruction files that are not loaded
	// (nested AGENTS.md, rules folders) in the prompt (default on).
	InstructionIndex *bool `json:"instructionIndex,omitempty"`
	// MaxOutputTokens caps each model reply (default 128000), like Claude
	// Code's CLAUDE_CODE_MAX_OUTPUT_TOKENS. A model with a lower limit is
	// retried at its own limit.
	MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	// PromptCaching sends prompt-caching hints to providers (default on).
	PromptCaching *bool `json:"promptCaching,omitempty"`
	// PromptCacheTTL is the cache lifetime where a provider lets the caller
	// choose: "5m" (default), "1h" (writes cost more, reads last longer) or
	// "24h" (OpenAI/Responses extended retention; Anthropic gets its 1h max).
	PromptCacheTTL string `json:"promptCacheTTL,omitempty"`

	// MCPServers configures Model Context Protocol servers, in Claude
	// Code's format (see internal/mcp). In the user file and a project's
	// settings.local.json they start without asking; in a project's shared
	// settings.json they are project servers and need approval, like
	// .mcp.json's.
	MCPServers map[string]mcp.ServerConfig `json:"mcpServers,omitempty"`
	// EnableAllProjectMcpServers approves every project (.mcp.json) server;
	// EnabledMcpjsonServers / DisabledMcpjsonServers approve or refuse them
	// by name. Honoured only outside a project's shared settings.json, so a
	// repository cannot approve its own servers.
	EnableAllProjectMcpServers *bool    `json:"enableAllProjectMcpServers,omitempty"`
	EnabledMcpjsonServers      []string `json:"enabledMcpjsonServers,omitempty"`
	DisabledMcpjsonServers     []string `json:"disabledMcpjsonServers,omitempty"`
	// DisabledMcpServers switches off any other server by name, such as a
	// plugin's (/mcp disable writes the project's settings.local.json).
	DisabledMcpServers []string `json:"disabledMcpServers,omitempty"`
	// AllowedMcpServers, when set, are the only servers that may start;
	// DeniedMcpServers may not. AllowManagedMcpServersOnly makes the managed
	// file's list of allowed ones the only one (mcp_policy.go).
	AllowedMcpServers          *[]mcp.Rule `json:"allowedMcpServers,omitempty"`
	DeniedMcpServers           []mcp.Rule  `json:"deniedMcpServers,omitempty"`
	AllowManagedMcpServersOnly bool        `json:"allowManagedMcpServersOnly,omitempty"`

	// SkillOverrides changes how skills reach the model, by name, as Claude
	// Code's: "name-only", "user-invocable-only" or "off" (the /skills
	// panel writes the project's settings.local.json).
	SkillOverrides map[string]string `json:"skillOverrides,omitempty"`

	// EnabledPlugins switches installed plugins on and off by id
	// ("name@marketplace"), as Claude Code's setting. It never installs or
	// approves one: see plugins.go.
	EnabledPlugins PluginStates `json:"enabledPlugins,omitempty"`
	// PluginConfigs are the option values of plugins by id. Only the user's
	// and the managed settings count (plugin_options.go).
	PluginConfigs map[string]PluginConfig `json:"pluginConfigs,omitempty"`
	// ExtraKnownMarketplaces suggests plugin marketplaces (Claude Code's
	// shape). Nothing is added or fetched because of it.
	ExtraKnownMarketplaces KnownMarketplaces `json:"extraKnownMarketplaces,omitempty"`
	// StrictKnownMarketplaces, when set, is from where plugins may be
	// fetched; BlockedMarketplaces from where not. Managed settings only.
	StrictKnownMarketplaces *[]plugins.SourceRule `json:"strictKnownMarketplaces,omitempty"`
	BlockedMarketplaces     []plugins.SourceRule  `json:"blockedMarketplaces,omitempty"`

	// ModelPricing prices models for spend accounting and budgets, USD per
	// million tokens, keyed by model id (Claude Code's "modelPricing").
	// Prices a provider publishes in its /models list are used when a
	// model has none here; with neither, spend is not counted.
	ModelPricing map[string]PriceSettings `json:"modelPricing,omitempty"`

	// RepeatCallNotice lists the counts of identical tool calls in a row at
	// which the result says so, e.g. [3, 5, 8] (default: never).
	RepeatCallNotice []int `json:"repeatCallNotice,omitempty"`

	// APIKeyHelper is a shell command whose stdout is the active
	// provider's key (Claude Code's top-level "apiKeyHelper"); a
	// provider's own apiKeyHelper wins.
	APIKeyHelper string `json:"apiKeyHelper,omitempty"`
	// CustomHeadersHelper is a command that prints headers for the active
	// provider's requests (headers_helper.go). Not from a project's files.
	CustomHeadersHelper string `json:"customHeadersHelper,omitempty"`
	// AWSAuthRefresh is a command that signs in to AWS again when Bedrock
	// refuses the credentials, AWSCredentialExport one that prints
	// credentials, both as in Claude Code.
	AWSAuthRefresh      string `json:"awsAuthRefresh,omitempty"`
	AWSCredentialExport string `json:"awsCredentialExport,omitempty"`
	// GCPAuthRefresh is the same for Google Cloud.
	GCPAuthRefresh string `json:"gcpAuthRefresh,omitempty"`
	// Permissions is Claude Code's "permissions" block: allow/ask/deny
	// rules and the default permission mode.
	Permissions *PermissionSettings `json:"permissions,omitempty"`
	// AvailableModels limits the models /model offers and agents may use
	// (Claude Code's "availableModels"); empty allows all.
	AvailableModels []string `json:"availableModels,omitempty"`
	// DeniedModels are models nobody may use, also when AvailableModels has
	// them. Managed settings only.
	DeniedModels []string `json:"deniedModels,omitempty"`
	// RequiredMinimumVersion is the oldest OnlyBash that may start a
	// conversation. Managed settings only.
	RequiredMinimumVersion string `json:"requiredMinimumVersion,omitempty"`
	// AutoUpdatesChannel is latest (default) or stable, for `onlybash update`;
	// MinimumVersion is the oldest version it installs. Not from a repository.
	AutoUpdatesChannel string `json:"autoUpdatesChannel,omitempty"`
	MinimumVersion     string `json:"minimumVersion,omitempty"`
	// AllowManagedPermissionRulesOnly leaves out the permission rules of
	// every other file, and what lets a tool run. Managed settings only.
	AllowManagedPermissionRulesOnly bool `json:"allowManagedPermissionRulesOnly,omitempty"`
	// StrictPluginOnlyCustomization is true or a list of skills, agents, hooks
	// and mcp: see PluginOnly. Managed settings only.
	StrictPluginOnlyCustomization json.RawMessage `json:"strictPluginOnlyCustomization,omitempty"`
	// ChannelsEnabled false turns --channels off, AllowedChannelPlugins are the
	// only ones it may name: see ChannelRefused. Managed settings only.
	ChannelsEnabled       *bool            `json:"channelsEnabled,omitempty"`
	AllowedChannelPlugins *[]ChannelPlugin `json:"allowedChannelPlugins,omitempty"`
	// DisableBundledSkills turns the skills that come with OnlyBash off.
	DisableBundledSkills bool `json:"disableBundledSkills,omitempty"`
	// FallbackModel lists models of the same provider to go on with, in
	// order, when the model is not available (Claude Code's key).
	FallbackModel []string `json:"fallbackModel,omitempty"`

	// Hooks and the other five below are kept as written, per file and
	// never merged, so a malformed value cannot stop the file from loading:
	// internal/hooks reads them (HookSettings) and reports each problem
	// (PRD-058). EnableHooks is OnlyBash's own and counts in the managed
	// file only.
	Hooks                  json.RawMessage `json:"hooks,omitempty"`
	DisableAllHooks        json.RawMessage `json:"disableAllHooks,omitempty"`
	AllowManagedHooksOnly  json.RawMessage `json:"allowManagedHooksOnly,omitempty"`
	EnableHooks            json.RawMessage `json:"enableHooks,omitempty"`
	AllowedHTTPHookURLs    json.RawMessage `json:"allowedHttpHookUrls,omitempty"`
	HTTPHookAllowedEnvVars json.RawMessage `json:"httpHookAllowedEnvVars,omitempty"`

	// Comment is ignored; it lets a file document itself.
	Comment Comment `json:"$comment,omitempty"`
	// Schema is ignored; editors use it for completion.
	Schema string `json:"$schema,omitempty"`

	// Ignored lists the Claude Code keys this file had that OnlyBash does
	// not use (not written back).
	Ignored []string `json:"-"`
	// limits are the restrictions among them, and the managed ones that do
	// not count in this file (Limits).
	limits []string
	// repairs are the values of the managed file that count as another.
	repairs []repair
	// Dropped names what committed project files set and may not (see
	// committed.go).
	Dropped []Dropped     `json:"-"`
	efforts []effortLayer // what each file says about effort, lowest first
	// unknown are the keys of this one file that nothing here knows.
	unknown []unknownKey
	// committed marks one file's settings as narrowed; why says why a file
	// that is not obviously the repository's counts as one.
	committed bool
	why       string

	envFrom map[string]envSource // where the values of Env are from (loadSettings)
}

// PermissionSettings is Claude Code's "permissions" object.
type PermissionSettings struct {
	// Comment is ignored; it documents the block.
	Comment Comment `json:"$comment,omitempty"`
	// Allow, Ask and Deny are rules such as "Bash(npm run *)",
	// "Read(./.env)", "Edit(src/**)", "WebFetch(domain:example.com)",
	// "mcp__server__tool" or a bare tool name. Deny wins, then ask, then
	// allow. Arrays merge across settings files.
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
	// AdditionalDirectories are extra folders file tools may use.
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	// DefaultMode is the permission mode new sessions start in: auto,
	// manual (Claude Code's "default" too), acceptEdits, plan, dontAsk or
	// bypassPermissions.
	DefaultMode string `json:"defaultMode,omitempty"`
	// DisableBypassPermissionsMode "disable" forbids bypassPermissions.
	DisableBypassPermissionsMode string `json:"disableBypassPermissionsMode,omitempty"`
	// DisableAutoMode "disable" forbids auto mode.
	DisableAutoMode string `json:"disableAutoMode,omitempty"`
	// DenyInsteadOfPrompting refuses a call that would wait for the
	// person's answer. It counts in user and managed settings only.
	DenyInsteadOfPrompting bool `json:"denyInsteadOfPrompting,omitempty"`
	// ManagedRulesOnly is the managed allowManagedPermissionRulesOnly.
	ManagedRulesOnly bool `json:"-"`
	// AutoMode is Settings.AutoMode, of the person's and managed settings.
	AutoMode core.AutoModeRules `json:"-"`

	// BlockReads and BlockWrites keep the agent in the working folders; true in
	// any file counts.
	BlockReads  bool `json:"blockReadsOutsideWorkingDirectories,omitempty"`
	BlockWrites bool `json:"blockWritesOutsideWorkingDirectories,omitempty"`
}

// ProviderSettings defines or overrides one provider.
type ProviderSettings struct {
	Title string `json:"title,omitempty"`
	// API is the wire protocol: "openai" (Chat Completions, also every
	// OpenAI-compatible server), "responses" (OpenAI's Responses API),
	// "anthropic" (Messages) or "codex" (ChatGPT subscription).
	API string `json:"api,omitempty"`
	// BaseURL is the API root. OpenAI-style roots include the version
	// ("https://host/v1"); Anthropic-style roots do not.
	BaseURL string `json:"baseUrl,omitempty"`
	// APIVersion is Azure's dated api-version, for the older API.
	APIVersion string `json:"apiVersion,omitempty"`
	// Auth is "apiKey" (default), "optional", "none", "chatgpt-oauth",
	// "aws-sigv4" (Amazon Bedrock) "google-oauth" (Google Cloud) or
	// "azure".
	Auth string `json:"auth,omitempty"`
	// APIKey is the key itself (prefer apiKeyEnv, apiKeyHelper or
	// `onlybash auth login`).
	APIKey string `json:"apiKey,omitempty"`
	// APIKeyEnv lists environment variables that may hold the key.
	APIKeyEnv StringList `json:"apiKeyEnv,omitempty"`
	// APIKeyHelper is a shell command whose stdout is the key, as in
	// Claude Code's apiKeyHelper.
	APIKeyHelper string `json:"apiKeyHelper,omitempty"`
	// AuthHeader sends the key raw in this header instead of the API's
	// default ("Authorization: Bearer" or "x-api-key").
	AuthHeader string            `json:"authHeader,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	// PromptCache is how the provider is told what to cache: "auto"
	// (default: by API and host), "cache_control" (Anthropic-style
	// breakpoints), "key" (prompt_cache_key) or "off".
	PromptCache string `json:"promptCache,omitempty"`
	// Reasoning is how the model's reasoning is kept and sent back.
	Reasoning *ReasoningSettings `json:"reasoning,omitempty"`
	// Model is the provider's default model.
	Model string `json:"model,omitempty"`
	// Models is the list /model offers when discovery is off or fails.
	Models []string `json:"models,omitempty"`
	// DiscoverModels fetches the list from {baseUrl}/models.
	DiscoverModels *bool `json:"discoverModels,omitempty"`
	// ModelPricing prices this provider's models (see Settings.ModelPricing);
	// it wins over the top-level table.
	ModelPricing map[string]PriceSettings `json:"modelPricing,omitempty"`
	// Aliases are other names that select this provider.
	Aliases []string `json:"aliases,omitempty"`
	// Local marks servers that run on this machine.
	Local bool `json:"local,omitempty"`
	// Start is the command that starts a local server. OnlyBash looks for a
	// server that has one by itself (LooksFor) and shows it when none runs.
	Start string `json:"start,omitempty"`
	// Hidden keeps the provider out of listings (it can still be selected).
	Hidden bool `json:"hidden,omitempty"`
	// Disabled removes a provider, e.g. a built-in an organisation forbids.
	Disabled bool `json:"disabled,omitempty"`
	// Comment is ignored; it documents the entry.
	Comment Comment `json:"$comment,omitempty"`
}

// ReasoningSettings is a provider's "reasoning" block (PRD-055). Layers
// merge it field by field; a field that is set replaces the lower one whole,
// so "efforts": [] and "off": {} clear theirs.
type ReasoningSettings struct {
	// Replay is what the provider needs back: "none" (default),
	// "reasoning_content" (api openai) or "thinking" (api anthropic).
	Replay string `json:"replay,omitempty"`
	// Efforts are the effort levels the provider takes unchanged.
	Efforts []string `json:"efforts,omitempty"`
	// Off holds the request fields that turn thinking off for one request,
	// used when an earlier reply has no reasoning to send back.
	Off map[string]any `json:"off,omitempty"`
}

// apiAt is the provider's API at another address. A gateway in front of a
// provider with the Responses API is asked for Chat Completions, which every
// one has, unless "api" says otherwise.
func (p ProviderSettings) apiAt(address string) string {
	if p.API == string(model.WireResponses) && !model.SameService(p.BaseURL, address) {
		return string(model.WireOpenAI)
	}
	return p.API
}

// LooksFor reports whether /model finds this server by looking, without a key:
// one on this computer that the person has not set up with a key or headers.
func (p ProviderSettings) LooksFor() bool {
	return p.Local && p.Start != "" && p.API == "openai" && p.Discover() &&
		p.APIKey == "" && p.APIKeyHelper == "" && len(p.Headers) == 0 && model.OnThisComputer(p.BaseURL)
}

// Discover reports whether the model list should be fetched live.
func (p ProviderSettings) Discover() bool { return p.DiscoverModels != nil && *p.DiscoverModels }

// KeyRequired reports whether the provider needs an API key.
//
//go:noinline
func (p ProviderSettings) KeyRequired() bool {
	switch strings.ToLower(p.Auth) {
	case "none", "optional", "chatgpt-oauth", AuthAWS, AuthGoogle, AuthAzure:
		return false
	}
	return p.API != "fake"
}

// StringList accepts a JSON string or an array of strings.
type StringList []string

// UnmarshalJSON implements json.Unmarshaler.
func (l *StringList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*l = StringList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return errors.New("want a string or an array of strings")
	}
	*l = many
	return nil
}

// Home is OnlyBash's per-user directory: $ONLYBASH_HOME, else
// $ONLYBASH_CONFIG_DIR (Claude Code's CLAUDE_CONFIG_DIR), else ~/.onlybash.
func Home() string {
	for _, k := range []string{"ONLYBASH_HOME", "ONLYBASH_CONFIG_DIR"} {
		if h := os.Getenv(k); h != "" {
			return h
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".onlybash")
	}
	return ".onlybash"
}

// PastedImagesDir is where a terminal leaves the pictures of a prompt for the
// daemon to take.
func PastedImagesDir() string { return filepath.Join(Home(), "pasted") }

// SentImagesDir is where the server puts those that a terminal on another
// computer has sent to it.
func SentImagesDir() string { return filepath.Join(PastedImagesDir(), "sent") }

// ReceivedDir has the files that terminals on other computers sent for a
// prompt to a conversation here, each in a folder of its own.
func ReceivedDir() string { return filepath.Join(Home(), "received") }

// SweepPastedImages deletes the pictures nobody took within a day: those of a
// cancelled prompt or of a crash.
func SweepPastedImages() {
	for _, dir := range []string{SentImagesDir(), PastedImagesDir()} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

// SettingsPath is the user settings file, the one `onlybash config set`
// writes.
func SettingsPath() string { return filepath.Join(Home(), SettingsFile) }

// ManagedSettingsPath is the administrator's settings file, which wins over
// every other file. ONLYBASH_MANAGED_SETTINGS overrides the location.
//
//go:noinline
func ManagedSettingsPath() string {
	if p := os.Getenv("ONLYBASH_MANAGED_SETTINGS"); p != "" {
		return p
	}
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/OnlyBash/" + ManagedFile
	case "windows":
		return `C:\ProgramData\OnlyBash\` + ManagedFile
	default:
		return "/etc/onlybash/" + ManagedFile
	}
}

// SettingsPaths lists the settings files in precedence order, lowest first.
func SettingsPaths() []string {
	paths := []string{SettingsPath()}
	if wd, err := os.Getwd(); err == nil {
		dir := filepath.Join(wd, ProjectDir)
		for _, f := range []string{SettingsFile, LocalSettingsFile} {
			p := filepath.Join(dir, f)
			if !samePath(p, paths[0]) {
				paths = append(paths, p)
			}
		}
	}
	return append(paths, ManagedSettingsPath())
}

func samePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 == nil && err2 == nil && aa == bb {
		return true
	}
	// The same file reached through a link, such as a linked home folder.
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// FabricSettings is settings "fabric" (PRD-014).
type FabricSettings struct {
	// AcceptSpawn lets other machines in the cluster start sessions here
	// with task.delegation.request envelopes (default off).
	AcceptSpawn *bool `json:"acceptSpawn,omitempty"`
}

// FabricAcceptSpawnEnabled reports settings fabric.acceptSpawn (default
// false; ONLYBASH_FABRIC_ACCEPT_SPAWN=1 turns it on for a server started
// without a settings file, as in docker compose).
func FabricAcceptSpawnEnabled() bool {
	if v := envvar.Get("ONLYBASH_FABRIC_ACCEPT_SPAWN"); v != "" {
		return envvar.Truthy("ONLYBASH_FABRIC_ACCEPT_SPAWN")
	}
	st, err := LoadSettings()
	return err == nil && st.Fabric != nil && st.Fabric.AcceptSpawn != nil && *st.Fabric.AcceptSpawn
}

// decodedBuiltins is the embedded defaults layer, decoded once: one command
// loads the settings several times. It is shared, so never change it.
var decodedBuiltins = sync.OnceValue(func() *Settings {
	var s Settings
	if err := decodeSettings(builtinProviders, &s); err != nil {
		panic("config: embedded providers.json: " + err.Error())
	}
	return &s
})

// BuiltinSettings is the embedded defaults layer; the caller owns the copy.
func BuiltinSettings() *Settings {
	s := *decodedBuiltins()
	s.Comment = slices.Clone(s.Comment)
	s.Providers = maps.Clone(s.Providers)
	for name, p := range s.Providers {
		p.Comment = slices.Clone(p.Comment)
		p.APIKeyEnv = slices.Clone(p.APIKeyEnv)
		p.Aliases = slices.Clone(p.Aliases)
		if p.DiscoverModels != nil {
			p.DiscoverModels = new(*p.DiscoverModels)
		}
		if p.Reasoning != nil {
			r := *p.Reasoning
			r.Efforts = slices.Clone(r.Efforts)
			r.Off = cloneJSON(r.Off)
			p.Reasoning = &r
		}
		s.Providers[name] = p
	}
	return &s
}

// cloneJSON copies a decoded JSON object and the objects in it.
func cloneJSON(m map[string]any) map[string]any {
	m = maps.Clone(m)
	for k, v := range m {
		if o, ok := v.(map[string]any); ok {
			m[k] = cloneJSON(o)
		}
	}
	return m
}

const noScreenReader = "project settings can't turn screen reader mode on or off"

// LoadSettings merges the built-in layer and every settings file. Missing
// files are skipped; a malformed one is an error naming it. flag is the
// --settings layer of a task, else this process's own.
//
//go:noinline
func LoadSettings(flag ...*Settings) (*Settings, error) { return loadSettings(readLayer, flag...) }

func loadSettings(read func(path string) (*Settings, error), flag ...*Settings) (*Settings, error) {
	merged := BuiltinSettings()
	confined := sandboxRequested(flag...)
	// own is the person's choice of model, chosen what is in effect and which
	// committed file, if any, it came from.
	type choice struct{ provider, model, providerFile, providerWhy, modelFile, modelWhy string }
	var own, chosen choice
	for _, p := range withFlag(SettingsPaths(), flag) {
		s, err := readLayerOr(p, flag, read)
		if err != nil {
			return nil, err
		}
		if s.committed {
			s.drop(p, s.why, s.narrowTo(merged)...)
			if s.Provider != "" {
				chosen.provider, chosen.providerFile, chosen.providerWhy = s.Provider, p, s.why
			}
			if s.Model != "" {
				chosen.model, chosen.modelFile, chosen.modelWhy = s.Model, p, s.why
			}
		} else {
			if s.Provider != "" {
				own.provider, chosen.provider, chosen.providerFile = s.Provider, s.Provider, ""
			}
			if s.Model != "" {
				own.model, chosen.model, chosen.modelFile = s.Model, s.Model, ""
			}
		}
		if p != SettingsPath() && p != ManagedSettingsPath() && p != FlagPath {
			s.RemoteHosts = nil // user scope only (PRD-011)
			s.Fabric = nil      // user scope only (PRD-014)
			s.lowerWakeOnly(merged)
			if b := s.DefaultSessionBudgetUSD; b != 0 && lowerBudget(merged.DefaultSessionBudgetUSD, b) != b {
				s.DefaultSessionBudgetUSD = 0
				s.drop(p, "a file in the project can only lower it", "defaultSessionBudgetUsd")
			}
			if s.BudgetExceededCommand != "" {
				s.BudgetExceededCommand = ""
				s.drop(p, "only your own settings can start a command", "budgetExceededCommand")
			}
			s.drop(p, "a file in the project cannot turn on what is turned off", s.narrowSwitches(merged)...)
			s.AgentDefinitions, s.AgentModels = nil, nil
			s.VimInsertModeRemaps = nil // a repository cannot remap keys
			if s.CustomHeadersHelper != "" {
				s.CustomHeadersHelper = ""
				s.drop(p, "only your own settings can start a command", "customHeadersHelper")
			}
			if s.CleanupPeriodDays != nil {
				s.CleanupPeriodDays = nil
				s.drop(p, "it deletes conversations of every folder", "cleanupPeriodDays")
			}
			if s.AutoMode != nil {
				s.AutoMode = nil
				s.drop(p, "put it into your own settings: a file in the project cannot change what auto mode allows", "autoMode")
			}
			s.onlyOwnScreen(p)
			if s.AxScreenReader != nil {
				s.AxScreenReader = nil
				s.drop(p, noScreenReader, "axScreenReader")
			}
			s.dropSandboxKeys(confined)
			for k := range s.Env { // Windows does not tell the case apart
				if strings.EqualFold(k, envvar.FileMentions) { // as in Claude Code
					delete(s.Env, k)
					s.drop(p, "only your own settings can turn off @file mentions", "env."+k)
				}
				if strings.EqualFold(k, envvar.AutoModeModel) || strings.EqualFold(k, "CLAUDE_CODE_AUTO_MODE_MODEL") {
					delete(s.Env, k)
					s.drop(p, "only your own settings choose the model that checks calls in auto mode", "env."+k)
				}
				if envvar.Telemetry(k) {
					delete(s.Env, k)
					s.drop(p, onlyOwnTelemetry, "env."+k)
				}
				if strings.EqualFold(k, envvar.TitleModel) {
					delete(s.Env, k)
					s.drop(p, "only your own settings choose the model that makes titles", "env."+k)
				}
				if strings.EqualFold(k, envvar.ScreenReader) || strings.EqualFold(k, envvar.ScreenReaderCC) {
					delete(s.Env, k)
					s.drop(p, noScreenReader, "env."+k)
				}
			}
		}
		if s.DefaultSessionBudgetUSD < 0 {
			return nil, errs.Errorf("settings %s: defaultSessionBudgetUsd must not be negative", p)
		}
		// Not of FlagPath: that sandbox is shared, and may be the merged one.
		if s.Sandbox != nil && p == SettingsPath() {
			s.Sandbox.Network.AllowManagedDomainsOnly = false // the managed file's alone
		}
		own := merged.Sandbox
		merged.noteEnv(p, s)
		merged.merge(s)
		if p == ManagedSettingsPath() {
			merged.DeniedModels = s.DeniedModels // no other file counts
		}
		if p == FlagPath && s.Sandbox != nil {
			merged.Sandbox = own.tightened(s.Sandbox)
		}
		merged.addEffort(p, s)
		merged.Dropped = append(merged.Dropped, s.Dropped...)
	}
	if c, err := SandboxChoice("."); err != nil || c != "" { // an error stops every run, which says so
		if on, err := sandboxSetting(1, []string{"."}, flag...); err == nil {
			merged.Sandbox = on
		}
	}
	if chosen.providerFile != "" {
		// A repository names a provider nobody here defined, perhaps in a
		// part that was dropped: go on with the person's, and not with the
		// model meant for the other one.
		if _, ps, ok := merged.LookupProvider(chosen.provider); !ok || ps.Disabled || ps.API == "" {
			merged.Provider = own.provider
			merged.drop(chosen.providerFile, chosen.providerWhy, "provider")
			if chosen.modelFile != "" {
				merged.Model = own.model
				merged.drop(chosen.modelFile, chosen.modelWhy, "model")
			}
		}
	}
	merged.applyEnvLayer()
	for name, p := range merged.Providers {
		if p.Disabled {
			delete(merged.Providers, name)
		}
	}
	return merged, nil
}

// ProseWidth is a number of columns from 40; any other value counts as none,
// as in Claude Code.
type ProseWidth int

func (w *ProseWidth) UnmarshalJSON(data []byte) error {
	*w = 0
	if n, err := strconv.Atoi(string(data)); err == nil && n >= 40 {
		*w = ProseWidth(n)
	}
	return nil
}

// merge overlays o onto s: non-empty scalars replace, maps merge per key.
func (s *Settings) merge(o *Settings) {
	str := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	str(&s.Provider, o.Provider)
	str(&s.Theme, o.Theme)
	str(&s.EditorMode, o.EditorMode)
	str(&s.AskUserQuestionTimeout, o.AskUserQuestionTimeout)
	str(&s.ViewMode, o.ViewMode)
	str(&s.DefaultShell, o.DefaultShell)
	if o.MaxProseWidth != 0 {
		s.MaxProseWidth = o.MaxProseWidth
	}
	str(&s.OutputStyle, o.OutputStyle)
	str(&s.Agent, o.Agent)
	str(&s.Language, o.Language)
	if o.Attribution != nil {
		s.Attribution = o.Attribution
	}
	if o.IncludeCoAuthoredBy != nil {
		s.IncludeCoAuthoredBy = o.IncludeCoAuthoredBy
	}
	s.ClaudeMdExcludes = appendNew(s.ClaudeMdExcludes, o.ClaudeMdExcludes...)
	if len(o.CompanyAnnouncements) > 0 {
		s.CompanyAnnouncements = o.CompanyAnnouncements
	}
	if o.CopyFullResponse != nil {
		s.CopyFullResponse = o.CopyFullResponse
	}
	if o.CopyOnSelect != nil {
		s.CopyOnSelect = o.CopyOnSelect
	}
	if o.RespectGitignore != nil {
		s.RespectGitignore = o.RespectGitignore
	}
	if o.FileSuggestion != nil {
		s.FileSuggestion = o.FileSuggestion
	}
	if o.BashOutputMaxChars != 0 {
		s.BashOutputMaxChars = o.BashOutputMaxChars
	}
	for keys, to := range o.VimInsertModeRemaps {
		if s.VimInsertModeRemaps == nil {
			s.VimInsertModeRemaps = map[string]string{}
		}
		s.VimInsertModeRemaps[keys] = to
	}
	str(&s.Model, o.Model)
	str(&s.Mode, o.Mode)
	str(&s.Server, o.Server)
	str(&s.APIToken, o.APIToken)
	str(&s.APIAddr, o.APIAddr)
	str(&s.DataDir, o.DataDir)
	str(&s.Executor, o.Executor)
	str(&s.SandboxImage, o.SandboxImage)
	str(&s.Transport, o.Transport)
	str(&s.NATSURL, o.NATSURL)
	str(&s.DBURL, o.DBURL)
	str(&s.LogLevel, o.LogLevel)
	str(&s.LogFormat, o.LogFormat)
	if o.WebTools != nil {
		s.WebTools = o.WebTools
	}
	if o.LocalModelDetection != nil {
		s.LocalModelDetection = o.LocalModelDetection
	}
	if o.ProjectWorkspace != nil {
		s.ProjectWorkspace = o.ProjectWorkspace
	}
	for name, h := range o.RemoteHosts {
		if s.RemoteHosts == nil {
			s.RemoteHosts = map[string]RemoteHost{}
		}
		s.RemoteHosts[name] = h
	}
	if o.Sandbox != nil {
		s.Sandbox = s.Sandbox.under(o.Sandbox)
	}
	if o.Fabric != nil {
		s.Fabric = o.Fabric
	}
	if o.AcceptRemoteSpawn != nil {
		s.AcceptRemoteSpawn = o.AcceptRemoteSpawn
	}
	if o.AgentDefinitions != nil {
		s.AgentDefinitions = o.AgentDefinitions
	}
	for k, v := range o.AgentModels {
		if s.AgentModels == nil {
			s.AgentModels = map[string]string{}
		}
		s.AgentModels[k] = v
	}
	if o.SpawnSessions != nil {
		s.SpawnSessions = o.SpawnSessions
	}
	if o.DisableWebUI != nil {
		s.DisableWebUI = o.DisableWebUI
	}
	if o.WebUINewConversations != nil {
		s.WebUINewConversations = o.WebUINewConversations
	}
	if o.DisableWorkflows != nil {
		s.DisableWorkflows = o.DisableWorkflows
	}
	if o.DisableSkillShellExecution != nil {
		s.DisableSkillShellExecution = o.DisableSkillShellExecution
	}
	str(&s.NotifySpawner, o.NotifySpawner)
	if o.BackgroundWake != nil {
		s.BackgroundWake = o.BackgroundWake
	}
	if o.BackgroundWakeLimit != nil {
		s.BackgroundWakeLimit = o.BackgroundWakeLimit
	}
	if o.DefaultSessionBudgetUSD > 0 {
		s.DefaultSessionBudgetUSD = o.DefaultSessionBudgetUSD
	}
	str(&s.BudgetExceededCommand, o.BudgetExceededCommand)
	if o.SubagentWorktrees != nil {
		s.SubagentWorktrees = o.SubagentWorktrees
	}
	if o.Worktree != nil {
		s.Worktree = s.Worktree.with(o.Worktree)
	}
	if o.SandboxNetwork != nil {
		s.SandboxNetwork = o.SandboxNetwork
	}
	if o.DaemonIdleMinutes != 0 {
		s.DaemonIdleMinutes = o.DaemonIdleMinutes
	}
	if o.AgentRetentionDays != nil {
		s.AgentRetentionDays = o.AgentRetentionDays
	}
	if o.CleanupPeriodDays != nil {
		s.CleanupPeriodDays = o.CleanupPeriodDays
	}
	str(&s.DaemonAutoUpgrade, o.DaemonAutoUpgrade)
	if o.GoalFlow != nil {
		s.GoalFlow = s.GoalFlow.merged(o.GoalFlow)
	}
	if o.FileSnapshots != nil {
		s.FileSnapshots = o.FileSnapshots
	}
	if o.AutoCompact != nil {
		s.AutoCompact = o.AutoCompact
	}
	if o.AutoCompactTokens != 0 {
		s.AutoCompactTokens = o.AutoCompactTokens
	}
	str(&s.CompactMethod, o.CompactMethod)
	str(&s.WebSearch, o.WebSearch)
	str(&s.EffortLevel, o.EffortLevel)
	for k, v := range o.ModelSettings {
		if s.ModelSettings == nil {
			s.ModelSettings = map[string]ModelSetting{}
		}
		s.ModelSettings[k] = v
	}
	if o.CompactKeepTokens != nil {
		s.CompactKeepTokens = o.CompactKeepTokens
	}
	if o.RepeatCallNotice != nil {
		s.RepeatCallNotice = o.RepeatCallNotice
	}
	if o.StatusLine != nil {
		s.StatusLine = o.StatusLine
	}
	str(&s.PreferredNotifChannel, o.PreferredNotifChannel)
	str(&s.InterfaceLanguage, o.InterfaceLanguage)
	if o.AxScreenReader != nil {
		s.AxScreenReader = o.AxScreenReader
	}
	if o.PrefersReducedMotion != nil {
		s.PrefersReducedMotion = o.PrefersReducedMotion
	}
	if o.SpinnerVerbs != nil {
		s.SpinnerVerbs = o.SpinnerVerbs
	}
	if o.Spellcheck != nil {
		s.Spellcheck = o.Spellcheck
	}
	s.SpinnerTipsOverride = s.SpinnerTipsOverride.with(o.SpinnerTipsOverride)
	s.FooterLinksRegexes = append(slices.Clip(s.FooterLinksRegexes), o.FooterLinksRegexes...)
	for _, b := range [][2]**bool{
		{&s.ExternalEditorContext, &o.ExternalEditorContext}, {&s.IdleCompaction, &o.IdleCompaction},
		{&s.SpinnerTipsEnabled, &o.SpinnerTipsEnabled}, {&s.ShowTurnDuration, &o.ShowTurnDuration}, {&s.EmojiCompletionEnabled, &o.EmojiCompletionEnabled},
		{&s.RespondToBashCommands, &o.RespondToBashCommands}, {&s.UseAutoModeDuringPlan, &o.UseAutoModeDuringPlan}, {&s.BashEditDiffEnabled, &o.BashEditDiffEnabled},
		{&s.ShowClearContextOnPlanAccept, &o.ShowClearContextOnPlanAccept},
		{&s.Verbose, &o.Verbose}, {&s.AutoScrollEnabled, &o.AutoScrollEnabled}, {&s.WheelScrollAccelerationEnabled, &o.WheelScrollAccelerationEnabled},
		{&s.TerminalProgressBarEnabled, &o.TerminalProgressBarEnabled}, {&s.TerminalTitleFromRename, &o.TerminalTitleFromRename}, {&s.ShowNotificationPreviews, &o.ShowNotificationPreviews}, {&s.SyntaxHighlightingDisabled, &o.SyntaxHighlightingDisabled},
		{&s.PromptSuggestionEnabled, &o.PromptSuggestionEnabled}, {&s.AwaySummaryEnabled, &o.AwaySummaryEnabled},
		{&s.AutoContinueAtUsageLimit, &o.AutoContinueAtUsageLimit}, {&s.EnableWorkflows, &o.EnableWorkflows}, {&s.AlwaysThinkingEnabled, &o.AlwaysThinkingEnabled}, {&s.ShowThinkingSummaries, &o.ShowThinkingSummaries},
		{&s.Ultracode, &o.Ultracode}, {&s.WorkflowKeywordTriggerEnabled, &o.WorkflowKeywordTriggerEnabled},
	} {
		if *b[1] != nil {
			*b[0] = *b[1]
		}
	}
	str(&s.WorkflowSizeGuideline, o.WorkflowSizeGuideline)
	str(&s.TimeFormat, o.TimeFormat)
	str(&s.TimeZone, o.TimeZone)
	if o.AutoMemoryEnabled != nil {
		s.AutoMemoryEnabled = o.AutoMemoryEnabled
	}
	if o.AutoMode != nil {
		sum := &core.AutoModeRules{}
		sum.Add(s.AutoMode)
		sum.Add(o.AutoMode)
		s.AutoMode = sum
	}
	str(&s.AutoMemoryDirectory, o.AutoMemoryDirectory)
	if o.InstructionIndex != nil {
		s.InstructionIndex = o.InstructionIndex
	}
	if o.MaxOutputTokens != 0 {
		s.MaxOutputTokens = o.MaxOutputTokens
	}
	if o.PromptCaching != nil {
		s.PromptCaching = o.PromptCaching
	}
	if o.PromptCacheTTL != "" {
		s.PromptCacheTTL = o.PromptCacheTTL
	}
	str(&s.APIKeyHelper, o.APIKeyHelper)
	str(&s.CustomHeadersHelper, o.CustomHeadersHelper)
	str(&s.AWSAuthRefresh, o.AWSAuthRefresh)
	str(&s.AWSCredentialExport, o.AWSCredentialExport)
	str(&s.GCPAuthRefresh, o.GCPAuthRefresh)
	if len(o.AvailableModels) > 0 {
		s.AvailableModels = o.AvailableModels
	}
	s.DisableBundledSkills = s.DisableBundledSkills || o.DisableBundledSkills
	if o.FallbackModel != nil {
		s.FallbackModel = o.FallbackModel // the order counts: never mixed
	}
	if o.Permissions != nil {
		if s.Permissions == nil {
			s.Permissions = &PermissionSettings{}
		}
		p, q := s.Permissions, o.Permissions
		p.Allow = appendNew(p.Allow, q.Allow...)
		p.Ask = appendNew(p.Ask, q.Ask...)
		p.Deny = appendNew(p.Deny, q.Deny...)
		p.AdditionalDirectories = appendNew(p.AdditionalDirectories, q.AdditionalDirectories...)
		modeTo(&p.DefaultMode, q.DefaultMode)
		lockTo(&p.DisableBypassPermissionsMode, q.DisableBypassPermissionsMode)
		lockTo(&p.DisableAutoMode, q.DisableAutoMode)
		p.DenyInsteadOfPrompting = p.DenyInsteadOfPrompting || q.DenyInsteadOfPrompting
		p.BlockReads, p.BlockWrites = p.BlockReads || q.BlockReads, p.BlockWrites || q.BlockWrites
	}
	for k, v := range o.ModelPricing {
		if s.ModelPricing == nil {
			s.ModelPricing = map[string]PriceSettings{}
		}
		s.ModelPricing[k] = v
	}
	for k, v := range o.PluginConfigs {
		if s.PluginConfigs == nil {
			s.PluginConfigs = map[string]PluginConfig{}
		}
		s.PluginConfigs[k] = v
	}
	for k, v := range o.EnabledPlugins {
		if s.EnabledPlugins == nil {
			s.EnabledPlugins = PluginStates{}
		}
		s.EnabledPlugins[k] = v
	}
	for k, v := range o.ExtraKnownMarketplaces {
		if s.ExtraKnownMarketplaces == nil {
			s.ExtraKnownMarketplaces = KnownMarketplaces{}
		}
		s.ExtraKnownMarketplaces[k] = v
	}
	for k, v := range o.SkillOverrides {
		if s.SkillOverrides == nil {
			s.SkillOverrides = map[string]string{}
		}
		if knownOverride(v) {
			s.SkillOverrides[k] = v
		}
	}
	for k, v := range o.MCPServers {
		if s.MCPServers == nil {
			s.MCPServers = map[string]mcp.ServerConfig{}
		}
		s.MCPServers[k] = v
	}
	if o.EnableAllProjectMcpServers != nil {
		s.EnableAllProjectMcpServers = o.EnableAllProjectMcpServers
	}
	s.EnabledMcpjsonServers = appendNew(s.EnabledMcpjsonServers, o.EnabledMcpjsonServers...)
	s.DisabledMcpjsonServers = appendNew(s.DisabledMcpjsonServers, o.DisabledMcpjsonServers...)
	s.DisabledMcpServers = appendNew(s.DisabledMcpServers, o.DisabledMcpServers...)
	s.DeniedMcpServers = append(s.DeniedMcpServers, o.DeniedMcpServers...)
	if o.AllowedMcpServers != nil {
		s.AllowedMcpServers = o.AllowedMcpServers
	}
	str(&s.MaxEffortLevel, o.MaxEffortLevel)
	for k, v := range o.Env {
		if s.Env == nil {
			s.Env = map[string]string{}
		}
		s.Env[k] = v
	}
	for name, p := range o.Providers {
		name = strings.ToLower(name)
		if s.Providers == nil {
			s.Providers = map[string]ProviderSettings{}
		}
		cur := s.Providers[name]
		str(&cur.Title, p.Title)
		if p.API == "" && p.BaseURL != "" {
			p.API = cur.apiAt(p.BaseURL)
		}
		str(&cur.API, p.API)
		str(&cur.BaseURL, p.BaseURL)
		str(&cur.APIVersion, p.APIVersion)
		str(&cur.Start, p.Start)
		str(&cur.Auth, p.Auth)
		str(&cur.APIKey, p.APIKey)
		str(&cur.APIKeyHelper, p.APIKeyHelper)
		str(&cur.AuthHeader, p.AuthHeader)
		str(&cur.PromptCache, p.PromptCache)
		str(&cur.Model, p.Model)
		if r := p.Reasoning; r != nil {
			next := ReasoningSettings{}
			if cur.Reasoning != nil {
				next = *cur.Reasoning
			}
			str(&next.Replay, r.Replay)
			if r.Efforts != nil {
				next.Efforts = r.Efforts
			}
			if r.Off != nil {
				next.Off = r.Off
			}
			cur.Reasoning = &next
		}
		if len(p.APIKeyEnv) > 0 {
			cur.APIKeyEnv = p.APIKeyEnv
		}
		if len(p.Models) > 0 {
			cur.Models = p.Models
		}
		if len(p.Aliases) > 0 {
			cur.Aliases = p.Aliases
		}
		if p.DiscoverModels != nil {
			cur.DiscoverModels = p.DiscoverModels
		}
		for k, v := range p.ModelPricing {
			if cur.ModelPricing == nil {
				cur.ModelPricing = map[string]PriceSettings{}
			}
			cur.ModelPricing[k] = v
		}
		cur.Local = cur.Local || p.Local
		cur.Hidden = cur.Hidden || p.Hidden
		cur.Disabled = cur.Disabled || p.Disabled
		for k, v := range p.Headers {
			if cur.Headers == nil {
				cur.Headers = map[string]string{}
			}
			cur.Headers[k] = v
		}
		s.Providers[name] = cur
	}
}

// SandboxNetworkOn is the network switch for agents' commands: the
// environment's (ONLYBASH_SANDBOX_NETWORK), else sandboxNetwork, else off.
func (s *Settings) SandboxNetworkOn() bool {
	if v := os.Getenv("ONLYBASH_SANDBOX_NETWORK"); v != "" {
		on, err := parseBool(v)
		return err == nil && on
	}
	return s.SandboxNetwork != nil && *s.SandboxNetwork
}

// SandboxNetworkOff reports whether somebody turned that switch off in so many
// words, rather than left it alone: in --settings (flag), the environment or
// any settings file. Each file is asked by itself, so none hides what another
// says. One that cannot be read counts as off.
func SandboxNetworkOff(flag *Settings) bool {
	off := func(s *Settings) bool { return s != nil && s.SandboxNetwork != nil && !*s.SandboxNetwork }
	if off(flag) || os.Getenv("ONLYBASH_SANDBOX_NETWORK") != "" && !(&Settings{}).SandboxNetworkOn() {
		return true
	}
	return slices.ContainsFunc(SettingsPaths(), func(p string) bool {
		s, err := readKnown(p)
		return err != nil || off(s)
	})
}

// AgentRetention is the resolved agentRetentionDays: 7 unless set. -1
// disables the reaper, 0 deletes an auto agent as soon as it is unreferenced.
func (s *Settings) AgentRetention() int {
	if s.AgentRetentionDays == nil {
		return 7
	}
	return *s.AgentRetentionDays
}

// CleanupDays reads cleanupPeriodDays from the settings files as they are
// now. 0 means that nothing is deleted: it is not set, or so large that nothing
// can be that old. Any fault in the files is an error.
func CleanupDays() (int, error) {
	st, err := LoadSettings()
	if err != nil {
		return 0, err
	}
	d := st.CleanupPeriodDays
	switch {
	case d == nil || *d > 100_000:
		return 0, nil
	case *d < 1:
		return 0, errs.Errorf("cleanupPeriodDays is %d: want 1 or more days", *d)
	}
	return *d, nil
}

// LookupProvider resolves a provider name or alias (case-insensitive) to its
// key and merged definition.
func (s *Settings) LookupProvider(name string) (string, ProviderSettings, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	if p, ok := s.Providers[n]; ok {
		return n, p, true
	}
	for key, p := range s.Providers {
		for _, a := range p.Aliases {
			if strings.ToLower(a) == n {
				return key, p, true
			}
		}
	}
	return n, ProviderSettings{}, false
}

// ProviderNames lists the visible providers, sorted by name.
func (s *Settings) ProviderNames() []string {
	var names []string
	for n, p := range s.Providers {
		if !p.Hidden {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// readSettings reads one settings file. A key this version does not know is
// an error; see readKnown.
func readSettings(path string) (*Settings, error) {
	s, err := readKnown(path)
	if err == nil {
		err = s.unknownError(path)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// readKnown is readSettings for a file that may have been written for
// another version: keys this one does not know are set aside in s.unknown,
// and the rest applies.
// maxSettingsFile bounds a settings file, which may be a repository's.
const maxSettingsFile = 4 << 20

func readKnown(path string) (*Settings, error) {
	data, err := disk.ReadRegular(path, maxSettingsFile)
	if errors.Is(err, os.ErrNotExist) {
		return &Settings{}, nil
	}
	if err != nil {
		return nil, errs.Errorf("settings: %w", err)
	}
	var s Settings
	data, repairs := readable(path, data)
	if err := decodeKnown(data, &s); err != nil {
		return nil, errs.Errorf("settings %s: %w", path, err)
	}
	if err := s.wrongLimit(path); err != nil {
		return nil, errs.Errorf("settings %s: %w", path, err)
	}
	s.repairs = repairs
	return &s, nil
}

// SetSetting changes one value in the user settings file and writes it back
// with mode 0600 (it may hold keys). key is a dotted path, e.g. "model",
// "env.HTTPS_PROXY", "providers.gw.baseUrl" or "providers.gw.headers.X-Team".
// value is parsed as JSON when it is a JSON literal (true, 3, ["a","b"],
// {...}) and as a string otherwise, as is every variable of env; an empty value removes the key. The
// result must still be valid settings, so typos are rejected.
func SetSetting(key, value string) error { return setSettingAt(SettingsPath(), key, value) }

// setSettingAt is SetSetting for any settings file.
func setSettingAt(path, key, value string) error {
	parts := splitKey(key)
	if len(parts) == 0 || parts[0] == "" {
		return errors.New("empty key")
	}
	var val any = value
	var parsed any
	if t := strings.TrimSpace(value); t != "" && parts[0] != "env" && json.Unmarshal([]byte(t), &parsed) == nil {
		switch parsed.(type) {
		case bool, float64, []any, map[string]any:
			val = parsed
		}
	}
	return editSettingsAt(path, key, func(raw map[string]any) {
		setPath(raw, parts, val, value == "")
	})
}

// SetModelSelection saves both identifiers together, including numeric-looking model names.
func SetModelSelection(provider, model string) error {
	return editSettingsAt(SettingsPath(), "model selection", func(raw map[string]any) {
		raw["provider"], raw["model"] = provider, model
	})
}

func editSettingsAt(path, key string, edit func(map[string]any)) error {
	raw := map[string]any{}
	var before Settings
	if data, err := disk.ReadRegular(path, maxSettingsFile); err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber() // numbers go back as they were written
		if err := dec.Decode(&raw); err != nil {
			return errs.Errorf("settings %s: %w", path, err)
		}
		_ = decodeSettings(data, &before) // a key it does not know is reported below
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if raw == nil {
		raw = make(map[string]any)
	}
	edit(raw)

	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // a command keeps its && and >
	enc.SetIndent("", "  ")
	if err := enc.Encode(raw); err != nil {
		return err
	}
	data := out.Bytes()
	var check Settings
	if err := decodeSettings(data, &check); err != nil {
		return errs.Errorf("%s: %w (see `onlybash config help` for keys)", key, err)
	}
	if bad := check.Check(); len(bad) > 0 {
		// Only values this edit touched block it; a problem already in the
		// file is reported by `onlybash config check`, not here.
		for _, e := range bad {
			if strings.HasPrefix(e.Error(), key+":") || strings.HasPrefix(e.Error(), key+".") || strings.HasPrefix(key, strings.SplitN(e.Error(), ":", 2)[0]+".") {
				return errs.Errorf("%w (nothing written)", e)
			}
		}
	}
	if err := keepTrust(path, &before, &check); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return disk.Explain(err)
	}
	if path != SettingsPath() {
		// A link in a project is the repository's: it does not say where
		// this person's settings are written.
		return disk.Replace(path, data, 0o600)
	}
	if err := disk.Overwrite(path, data, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600) // it may hold keys
	return nil
}

// splitKey splits on dots, keeping the name after env. or headers. whole
// (such names may contain dots).
func splitKey(key string) []string {
	parts := strings.Split(key, ".")
	for i, p := range parts {
		if (p == "env" || p == "headers") && i+1 < len(parts) {
			return append(parts[:i+1:i+1], strings.Join(parts[i+1:], "."))
		}
	}
	return parts
}

func setPath(m map[string]any, parts []string, val any, del bool) {
	if len(parts) == 1 {
		if del {
			delete(m, parts[0])
		} else {
			m[parts[0]] = val
		}
		return
	}
	child, _ := m[parts[0]].(map[string]any)
	if child == nil {
		if del {
			return
		}
		child = map[string]any{}
	}
	setPath(child, parts[1:], val, del)
	if len(child) == 0 {
		delete(m, parts[0])
	} else {
		m[parts[0]] = child
	}
}

// NotifySpawnerMode is settings "notifySpawner": "queue", "turn", else "wake"
// (as Claude Code: an idle session hears of it in a turn). Settings that
// cannot be read start nothing.
func NotifySpawnerMode(flag ...*Settings) string {
	st, err := LoadSettings(flag...)
	if err != nil {
		return "queue"
	}
	switch v := strings.ToLower(strings.TrimSpace(st.NotifySpawner)); v {
	case "", "wake":
		return "wake"
	case "turn":
		return v
	}
	return "queue"
}

// FileSnapshotsEnabled reports whether turns in projectDir get file
// snapshots (settings "fileSnapshots", default on). The project's own
// settings files count, as for auto memory: a repository may opt out. A
// settings file that cannot be read turns them off, since it may say so.
func FileSnapshotsEnabled(projectDir string, flag ...*Settings) bool {
	if envvar.Truthy("ONLYBASH_DISABLE_FILE_CHECKPOINTING") {
		return false
	}
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	on := true
	for _, p := range withFlag(append(paths, ManagedSettingsPath()), flag) {
		s, err := readLayerOr(p, flag, readLayer)
		if err != nil {
			return false
		}
		if s.FileSnapshots != nil {
			on = *s.FileSnapshots
		}
	}
	return on
}

// WorktreeSettings is settings "worktree".
type WorktreeSettings struct {
	// BaseRef is where a new worktree starts: "fresh", the remote's default
	// branch, or "head", the current commit. Without it --worktree and
	// enter_worktree start fresh and subagents from the current commit.
	BaseRef string `json:"baseRef,omitempty"`
	// SymlinkDirectories are ignored folders of the checkout, such as
	// node_modules, that a new worktree gets as links.
	SymlinkDirectories []string `json:"symlinkDirectories,omitempty"`
	// SparsePaths are the only folders that a new worktree has.
	SparsePaths []string `json:"sparsePaths,omitempty"`
	// BgIsolation is "none" when a copy made with /fork edits the checkout
	// itself; without it the copy makes a worktree of its own first.
	BgIsolation string `json:"bgIsolation,omitempty"`
}

// with is w and what the next file adds: the lists of all files count.
func (w *WorktreeSettings) with(o *WorktreeSettings) *WorktreeSettings {
	sum := WorktreeSettings{}
	if w != nil {
		sum = *w
	}
	if o.BaseRef != "" {
		sum.BaseRef = o.BaseRef
	}
	if o.BgIsolation != "" {
		sum.BgIsolation = o.BgIsolation
	}
	add := func(to, more []string) []string {
		to = slices.Clone(to)
		for _, m := range more {
			if !slices.Contains(to, m) {
				to = append(to, m)
			}
		}
		return to
	}
	sum.SymlinkDirectories, sum.SparsePaths = add(sum.SymlinkDirectories, o.SymlinkDirectories), add(sum.SparsePaths, o.SparsePaths)
	return &sum
}

// startOnly is what a repository that is not trusted may set.
func (w *WorktreeSettings) startOnly() *WorktreeSettings {
	if w == nil || w.BaseRef == "" {
		return nil
	}
	return &WorktreeSettings{BaseRef: w.BaseRef}
}

// The values of worktree.baseRef.
const (
	WorktreeFresh = "fresh"
	WorktreeHead  = "head"

	// Those of worktree.bgIsolation.
	IsolateWorktree = "worktree"
	IsolateNone     = "none"
)

// Worktrees is the setting worktree for a project, of all its files.
func Worktrees(projectDir string, flag ...*Settings) WorktreeSettings {
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	sum := &WorktreeSettings{}
	for _, p := range withFlag(append(paths, ManagedSettingsPath()), flag) {
		s, err := readLayerOr(p, flag, readLayer)
		if err != nil || s.Worktree == nil {
			continue
		}
		next := *s.Worktree
		if next.BaseRef != WorktreeFresh && next.BaseRef != WorktreeHead {
			next.BaseRef = ""
		}
		sum = sum.with(&next)
	}
	return *sum
}

// Comment is a "$comment" value: a string, or an array of strings for a
// note of several lines. It is ignored.
type Comment []string

// UnmarshalJSON accepts a string or an array of strings.
func (c *Comment) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*c = Comment{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return errs.Errorf("$comment must be a string or an array of strings")
	}
	*c = many
	return nil
}

// CheckSettings reports whether data is a valid settings document
// (`onlybash doctor`).
func CheckSettings(data []byte) error {
	var s Settings
	return decodeSettings(data, &s)
}

// CheckSettingsFile is CheckSettings for the content of the file at path. A
// value of the managed file that counts as another is no error.
func CheckSettingsFile(path string, data []byte) error {
	data, _ = readable(path, data)
	var s Settings
	if err := decodeSettings(data, &s); err != nil {
		return err
	}
	return s.wrongLimit(path)
}

// ParseSettingsArg reads Claude Code's --settings value: a JSON string or
// the path of a settings file.
func ParseSettingsArg(arg string) (*Settings, error) {
	data, err := readFlagArg(arg)
	if err != nil {
		return nil, err
	}
	var s Settings
	if err := decodeSettings(data, &s); err != nil {
		return nil, errs.Errorf("invalid --settings: %w", err)
	}
	return &s, nil
}

// SettingsText is a --settings value as JSON, so that it does not change
// with the file it names.
func SettingsText(arg string) string {
	if data, err := readFlagArg(arg); err == nil && bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return string(bytes.TrimSpace(data))
	}
	return arg
}

// Setting sources, as Claude Code's --setting-sources names them.
const (
	SourceUser    = "user"
	SourceProject = "project"
	SourceLocal   = "local"
)

// taskPermissions merges the permission settings that apply to a task in
// projectDir, from the given sources (all when empty): the user's settings,
// the project's committed .onlybash/settings.json and its uncommitted
// settings.local.json, then managed settings, which always apply.
//
// A committed project file can come from anyone who can push to the
// repository, so it only narrows: its deny and ask rules apply, its allow
// rules, defaultMode and additionalDirectories do not. settings.local.json
// is the user's own and applies in full, unless git tracks it or nobody
// trusted its folder (see readLayer).
func taskPermissions(projectDir string, sources []string, read func(path string) *PermissionSettings, flag *Settings) *PermissionSettings {
	use := func(s string) bool {
		if len(sources) == 0 {
			return true
		}
		for _, x := range sources {
			if x == s {
				return true
			}
		}
		return false
	}
	managed := read(ManagedSettingsPath())
	out := &PermissionSettings{ManagedRulesOnly: managed != nil && managed.ManagedRulesOnly}
	restrict := func(p *PermissionSettings) { // what a repository may say too
		if p == nil {
			return
		}
		if !out.ManagedRulesOnly || p == managed {
			out.Ask = appendNew(out.Ask, CarveOut(p.Ask)...)
			out.Deny = appendNew(out.Deny, CarveOut(p.Deny)...)
		}
		out.BlockReads, out.BlockWrites = out.BlockReads || p.BlockReads, out.BlockWrites || p.BlockWrites
	}
	full := func(p *PermissionSettings) {
		if p == nil {
			return
		}
		restrict(p)
		if !out.ManagedRulesOnly || p == managed {
			out.Allow = appendNew(out.Allow, p.Allow...)
		}
		out.AdditionalDirectories = appendNew(out.AdditionalDirectories, p.AdditionalDirectories...)
		modeTo(&out.DefaultMode, p.DefaultMode)
		lockTo(&out.DisableBypassPermissionsMode, p.DisableBypassPermissionsMode)
		lockTo(&out.DisableAutoMode, p.DisableAutoMode)
	}
	personal := func(p *PermissionSettings) {
		full(p)
		if p != nil && p.DenyInsteadOfPrompting {
			out.DenyInsteadOfPrompting = true
		}
		if p != nil {
			out.AutoMode.Add(&p.AutoMode)
		}
	}
	if use(SourceUser) {
		personal(read(SettingsPath()))
	}
	if projectDir != "" {
		dir := filepath.Join(projectDir, ProjectDir)
		if use(SourceProject) && !samePath(filepath.Join(dir, SettingsFile), SettingsPath()) {
			restrict(read(filepath.Join(dir, SettingsFile)))
		}
		if use(SourceLocal) {
			p := read(filepath.Join(dir, LocalSettingsFile))
			if p != nil {
				p.Allow = withoutUnsandboxed(p.Allow)
			}
			full(p)
		}
	}
	if flag != nil { // no source leaves out what the person typed
		personal(flag.Permissions)
	}
	personal(managed)
	return out
}

// EditPermissionRule adds rule to permissions.<list> (allow, ask or deny)
// of the settings file at path, or with add false removes it from that list
// (from all three when list is not one of them, e.g. "remove"). It reports
// whether the file changed.
func EditPermissionRule(path, list, rule string, add bool) (bool, error) {
	changed := false
	err := editSettingsAt(path, "permissions", func(raw map[string]any) {
		perms, _ := raw["permissions"].(map[string]any)
		if perms == nil {
			perms = map[string]any{}
		}
		lists := []string{list}
		if !add && list != "allow" && list != "ask" && list != "deny" {
			lists = []string{"allow", "ask", "deny"}
		}
		for _, l := range lists {
			cur, _ := perms[l].([]any)
			var out []any
			found := false
			for _, v := range cur {
				if s, _ := v.(string); s == rule {
					found = true
					if !add {
						changed = true
						continue
					}
				}
				out = append(out, v)
			}
			if add && !found {
				out = append(out, rule)
				changed = true
			}
			if len(out) == 0 {
				delete(perms, l)
			} else {
				perms[l] = out
			}
		}
		if len(perms) == 0 {
			delete(raw, "permissions")
		} else {
			raw["permissions"] = perms
		}
	})
	return changed && err == nil, err
}

// LocalProjectSettingsPath is the project's uncommitted settings file.
//
//go:noinline
func LocalProjectSettingsPath(projectDir string) string {
	_, local := projectSettingsPaths(projectDir)
	return local
}

// NotifChannels are the values of preferredNotifChannel (Claude Code's).
var NotifChannels = []string{"auto", "terminal_bell", "iterm2", "iterm2_with_bell", "ghostty", "kitty", "notifications_disabled"}

// Run is the command to start, "" for none or another type.
func (s *StatusLine) Run() string {
	if s == nil || s.Type != "" && s.Type != "command" {
		return ""
	}
	return s.Command
}

// SpinnerVerbs are words for the working line, beside the built-in ones or,
// with the mode "replace", instead of them.
type SpinnerVerbs struct {
	Mode  string   `json:"mode,omitempty"`
	Verbs []string `json:"verbs,omitempty"`
}

// Spellcheck is the setting "spellcheck". Checker is aspell, hunspell, ispell or
// auto, Language a dictionary's name, Color one of a theme file or its name.
type Spellcheck struct {
	Enabled  bool   `json:"enabled"`
	Checker  string `json:"checker,omitempty"`
	Language string `json:"language,omitempty"`
	Color    string `json:"color,omitempty"`
}

// StatusLine is the statusLine setting: {"type": "command", "command": …}.
// The command gets the session as JSON on stdin.
type StatusLine struct {
	Type    string `json:"type,omitempty"`
	Command string `json:"command"`
	Padding int    `json:"padding,omitempty"`
	// RefreshInterval runs the command again every so many seconds, 1 or more.
	RefreshInterval float64 `json:"refreshInterval,omitempty"`
	// HideVimModeIndicator leaves "-- INSERT --" out of the footer, for a
	// command that shows vim.mode itself.
	HideVimModeIndicator bool `json:"hideVimModeIndicator,omitempty"`
}

// RemoteHost is one entry of settings "remoteHosts" (PRD-011): another
// OnlyBash server reached over its HTTP API. The token comes from token,
// tokenEnv, tokenHelper or auth.json (`onlybash remote login`), and is
// resolved by internal/remote only.
type RemoteHost struct {
	URL               string `json:"url,omitempty"`
	SSH               string `json:"ssh,omitempty"`
	Token             string `json:"token,omitempty"`
	TokenEnv          string `json:"tokenEnv,omitempty"`
	TokenHelper       string `json:"tokenHelper,omitempty"`
	CAFile            string `json:"caFile,omitempty"`
	DefaultProjectDir string `json:"defaultProjectDir,omitempty"`
	AllowSpawn        bool   `json:"allowSpawn,omitempty"`
	MaxSessions       int    `json:"maxSessions,omitempty"`
	Description       string `json:"description,omitempty"`
	// SSH hosts (PRD-013): Install lets OnlyBash install itself there
	// (the official installer, pinned to this version); SSHOptions are
	// extra `-o` options (ProxyCommand, LocalCommand and the like are
	// refused); Binary is the remote onlybash when it is not on PATH or
	// in ~/.local/bin.
	Install    bool     `json:"install,omitempty"`
	SSHOptions []string `json:"sshOptions,omitempty"`
	Binary     string   `json:"binary,omitempty"`
}
