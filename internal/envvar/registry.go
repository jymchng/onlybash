package envvar

import (
	"slices"
	"sort"
	"strings"
)

// Var is one environment variable OnlyBash reads.
type Var struct {
	// Name is what OnlyBash reads.
	Name string
	// ClaudeCode is Claude Code's name for the same variable ("" when it is
	// OnlyBash's own).
	ClaudeCode string
	// Meaning is one line.
	Meaning string
}

// Two switches that a settings file cannot set (config.Settings.ApplyEnv).
const (
	// ResumeHintCommand is what a program that starts OnlyBash is called.
	ResumeHintCommand = "ONLYBASH_RESUME_HINT_COMMAND"
	SkipCriticalRm    = "ONLYBASH_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS"
	SkipMountedRm     = "ONLYBASH_DISABLE_MOUNTED_DRIVE_RM_PROMPT"
)

// FileMentions turns off that "@file" in a prompt brings the file along. A
// project's settings cannot set it.
const FileMentions = "ONLYBASH_DISABLE_FILE_MENTIONS"

// ScreenReader starts the TUI for a screen reader; Claude Code's own name is
// read too: a person sets it once for the machine. A project's settings
// cannot set it.
const (
	ScreenReader      = "ONLYBASH_AX_SCREEN_READER"
	ScreenReaderCC    = "CLAUDE_AX_SCREEN_READER"
	ScreenReaderQuiet = "ONLYBASH_AX_STARTUP_QUIET_MS"
)

// DisableMouse leaves the mouse to the terminal; DisableMouseClicks takes only
// the wheel.
const (
	DisableMouse       = "ONLYBASH_DISABLE_MOUSE"
	DisableMouseClicks = "ONLYBASH_DISABLE_MOUSE_CLICKS"
	// HorizontalScroll set to 0 wraps the cells of wide tables.
	HorizontalScroll = "ONLYBASH_HORIZONTAL_SCROLL"
	// ScrollSpeed is how many lines a notch of the wheel moves (/scroll-speed).
	ScrollSpeed = "ONLYBASH_SCROLL_SPEED"
)

// DisableCron turns /loop and reminders off.
const DisableCron = "ONLYBASH_DISABLE_CRON"

// DisableTerminalTitle and Claude Code's own name leave the terminal's title
// alone and ask for none.
const (
	DisableTerminalTitle   = "ONLYBASH_DISABLE_TERMINAL_TITLE"
	DisableTerminalTitleCC = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE"
)

// EnableTelemetry turns the export of usage metrics on.
const EnableTelemetry = "ONLYBASH_ENABLE_TELEMETRY"

// Telemetry reports whether name is a variable of the OpenTelemetry export. A
// project's settings cannot set one, and programs that OnlyBash starts do not
// get them: the headers hold a key.
func Telemetry(name string) bool {
	up := strings.ToUpper(name)
	return strings.HasPrefix(up, "OTEL_") || strings.HasPrefix(up, "ONLYBASH_OTEL_") || up == EnableTelemetry
}

// WithoutTelemetry is environ without those variables.
func WithoutTelemetry(environ []string) []string {
	return slices.DeleteFunc(environ, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return Telemetry(name)
	})
}

// TitleModel is the model that makes titles of conversations, or "none". A
// project's settings cannot set it.
const TitleModel = "ONLYBASH_TITLE_MODEL"

// MCPAllowlistEnv starts stdio MCP servers without the person's environment.
const MCPAllowlistEnv = "ONLYBASH_MCP_ALLOWLIST_ENV"

// plainNames are the variables that every program needs, and none holds a key.
var plainNames = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TERM", "LANG", "LANGUAGE", "TZ", "TMPDIR", "TMP", "TEMP",
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT", "USERNAME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
	"PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "PROCESSOR_ARCHITECTURE"}

// ForMCP is the part of environ that a stdio MCP server gets: all but the
// telemetry's, as with Claude Code, or little with MCPAllowlistEnv.
func ForMCP(environ []string) []string {
	if !Truthy(MCPAllowlistEnv) {
		return WithoutTelemetry(environ)
	}
	return slices.DeleteFunc(environ, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		name = strings.ToUpper(name)
		return !slices.Contains(plainNames, name) && !strings.HasPrefix(name, "LC_")
	})
}

// DisableShip turns /ship and /steward off.
const DisableShip = "ONLYBASH_DISABLE_SHIP"

// AutoModeModel is the model of auto mode's judge. A project's settings cannot
// set it.
const AutoModeModel = "ONLYBASH_AUTO_MODE_MODEL"

// EffortLevel is the reasoning effort that wins over every other choice.
const EffortLevel = "ONLYBASH_EFFORT_LEVEL"

// Claude Code's variables for thinking and for --json-schema.
const (
	MaxThinkingTokens = "MAX_THINKING_TOKENS"
	StructuredRetries = "MAX_STRUCTURED_OUTPUT_RETRIES"
)

// SubagentEffort is the reasoning effort of subagents for which nothing else
// names one.
const SubagentEffort = "ONLYBASH_SUBAGENT_EFFORT"

// SubagentModel is the model of subagents for which nothing else names one;
// SubagentModelForce puts it, or the conversation's, before what does.
const (
	SubagentModel      = "ONLYBASH_SUBAGENT_MODEL"
	SubagentModelForce = "ONLYBASH_SUBAGENT_MODEL_FORCE"
)

// MaxSubagents is how many subagents of a conversation may run at once.
const MaxSubagents = "ONLYBASH_MAX_CONCURRENT_SUBAGENTS"

// NoExplorePlan turns off the subagents Explore and Plan.
const NoExplorePlan = "ONLYBASH_DISABLE_EXPLORE_PLAN_AGENTS"

// PromptSuggestion and AwaySummary override the settings
// promptSuggestionEnabled and awaySummaryEnabled, on and off.
const (
	PromptSuggestion = "ONLYBASH_ENABLE_PROMPT_SUGGESTION"
	AwaySummary      = "ONLYBASH_ENABLE_AWAY_SUMMARY"
)

// SyntaxHighlight set to false takes the colours of code out of /diff.
const SyntaxHighlight = "ONLYBASH_SYNTAX_HIGHLIGHT"

// SafeMode starts without the person's own additions, as --safe-mode.
const SafeMode = "ONLYBASH_SAFE_MODE"

// Restricted is --restricted for who cannot pass the flag. It only switches it on.
const Restricted = "ONLYBASH_RESTRICTED"

// ForwardSubagents is --forward-subagent-text for who cannot pass the flag.
const ForwardSubagents = "ONLYBASH_FORWARD_SUBAGENT_TEXT"

// SpawnDepth and WebFetchCache are read in plain digits only.
const (
	SpawnDepth    = "ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH"
	WebFetchCache = "ONLYBASH_WEBFETCH_CACHE_TTL_MS"
)

// ToolConcurrency is how many tool calls of a reply may run at once.
const ToolConcurrency = "ONLYBASH_MAX_TOOL_USE_CONCURRENCY"

// Vars lists every variable OnlyBash reads, Claude Code's first.
var Vars = []Var{
	// Model providers and requests.
	{"ANTHROPIC_API_KEY", "ANTHROPIC_API_KEY", "API key for the anthropic provider"},
	{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_AUTH_TOKEN", "anthropic provider: sent as Authorization: Bearer <token> instead of x-api-key"},
	{"ANTHROPIC_BASE_URL", "ANTHROPIC_BASE_URL", "anthropic provider's base URL (a gateway or proxy)"},
	{"ANTHROPIC_CUSTOM_HEADERS", "ANTHROPIC_CUSTOM_HEADERS", "extra headers for the anthropic provider, one \"Name: value\" per line"},
	{"ANTHROPIC_BETAS", "ANTHROPIC_BETAS", "anthropic-beta header value for the anthropic provider"},
	{"ANTHROPIC_MODEL", "ANTHROPIC_MODEL", "model for the anthropic provider (the default model when it is active)"},
	{"ONLYBASH_USE_BEDROCK", "CLAUDE_CODE_USE_BEDROCK", "use Amazon Bedrock when no provider is named; Claude Code's own name is read too"},
	{"AWS_BEARER_TOKEN_BEDROCK", "AWS_BEARER_TOKEN_BEDROCK", "a Bedrock API key, used instead of AWS credentials"},
	{"AWS_REGION", "", "the AWS region of Bedrock, then `AWS_DEFAULT_REGION`, the profile's region and us-east-1; AWS's other variables (`AWS_PROFILE`, `AWS_ACCESS_KEY_ID` …) are read as AWS's own tools read them"},
	{"ANTHROPIC_BEDROCK_BASE_URL", "ANTHROPIC_BEDROCK_BASE_URL", "another address for Bedrock: a private endpoint or a gateway"},
	{"ANTHROPIC_BEDROCK_REGION_PREFIX", "ANTHROPIC_BEDROCK_REGION_PREFIX", "the inference profiles that go first in Bedrock's list: us, eu, apac, jp, au or global (default: the region's)"},
	{"ANTHROPIC_BEDROCK_SERVICE_TIER", "ANTHROPIC_BEDROCK_SERVICE_TIER", "Bedrock's service tier: default, flex or priority"},
	{"ONLYBASH_SKIP_BEDROCK_AUTH", "CLAUDE_CODE_SKIP_BEDROCK_AUTH", "send requests to Bedrock unsigned, for a gateway that signs them; Claude Code's own name is read too"},
	{"ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS", "CLAUDE_CODE_AWS_CHAIN_RESOLVE_TIMEOUT_MS", "how long finding AWS credentials may take, in ms (default 60000)"},
	{"ONLYBASH_USE_VERTEX", "CLAUDE_CODE_USE_VERTEX", "use Google Cloud's Agent Platform (Vertex AI) when no provider is named; Claude Code's own name is read too"},
	{"ANTHROPIC_VERTEX_PROJECT_ID", "ANTHROPIC_VERTEX_PROJECT_ID", "the Google Cloud project that requests are addressed to, then `GOOGLE_CLOUD_PROJECT`, `GCLOUD_PROJECT` and the credentials file"},
	{"CLOUD_ML_REGION", "", "the location at Google Cloud: `global`, `us`, `eu` or a region (default us-east5)"},
	{"VERTEX_REGION_*", "VERTEX_REGION_*", "another location for one model, such as `VERTEX_REGION_CLAUDE_HAIKU_4_5`"},
	{"ANTHROPIC_VERTEX_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL", "another address for Google Cloud, `/v1` included: a private endpoint or a gateway"},
	{"ONLYBASH_SKIP_VERTEX_AUTH", "CLAUDE_CODE_SKIP_VERTEX_AUTH", "send requests to Google Cloud without a token, for a gateway that adds it; Claude Code's own name is read too"},
	{"ONLYBASH_GOOGLE_CREDENTIAL_HOSTS", "CLAUDE_CODE_GOOGLE_CREDENTIAL_HOSTS", "hosts besides Google's that a Google credentials file may name, comma-separated (only from the environment onlybash is started in)"},
	{"AZURE_OPENAI_ENDPOINT", "", "azure provider: your resource's address, `https://NAME.openai.azure.com`"},
	{"AZURE_OPENAI_API_KEY", "", "azure provider: the resource's key"},
	{"AZURE_OPENAI_AD_TOKEN", "", "azure provider: a Microsoft Entra token that another program got, used instead of the key"},
	{"OPENAI_API_VERSION", "", "azure provider: a dated api-version such as 2024-10-21, for the older API (default: the v1 API, without one)"},
	{"ONLYBASH_USE_FOUNDRY", "CLAUDE_CODE_USE_FOUNDRY", "use Microsoft Foundry when no provider is named; Claude Code's own name is read too"},
	{"ANTHROPIC_FOUNDRY_RESOURCE", "ANTHROPIC_FOUNDRY_RESOURCE", "foundry provider: the resource's name, not its address"},
	{"ANTHROPIC_FOUNDRY_BASE_URL", "ANTHROPIC_FOUNDRY_BASE_URL", "foundry provider: the whole address instead, `https://NAME.services.ai.azure.com/anthropic` or a gateway's"},
	{"ANTHROPIC_FOUNDRY_API_KEY", "ANTHROPIC_FOUNDRY_API_KEY", "foundry provider: the resource's key"},
	{"ANTHROPIC_FOUNDRY_AUTH_TOKEN", "ANTHROPIC_FOUNDRY_AUTH_TOKEN", "foundry provider: a Microsoft Entra token that another program got, used instead of the key"},
	{"ONLYBASH_SKIP_FOUNDRY_AUTH", "CLAUDE_CODE_SKIP_FOUNDRY_AUTH", "send requests to Foundry without credentials, for a gateway that adds them; Claude Code's own name is read too"},
	{"ONLYBASH_SKIP_AWS_CRED_CACHE", "CLAUDE_CODE_SKIP_AWS_CRED_CACHE", "look AWS credentials up for each request"},
	{"ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_DEFAULT_MODEL", "the model when no setting, no `/model` you saved and no `ANTHROPIC_MODEL` chooses one"},
	{"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "anthropic provider: the model that \"haiku\" means in an agent or skill file"},
	{"ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "anthropic provider: the model that \"sonnet\" means in an agent or skill file"},
	{"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "anthropic provider: the model that \"opus\" means in an agent or skill file"},
	{"ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "anthropic provider: the model that \"fable\" means in an agent or skill file"},
	{ForwardSubagents, "CLAUDE_CODE_FORWARD_SUBAGENT_TEXT", "`1` prints the messages of subagents with `-p --output-format stream-json`, as `--forward-subagent-text`"},
	{Restricted, "CLAUDE_CODE_RESTRICTED", "`1` starts a restricted conversation, as `--restricted`; no value switches the flag off"},
	{SafeMode, "CLAUDE_CODE_SAFE_MODE", "`1` starts in safe mode, as `--safe-mode` (not with `--bg`)"},
	{EffortLevel, "CLAUDE_CODE_EFFORT_LEVEL", "reasoning effort of the conversations started with it: `low`, `medium`, `high`, `xhigh`, `max` or [a level of your own](configuration.md#a-level-of-your-own); `auto` or `unset` sends none. Wins over `/effort`, `--effort` and the settings"},
	{MaxThinkingTokens, "MAX_THINKING_TOKENS", "`0`: the model answers without thinking, where it can ([Reasoning effort](configuration.md#reasoning-effort)); a positive number turns thinking on, whatever `alwaysThinkingEnabled` says. The number itself does nothing: the effort level says how much"},
	{StructuredRetries, "MAX_STRUCTURED_OUTPUT_RETRIES", "after how many answers without the form of `--json-schema` a run fails (default 5); also for an agent of a workflow with a `schema`"},
	{AutoModeModel, "CLAUDE_CODE_AUTO_MODE_MODEL", "full id of the model that judges calls in [auto mode](configuration.md#auto-mode) (default `claude-sonnet-5` for Claude models when the provider has it, else the conversation's model; not from a project's settings)"},
	{PromptSuggestion, "CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION", "`1` suggests a next prompt after an answer, `0` does not ([Suggested next prompt](tui.md#suggested-next-prompt)); wins over the setting `promptSuggestionEnabled`"},
	{AwaySummary, "CLAUDE_CODE_ENABLE_AWAY_SUMMARY", "`1` recaps the conversation while you are away, `0` does not ([Recap](tui.md#recap)); wins over the setting `awaySummaryEnabled`"},
	{SyntaxHighlight, "CLAUDE_CODE_SYNTAX_HIGHLIGHT", "`false` shows [`/diff`](tui.md#the-changes-diff) without the colours of code; the setting `syntaxHighlightingDisabled` does so in answers too"},
	{"API_TIMEOUT_MS", "API_TIMEOUT_MS", "how long a model request waits for its answer to begin, in ms (default 600000; 0: no limit). An answer that has begun may then be silent as long, without the variable for 5 minutes"},
	{"ONLYBASH_MAX_RETRIES", "CLAUDE_CODE_MAX_RETRIES", "retries of a refused model request (429, 408, 5xx, 529) or failed connection, with jittered backoff from 1s to 32s honouring Retry-After (default 9; a broken response stream: default 4)"},
	{DisableTerminalTitle, DisableTerminalTitleCC, "set to 1 to leave the title of the terminal alone; conversations get no [title](tui.md#titles) then, and no request is sent for one"},
	{TitleModel, "", "full id of the model of the conversation's provider that makes [titles](tui.md#titles) of conversations; `none` sends no request and takes the first words of the prompt (default: the newest Claude Haiku that the provider lists, for conversations with a Claude model only; not from a project's settings)"},
	{DisableMouse, "CLAUDE_CODE_DISABLE_MOUSE", "`1` leaves the mouse to the terminal, with its own selection; `PgUp` and `PgDn` scroll"},
	{DisableMouseClicks, "CLAUDE_CODE_DISABLE_MOUSE_CLICKS", "`1` takes only the mouse wheel: no clicks and no selecting"},
	{ScrollSpeed, "CLAUDE_CODE_SCROLL_SPEED", "how many lines a notch of the mouse wheel moves (default 3): any number above 0 up to 20, such as `0.5` where the terminal sends many notches; `/scroll-speed` sets it"},
	{HorizontalScroll, "", "`0` makes [wide tables](tui.md#wide-tables) fit the window; else they go sideways with the mouse. Claude Code's changelog names `CLAUDE_CODE_HORIZONTAL_SCROLL`"},
	{DisableShip, "CLAUDE_CODE_DISABLE_SHIP", "set to 1 to turn off /ship and /steward; a watch that runs ends"},
	{DisableCron, "CLAUDE_CODE_DISABLE_CRON", "set to 1 to turn off /loop and the tool reminder; reminders that are set do not come"},
	{"ONLYBASH_DISABLE_GOAL_FLOW", "", "set to 1 to turn goal-max off: no /goal-max, no --goal-max, and the start route refuses (existing runs stay readable)"},
	{"ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS", "", "goal-max idle attempts per phase visit (default 5, at most 20); overrides settings goalFlow.maxPhaseAttempts"},
	{"ONLYBASH_GOAL_FLOW_MAX_GOALS", "", "most goals in a goal-max list (default 1000, at most 10000); overrides settings goalFlow.limits.maxGoals"},
	{"ONLYBASH_HANDOVER_MAX_WAIT", "", "after how long a daemon that makes way for another version ends background shells that still run (a Go duration; 0, the default: it waits for them)"},
	{FileMentions, "CLAUDE_CODE_DISABLE_FILE_MENTIONS", "`@file` in a prompt only names the file: its content is not sent along (from the environment or your own or managed settings, not a project's)"},
	{ScreenReader, ScreenReaderCC, "`1` starts the TUI for a screen reader ([Accessibility](tui.md#accessibility)), `0` never; wins over the setting `axScreenReader`; Claude Code's own name is read too (not from a project's settings)"},
	{ScreenReaderQuiet, "CLAUDE_AX_STARTUP_QUIET_MS", "with a screen reader: how long the first prompt waits, in ms (default 3000, at most 600000; 0 for no wait)"},
	{"ONLYBASH_MENTION_MAX_FILES", "", "most workspace files the @ picker indexes (default 100000)"},
	{"ONLYBASH_HISTORY_MAX_BYTES", "", "size of ~/.onlybash/history.jsonl past which it is compacted (default 4194304)"},
	{"ONLYBASH_STOP_HOOK_BLOCK_CAP", "CLAUDE_CODE_STOP_HOOK_BLOCK_CAP", "how often in a row a Stop hook may keep a run going (default 8; a tool call resets the count, and a run has at most 50)"},
	{"ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS", "CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS", "time limit in ms for SessionEnd hooks together, and for each without a timeout of its own (default 1500, or the longest timeout in a settings file, at most 60000)"},
	{ToolConcurrency, "CLAUDE_CODE_MAX_TOOL_USE_CONCURRENCY", "most tool calls of one reply that run at once (default 8, in Claude Code no limit; 1 runs every call in order); only calls that read run side by side"},
	{"ONLYBASH_TOOL_CONCURRENCY", "", "the older name of ONLYBASH_MAX_TOOL_USE_CONCURRENCY, which wins"},
	{"ONLYBASH_TOOL_OUTPUT_SPILL_MAX", "", "largest file, in bytes, kept for a command whose output outgrew its tool result (default 67108864); it ends earlier when the disk has less than 512 MB free"},
	{"ONLYBASH_MAX_RETRY_WAIT_MS", "", "most time a model request spends waiting between retries, in ms (default 300000); a provider asking for longer fails at once"},
	{"ONLYBASH_EXTRA_BODY", "CLAUDE_CODE_EXTRA_BODY", "JSON object merged into the top level of every model request body; an effort above `maxEffortLevel` is left out"},
	{"ONLYBASH_MAX_OUTPUT_TOKENS", "CLAUDE_CODE_MAX_OUTPUT_TOKENS", "output token cap per reply (default 128000; a model with a lower limit is retried at it)"},
	{"ONLYBASH_ENABLE_GATEWAY_MODEL_DISCOVERY", "CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY", "turn on discoverModels for the active provider: /model lists <baseUrl>/models"},
	{"ONLYBASH_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS", "CLAUDE_CODE_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS", "timeout of a <baseUrl>/models request in ms (default 4000)"},
	{"ONLYBASH_API_KEY_HELPER_TTL_MS", "CLAUDE_CODE_API_KEY_HELPER_TTL_MS", "how long an apiKeyHelper result is reused, in ms (default 300000)"},
	{"ONLYBASH_CUSTOM_HEADERS_HELPER_TTL_MS", "CLAUDE_CODE_CUSTOM_HEADERS_HELPER_TTL_MS", "how long the headers of customHeadersHelper are used, in ms (default 300000)"},
	{"HTTP_PROXY", "HTTP_PROXY", "proxy for requests to http:// addresses, and to https:// ones when HTTPS_PROXY is not set (docs/network.md)"},
	{"HTTPS_PROXY", "HTTPS_PROXY", "proxy for requests to https:// addresses: http://HOST:PORT or http://USER:PASSWORD@HOST:PORT; lower case works too"},
	{"NO_PROXY", "NO_PROXY", "hosts that are reached without the proxy, separated by commas or spaces; * for all"},
	{"NODE_EXTRA_CA_CERTS", "NODE_EXTRA_CA_CERTS", "PEM file with certificate authorities to trust besides the system's"},
	{"ONLYBASH_CLIENT_CERT", "CLAUDE_CODE_CLIENT_CERT", "PEM file with the client certificate for servers that ask for one; Claude Code's own name is read too"},
	{"ONLYBASH_CLIENT_KEY", "CLAUDE_CODE_CLIENT_KEY", "PEM file with that certificate's private key; Claude Code's own name is read too"},
	{"ONLYBASH_CLIENT_KEY_PASSPHRASE", "CLAUDE_CODE_CLIENT_KEY_PASSPHRASE", "passphrase of an encrypted client key; Claude Code's own name is read too"},

	// Prompt caching and compaction.
	{"DISABLE_PROMPT_CACHING", "DISABLE_PROMPT_CACHING", "send no prompt-caching hints"},
	{"ENABLE_PROMPT_CACHING_1H", "ENABLE_PROMPT_CACHING_1H", "ask for a 1-hour cache lifetime"},
	{"FORCE_PROMPT_CACHING_5M", "FORCE_PROMPT_CACHING_5M", "force the 5-minute cache lifetime (wins over the others)"},
	{"ONLYBASH_PROMPT_CACHE_TTL", "CLAUDE_CODE_PROMPT_CACHE_TTL", "cache lifetime, 5m or 1h"},
	{"DISABLE_AUTO_COMPACT", "DISABLE_AUTO_COMPACT", "no automatic compaction (/compact still works)"},
	{"ONLYBASH_IDLE_COMPACT_MIN_TOKENS", "CLAUDE_CODE_IDLE_COMPACT_MIN_TOKENS", "tokens a conversation must hold to be compacted while you are away (200000; at least 100000)"},
	{"DISABLE_COMPACT", "DISABLE_COMPACT", "no compaction at all, /compact included"},
	{"ONLYBASH_AUTO_COMPACT_WINDOW", "CLAUDE_CODE_AUTO_COMPACT_WINDOW", "context window compaction works against, in tokens (400k, 1m …)"},
	{"ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE", "CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "compact at this percentage of the window (1-100)"},
	{"ONLYBASH_DISABLE_1M_CONTEXT", "CLAUDE_CODE_DISABLE_1M_CONTEXT", "count a model's context window as 200,000 tokens at most, so that compaction starts before that"},
	{"ONLYBASH_DISABLE_FILE_CHECKPOINTING", "CLAUDE_CODE_DISABLE_FILE_CHECKPOINTING", "take no file snapshots, so /rewind restores the conversation only (settings fileSnapshots)"},
	{"ONLYBASH_DISABLE_AUTO_MEMORY", "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "disable loading and saving learned project notes"},

	// Tools.
	{"BASH_DEFAULT_TIMEOUT_MS", "BASH_DEFAULT_TIMEOUT_MS", "bash timeout when the model gives none (default 120000); above 1800000 also the time limit of background commands in runs that nobody attends"},
	{"BASH_MAX_TIMEOUT_MS", "BASH_MAX_TIMEOUT_MS", "longest bash timeout the model may ask for; above 7200000 also the longest time limit of background commands in runs that nobody attends"},
	{"BASH_MAX_OUTPUT_LENGTH", "BASH_MAX_OUTPUT_LENGTH", "characters of bash output kept"},
	{"ONLYBASH_SHELL", "CLAUDE_CODE_SHELL", "shell that runs bash commands (default /bin/sh; Git Bash on Windows)"},
	{"ONLYBASH_SHELL_PREFIX", "CLAUDE_CODE_SHELL_PREFIX", "wrapper command each bash command is passed to, for auditing"},
	{"ONLYBASH_ENV_FILE", "CLAUDE_ENV_FILE", "shell script sourced before each bash command"},
	{SkipCriticalRm, "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS", "in bypass mode, remove the home folder, the disk or the working folder without asking (only from the environment onlybash is started in, never a settings file)"},
	{SkipMountedRm, "CLAUDE_CODE_DISABLE_MOUNTED_DRIVE_RM_PROMPT", "do not ask before removing a mounted drive or a folder at its top (only from the environment onlybash is started in, never a settings file)"},
	{"ONLYBASH_IN_COMMAND", "", "set by OnlyBash for the agent's commands, hooks and MCP servers: an onlybash started there takes no hooks and env from --settings, and approves nothing"},
	{"ONLYBASH_DISABLE_BACKGROUND_TASKS", "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS", "bash never runs in the background, nor does an MCP call; a command is stopped at its timeout"},
	{"ONLYBASH_BASH_EDIT_DIFF", "CLAUDE_CODE_BASH_EDIT_DIFF", "show which files a command changed, in every permission mode (1) or in none (0); goes before `bashEditDiffEnabled`"},
	{"ONLYBASH_AUTO_BACKGROUND_TIMEOUT_MS", "CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS", "a command of the main conversation goes on in the background after this time, in ms, if that is before its timeout (at least 2000; default: at its timeout)"},
	{MCPAllowlistEnv, "CLAUDE_CODE_MCP_ALLOWLIST_ENV", "`1`: MCP servers on this computer get only `PATH`, `HOME`, the language and the like, and their own `env`, and not the whole environment"},
	{"ONLYBASH_MCP_AUTO_BACKGROUND_MS", "CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS", "a call to an MCP server goes on in the background after this time, in ms (default 120000; 0: never)"},
	{"ONLYBASH_PERMISSION_PROMPT_TIMEOUT_MS", "", "-p --permission-prompts host: how long a permission question waits for the answer of the program that runs OnlyBash, in ms, before it is refused (default 600000; 0: no limit)"},
	{"ONLYBASH_PRINT_BG_WAIT_CEILING_MS", "CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS", "-p: how long the run waits for subagents and workflows after its latest answer, in ms, before it stops them (default 600000; 0: no limit)"},
	{"ONLYBASH_DISABLE_WEB_FETCH", "CLAUDE_CODE_DISABLE_WEB_FETCH", "no web_fetch tool"},
	{"ONLYBASH_DISABLE_WORKFLOWS", "CLAUDE_CODE_DISABLE_WORKFLOWS", "no workflow scripts (settings disableWorkflows)"},
	{"ONLYBASH_WORKFLOW_MAX_CONCURRENT_AGENTS", "CLAUDE_CODE_WORKFLOW_MAX_CONCURRENT_AGENTS", "how many agents of a workflow work at once, 1 to 256 (default 16, fewer on a small machine)"},
	{"ONLYBASH_WEBFETCH_CACHE_TTL_MS", "CLAUDE_CODE_WEBFETCH_CACHE_TTL_MS", "how long a fetched page is reused, in ms (default 900000)"},
	{"MCP_TIMEOUT", "MCP_TIMEOUT", "MCP server startup timeout in ms (default 30000); above 60000 also the limit of requests that are no calls"},
	{"MCP_CONNECT_TIMEOUT_MS", "MCP_CONNECT_TIMEOUT_MS", "how long a prompt in the terminal waits for MCP servers that are still starting, in ms (default 5000)"},
	{"MCP_TOOL_TIMEOUT", "MCP_TOOL_TIMEOUT", "MCP tool call timeout in ms; `timeout` in a server's entry goes before it"},
	{"ONLYBASH_MCP_TOOL_IDLE_TIMEOUT", "CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT", "a call to an MCP server ends after this time without an answer or progress, in ms (default 300000, for a server on this machine 1800000; 0: never)"},
	{"ENABLE_TOOL_SEARCH", "ENABLE_TOOL_SEARCH", "when only the names of MCP tools are sent until one is used: `true` (default) always, `false` never, `auto` or `auto:N` when their schemas take 10 (N) percent of the context window ([On-demand tools](skills-and-mcp.md#on-demand-tools))"},
	{"MCP_PROTOCOL_NEGOTIATION", "MCP_PROTOCOL_NEGOTIATION", "legacy: do not ask MCP servers for revision 2026-07-28; auto: also ask again those that did not answer"},
	{"MCP_SDK_GENERATION", "MCP_SDK_GENERATION", "v1: every MCP server gets the handshake from before revision 2026-07-28 (the sign-in checks stay)"},
	{"MCP_CLIENT_SECRET", "MCP_CLIENT_SECRET", "the client secret for `onlybash mcp add --client-secret`, instead of asking for it"},
	{"MCP_OAUTH_CALLBACK_PORT", "MCP_OAUTH_CALLBACK_PORT", "the port for `onlybash mcp add --client-id` without `--callback-port`"},
	{"MAX_MCP_OUTPUT_TOKENS", "MAX_MCP_OUTPUT_TOKENS", "MCP tool output cap in tokens (default 25000)"},

	// Agents.
	{"ONLYBASH_MAX_TURNS", "CLAUDE_CODE_MAX_TURNS", "cap on model turns per task"},
	{"ONLYBASH_MAX_SUBAGENT_SPAWN_DEPTH", "CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH", "subagent nesting allowed (default 3)"},
	{MaxSubagents, "CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS", "how many [subagents](agents.md#how-many-at-once) of one conversation may run at once (default 64, with 4 GB of memory or less 32); workflows and teammates do not count"},
	{"ONLYBASH_EXPERIMENTAL_AGENT_TEAMS", "CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS", "agent teams: a conversation and its agents share one task list (default off)"},
	{SubagentModel, "CLAUDE_CODE_SUBAGENT_MODEL", "model for subagents when neither the call nor the agent file [names one](agents.md#model) (default: the parent's), except the built-in Explore and Plan"},
	{SubagentModelForce, "CLAUDE_CODE_SUBAGENT_MODEL_FORCE", "`1` runs every subagent, teammate and workflow agent on `ONLYBASH_SUBAGENT_MODEL`, or without it on the conversation's model, whatever the call or the file names"},
	{SubagentEffort, "CLAUDE_CODE_SUBAGENT_EFFORT", "reasoning effort of subagents and workflow agents when nothing else names one: `low`, `medium`, `high`, `xhigh`, `max` or [a level of your own](configuration.md#a-level-of-your-own) (default: the conversation's, on the same model)"},
	{NoExplorePlan, "CLAUDE_CODE_DISABLE_EXPLORE_PLAN_AGENTS", "set to 1 to remove the built-in [subagents](agents.md#built-in) Explore and Plan"},

	// Files, updates, logs.
	{"ONLYBASH_CONFIG_DIR", "CLAUDE_CONFIG_DIR", "per-user directory (default ~/.onlybash); ONLYBASH_HOME wins"},
	{ResumeHintCommand, "CLAUDE_CODE_RESUME_HINT_COMMAND", "for a script that starts OnlyBash: the name to print instead of `onlybash` in `Resume this session with:` (letters, digits, `-` and `_`; not from a settings file)"},
	{"DEBUG", "DEBUG", "debug logging (when ONLYBASH_LOG_LEVEL is unset)"},
	{"DISABLE_AUTOUPDATER", "DISABLE_AUTOUPDATER", "no automatic updates (OnlyBash never updates by itself; accepted)"},
	{"DISABLE_UPDATES", "DISABLE_UPDATES", "onlybash update refuses to install (--check still works)"},
	{"DISABLE_TELEMETRY", "DISABLE_TELEMETRY", "accepted: OnlyBash sends its makers nothing. It does not stop an [export to your own collector](monitoring.md), as in Claude Code"},
	{"DO_NOT_TRACK", "DO_NOT_TRACK", "same as DISABLE_TELEMETRY"},
	{EnableTelemetry, "CLAUDE_CODE_ENABLE_TELEMETRY", "`1` turns on the [export of usage metrics and events](monitoring.md) to a collector of your own (OpenTelemetry); without it none of the `OTEL_*` variables does anything"},
	{"OTEL_METRICS_EXPORTER", "OTEL_METRICS_EXPORTER", "`otlp` sends metrics, `none` or unset does not; `prometheus` and `console` do not exist here"},
	{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT", "the collector's address for OTLP over HTTP; `/v1/metrics` and `/v1/logs` are added (default `http://localhost:4318`)"},
	{"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "the whole address for metrics; nothing is added"},
	{"OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_EXPORTER_OTLP_PROTOCOL", "`http/protobuf` (default) or `http/json`; with `grpc` nothing is sent"},
	{"OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "the same for metrics only"},
	{"OTEL_EXPORTER_OTLP_HEADERS", "OTEL_EXPORTER_OTLP_HEADERS", "headers for the collector, `name=value,name=value`, such as `Authorization=Bearer KEY`; never shown and not given to commands, hooks and MCP servers"},
	{"OTEL_EXPORTER_OTLP_METRICS_HEADERS", "OTEL_EXPORTER_OTLP_METRICS_HEADERS", "more headers, for metrics only"},
	{"OTEL_EXPORTER_OTLP_TIMEOUT", "OTEL_EXPORTER_OTLP_TIMEOUT", "how long one export may take, in ms (default 10000); `OTEL_EXPORTER_OTLP_METRICS_TIMEOUT` for metrics only"},
	{"OTEL_EXPORTER_OTLP_COMPRESSION", "OTEL_EXPORTER_OTLP_COMPRESSION", "`gzip` compresses what is sent (default `none`); `OTEL_EXPORTER_OTLP_METRICS_COMPRESSION` for metrics only"},
	{"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "`delta` (default) sends what is new since the last export, `cumulative` totals since the daemon started"},
	{"OTEL_METRIC_EXPORT_INTERVAL", "OTEL_METRIC_EXPORT_INTERVAL", "ms between two exports of metrics (default 60000)"},
	{"ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS", "CLAUDE_CODE_OTEL_SHUTDOWN_TIMEOUT_MS", "how long the end of the daemon may wait for the last export, in ms (default 2000)"},
	{"OTEL_SERVICE_NAME", "OTEL_SERVICE_NAME", "`service.name` of what is sent (default `onlybash`)"},
	{"OTEL_RESOURCE_ATTRIBUTES", "OTEL_RESOURCE_ATTRIBUTES", "attributes of your own, `team=core,cost_center=eng-1`"},
	{"OTEL_LOG_TOOL_DETAILS", "OTEL_LOG_TOOL_DETAILS", "`1` sends commands, tool arguments, errors and the names of your MCP servers, their tools and your own subagents in the export"},
	{"OTEL_LOGS_EXPORTER", "OTEL_LOGS_EXPORTER", "`otlp` sends events, `none` or unset does not"},
	{"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "the whole address for events; nothing is added"},
	{"OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "`OTEL_EXPORTER_OTLP_PROTOCOL` for events only"},
	{"OTEL_EXPORTER_OTLP_LOGS_HEADERS", "OTEL_EXPORTER_OTLP_LOGS_HEADERS", "more headers, for events only"},
	{"OTEL_LOGS_EXPORT_INTERVAL", "OTEL_LOGS_EXPORT_INTERVAL", "ms between two exports of events (default 5000)"},
	{"OTEL_LOG_USER_PROMPTS", "OTEL_LOG_USER_PROMPTS", "`1` sends the text of your prompts, and of the answers unless the next one says no"},
	{"OTEL_LOG_ASSISTANT_RESPONSES", "OTEL_LOG_ASSISTANT_RESPONSES", "`1` sends the text of answers, `0` does not even with `OTEL_LOG_USER_PROMPTS`"},
	{"ONLYBASH_OTEL_CONTENT_MAX_LENGTH", "CLAUDE_CODE_OTEL_CONTENT_MAX_LENGTH", "the longest text in an event, in UTF-16 units (default 61440)"},
	{"OTEL_METRICS_INCLUDE_SESSION_ID", "OTEL_METRICS_INCLUDE_SESSION_ID", "`false` leaves out `session.id`"},
	{"OTEL_METRICS_INCLUDE_VERSION", "OTEL_METRICS_INCLUDE_VERSION", "`true` adds `app.version`"},
	{"OTEL_METRICS_INCLUDE_ENTRYPOINT", "OTEL_METRICS_INCLUDE_ENTRYPOINT", "`true` adds `app.entrypoint`: `cli`, or `sdk-cli` for `-p` and the API"},
	{"OTEL_METRICS_INCLUDE_RESOURCE_ATTRIBUTES", "OTEL_METRICS_INCLUDE_RESOURCE_ATTRIBUTES", "`false` keeps `OTEL_RESOURCE_ATTRIBUTES` off the single numbers"},
	{"DISABLE_ERROR_REPORTING", "DISABLE_ERROR_REPORTING", "no error reporting (OnlyBash sends none; accepted)"},
	{"ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "do not ask gh for the branch's pull request (the footer and --from-pr)"},
	{"FORCE_HYPERLINK", "FORCE_HYPERLINK", "`1`: owner/repo#123 in an answer is a link in any terminal; `0`: no links, also not the pull request in the footer; unset: links where the terminal is known to show them"},
	{"DISABLE_COST_WARNINGS", "DISABLE_COST_WARNINGS", "no cost warnings (OnlyBash shows none; accepted)"},

	// OnlyBash's own.
	{"ONLYBASH_HOME", "", "per-user directory (default ~/.onlybash)"},
	{"ONLYBASH_PROVIDER", "", "active provider (a key of providers, or an alias)"},
	{"ONLYBASH_MODEL", "", "model for new agents"},
	{"ONLYBASH_API_KEY", "", "key for the active provider"},
	{"ONLYBASH_BASE_URL", "", "base URL for the active provider"},
	{"ONLYBASH_SERVER", "", "OnlyBash API URL to use instead of the per-user daemon"},
	{"ONLYBASH_LOGIN_TOKEN", "", "login of your OnlyBash account for scripts and CI, from `onlybash setup-token`; no command gets it"},
	{"ONLYBASH_API_TOKEN", "", "bearer token for the API"},
	{"ONLYBASH_API_ADDR", "", "listen address of `onlybash server`"},
	{"ONLYBASH_DATA_DIR", "", "where sessions and state are kept"},
	{"ONLYBASH_SOCKET_DIR", "", "folder of the session control sockets (default `$XDG_RUNTIME_DIR/onlybash`, else `/tmp/onlybash-socks-<uid>`; docs/control-socket.md)"},
	{"ONLYBASH_CONTROL_SOCKETS", "", "`0` stops the daemon opening a control socket per session"},
	{"ONLYBASH_REFUSE_REMOTE_SPAWN", "", "this server refuses sessions other hosts ask it to start (settings `acceptRemoteSpawn: false` does the same)"},
	{"ONLYBASH_REMOTE_IDLE_MS", "", "an SSH host's tunnel closes after this many milliseconds unused once no mirrored session is left (default 900000, 15 minutes; PRD-013)"},
	{"ONLYBASH_DISABLE_SPAWN_SESSIONS", "", "no spawn_session or session_status tools (settings `spawnSessions: false` does the same)"},
	{"ONLYBASH_MSG_FROM", "", "sender name `onlybash msg` gives (default \"a script\")"},
	{"ONLYBASH_MODE", "", "initial autonomy mode (guided|adaptive|autonomous)"},
	{"ONLYBASH_EXECUTOR", "", "local or docker"},
	{"ONLYBASH_SANDBOX_IMAGE", "", "docker executor image"},
	{"ONLYBASH_SANDBOX_NETWORK", "", "network access for commands (docker executor or sandbox; also relaxes auto mode's network check)"},
	{"ONLYBASH_SANDBOX_CPUS", "", "docker executor CPUs"},
	{"ONLYBASH_SANDBOX_MEMORY", "", "docker executor memory"},
	{"ONLYBASH_TRANSPORT", "", "memory or nats"},
	{"ONLYBASH_NATS_URL", "", "NATS URL"},
	{"ONLYBASH_FABRIC_KEYS", "", "cluster keys that sign and verify fabric envelopes: `key_id=base64` pairs, comma-separated, the signing key first (PRD-014; required on NATS for the inbox consumers)"},
	{"ONLYBASH_FABRIC_ACCEPT_SPAWN", "", "`1` lets other machines start sessions here through the fabric (settings `fabric.acceptSpawn`; default off)"},
	{"ONLYBASH_DB_URL", "", "Postgres URL (default: in memory)"},
	{"ONLYBASH_DB_CONNECTIONS", "", "most connections one server opens to Postgres (default 16)"},
	{"ONLYBASH_LOG_LEVEL", "", "debug, info, warn or error"},
	{"ONLYBASH_LOG_FORMAT", "", "json or text"},
	{"ONLYBASH_LEASE_TTL", "", "session lease lifetime (default 30s)"},
	{"ONLYBASH_MACHINE_ID", "", "machine id (default: hostname)"},
	{"ONLYBASH_AUTOCOMPACT_TOKENS", "", "auto-compaction threshold in tokens (0 or off: none)"},
	{"ONLYBASH_COMPACT_METHOD", "", "`text` or `warm`: how automatic compaction asks for the summary (setting `compactMethod`)"},
	{"ONLYBASH_COMPACT_KEEP_TOKENS", "", "tokens of the newest messages a compaction keeps word for word (setting `compactKeepTokens`; default 0)"},
	{"ONLYBASH_DISABLE_PROMPT_CACHING", "", "same as DISABLE_PROMPT_CACHING"},
	{"ONLYBASH_MANAGED_SETTINGS", "", "path of the managed settings file"},
}

// ByClaudeCode maps Claude Code's names to the variable OnlyBash reads.
func ByClaudeCode() map[string]Var {
	out := map[string]Var{}
	for _, v := range Vars {
		if v.ClaudeCode != "" {
			out[v.ClaudeCode] = v
		}
	}
	return out
}

// notApplicable explains, by name prefix, why a Claude Code variable has no
// OnlyBash counterpart. The longest matching prefix wins.
var notApplicable = map[string]string{
	"ANTHROPIC_BEDROCK":                          "Bedrock's Mantle endpoint is not offered; the InvokeModel API is",
	"ANTHROPIC_AWS":                              "Claude Platform on AWS is not offered",
	"ANTHROPIC_GOOGLE_CLOUD":                     "Google Cloud hosting is not offered",
	"ANTHROPIC_DEFAULT_":                         "a label for Claude Code's own model menu; OnlyBash lists the provider's models",
	"ANTHROPIC_SMALL_FAST":                       "no separate small model",
	"ANTHROPIC_CUSTOM_MODEL_OPTION":              "the /model list comes from <baseUrl>/models (discoverModels) or settings",
	"ANTHROPIC_FEDERATION":                       "claude.ai organisation sign-in is not used",
	"ANTHROPIC_ORGANIZATION":                     "claude.ai organisation sign-in is not used",
	"ANTHROPIC_WORKSPACE":                        "claude.ai organisation sign-in is not used",
	"ANTHROPIC_PROFILE":                          "claude.ai organisation sign-in is not used",
	"OTEL_":                                      "not part of OnlyBash's [OpenTelemetry export](monitoring.md)",
	"CLAUDE_CODE_OTEL":                           "not part of OnlyBash's [OpenTelemetry export](monitoring.md)",
	"BETA_TRACING":                               "OnlyBash exports no traces",
	"ENABLE_BETA_TRACING":                        "OnlyBash exports no traces",
	"CLAUDE_CODE_PLUGIN":                         "plugins live under ONLYBASH_HOME/plugins and update only when you ask (docs/plugins.md)",
	"FORCE_AUTOUPDATE_PLUGINS":                   "plugins never update by themselves",
	"CLAUDE_CODE_SYNC_PLUGIN":                    "plugins are never installed without a person",
	"CLAUDE_CODE_IDE":                            "no IDE integration",
	"CLAUDE_CODE_AUTO_CONNECT_IDE":               "no IDE integration",
	"CLAUDE_CODE_OAUTH":                          "claude.ai sign-in is not used (onlybash auth login)",
	"CLAUDE_CODE_SYNC_SKILLS":                    "claude.ai skills are not synced",
	"ENABLE_CLAUDEAI_MCP_SERVERS":                "claude.ai connectors are not used",
	"CLAUDE_CODE_USE_":                           "Bedrock/Vertex/Foundry/Mantle/PowerShell switches: choose a provider in settings instead",
	"CLAUDE_CODE_SKIP_":                          "cloud-provider and Claude-account checks OnlyBash does not make",
	"CLAUDE_CODE_ARTIFACT":                       "no claude.ai artifacts",
	"CLAUDE_CODE_REMOTE":                         "no cloud sessions",
	"CLAUDE_REMOTE_CONTROL":                      "no Remote Control",
	"CLAUDE_CODE_DISABLE_":                       "a Claude Code feature OnlyBash does not have, or terminal behaviour of its own UI",
	"CLAUDE_CODE_ENABLE_":                        "a Claude Code feature OnlyBash does not have",
	"CLAUDE_CODE_EXPERIMENTAL":                   "a Claude Code experiment",
	"CLAUDE_CODE_DISABLE_BUNDLED_SKILLS":         "use the setting disableBundledSkills",
	"CLAUDE_CODE_DISABLE_CLAUDE_MDS":             "use the setting claudeMdExcludes, or --safe-mode",
	"DISABLE_DOCTOR_COMMAND":                     "/doctor is always there",
	"CLAUDE_CODE_FORCE_":                         "terminal behaviour of Claude Code's own UI",
	"CLAUDE_AX":                                  "fine tuning of Claude Code's own screen reader mode",
	"CLAUDE_CODE_ACCESSIBILITY":                  "no terminal cursor for screen magnifiers in the full-screen view",
	"MCP_":                                       "MCP connection batching, caching and OAuth of Claude Code's client",
	"CLAUDE_CODE_MCP":                            "MCP connection details of Claude Code's client",
	"CLAUDE_CODE_RESUME":                         "Agent SDK resume behaviour",
	"CLAUDE_CODE_RETRY_WATCHDOG":                 "retry watchdog for unattended Claude sessions (see ONLYBASH_MAX_RETRIES)",
	"CLAUDE_CODE_OVERLOADED":                     "Anthropic 529 backoff tuning (see ONLYBASH_MAX_RETRIES)",
	"CLAUDE_CODE_WORKFLOW":                       "no fine tuning of workflows",
	"CLAUDE_CODE_SUBAGENT_":                      "subagent settings OnlyBash does not have (see ONLYBASH_SUBAGENT_MODEL)",
	"CLAUDE_CODE_GLOB":                           "OnlyBash searches with bash (rg, grep, find)",
	"USE_BUILTIN_RIPGREP":                        "OnlyBash searches with the system's tools",
	"DISABLE_PROMPT_CACHING_":                    "per Claude model family; use DISABLE_PROMPT_CACHING",
	"DISABLE_":                                   "switches off something OnlyBash does not have",
	"ENABLE_PROMPT_CACHING_1H_BEDROCK":           "deprecated in Claude Code",
	"SLASH_COMMAND_TOOL_CHAR_BUDGET":             "the list of skills has a fixed limit of 16,000 characters",
	"TASK_MAX_OUTPUT_LENGTH":                     "removed in Claude Code",
	"IS_DEMO":                                    "no demo mode",
	"CLAUDECODE":                                 "set by Claude Code for its own commands",
	"CLAUDE_CODE_SESSION_ID":                     "set by Claude Code for its own commands",
	"CLAUDE_CODE_MESSAGING":                      "set by Claude Code for its own commands",
	"CLAUDE_JOB_DIR":                             "set by Claude Code for its own commands",
	"CLAUDE_PID":                                 "set by Claude Code for its own commands",
	"CLAUDE_EFFORT":                              "set by Claude Code for its own commands",
	"CLAUDE_CODE_CHILD_SESSION":                  "set by Claude Code for its own commands",
	"CLAUDE_CODE_BRIDGE_SESSION_ID":              "set by Claude Code for its own commands",
	"CLAUDE_AGENT_SDK":                           "Agent SDK behaviour",
	"CCR_":                                       "Claude Code internals",
	"CLAUDE_ENABLE_":                             "streaming watchdogs of Claude Code's client (see API_TIMEOUT_MS)",
	"CLAUDE_STREAM":                              "streaming watchdogs of Claude Code's client (see API_TIMEOUT_MS)",
	"CLAUDE_BYTE_STREAM":                         "streaming watchdogs of Claude Code's client (see API_TIMEOUT_MS)",
	"API_FORCE_IDLE_TIMEOUT":                     "streaming watchdogs of Claude Code's client (see API_TIMEOUT_MS)",
	"CLAUDE_CODE_CONNECT_TIMEOUT_MS":             "a no-op in Claude Code",
	"CLAUDE_CODE_ALWAYS_ENABLE_EFFORT":           "a model OnlyBash does not know gets the level as it is",
	"CLAUDE_CODE_MAX_CONTEXT_TOKENS":             "the context bar measures against the auto-compact window (ONLYBASH_AUTO_COMPACT_WINDOW)",
	"CLAUDE_CODE_MAX_WEB_SEARCHES":               "web searches are not capped per session",
	"CLAUDE_CODE_WEB_SEARCH":                     "web searches are not capped per session",
	"CLAUDE_CODE_WEBFETCH_DEADLINE_MS":           "web_fetch has a fixed 30 s timeout",
	"CLAUDE_CODE_WEBFETCH_SILENCE_MS":            "web_fetch has a fixed 30 s timeout",
	"CLAUDE_CODE_MAX_SUBAGENTS":                  "removed in Claude Code",
	"CLAUDE_CODE_MAX_MCP_DESCRIPTION":            "MCP descriptions are sent whole",
	"CLAUDE_CODE_FILE_READ_MAX":                  "the read tool is capped by the run's max_tool_output",
	"CLAUDE_CODE_TOOL_MEMORY":                    "use the docker executor's ONLYBASH_SANDBOX_MEMORY",
	"CLAUDE_BASH_MAINTAIN_PROJECT":               "each bash call starts in the project folder",
	"CLAUDE_CODE_CERT_STORE":                     "Go uses the system certificate store",
	"CLAUDE_CODE_DEBUG":                          "see ONLYBASH_LOG_LEVEL and `onlybash logs`",
	"CLAUDE_CODE_PROCESS_WRAPPER":                "see ONLYBASH_SHELL_PREFIX",
	"CLAUDE_CODE_TMPDIR":                         "Go uses TMPDIR",
	"CLAUDE_CODE_SUBPROCESS_ENV_SCRUB":           "always on for the agent's commands (docs/configuration.md, What commands see of your environment)",
	"CLAUDE_CODE_SKIP_PROMPT_HISTORY":            "use --no-session-persistence with -p, or the setting cleanupPeriodDays",
	"CLAUDE_CODE_GOAL_CHECKIN":                   "/goal checks after every turn",
	"CLAUDE_CODE_AUTO_MODE":                      "the judge of auto mode is a model of your provider",
	"CLAUDE_CODE_SUBAGENT_PROMPT_CACHE":          "one cache lifetime for all requests",
	"CLAUDE_CODE_EMIT_SESSION_STATE":             "Agent SDK behaviour",
	"CLAUDE_CODE_STARTUP_FAILURE":                "Agent SDK behaviour",
	"CLAUDE_CODE_TRANSCRIPT_LOCAL_GC":            "Agent SDK behaviour",
	"CLAUDE_CODE_PROJECT_DIR_NAME":               "sessions are kept under ONLYBASH_DATA_DIR",
	"CLAUDE_CODE_CONFIG_LOCK_WAIT":               "Claude Code internals",
	"CLAUDE_CLIENT_PRESENCE_FILE":                "Claude Code internals",
	"CLAUDE_CODE_AUTOMOUNT_ROOTS":                "Claude Code internals",
	"CLAUDE_ASYNC_AGENT_STALL":                   "Claude Code internals",
	"CLAUDE_AUTO_BACKGROUND_TASKS":               "commands move to the background with ctrl+b or run_in_background",
	"CLAUDE_CODE_BG_TASKS":                       "background shells are reported in the footer",
	"CLAUDE_CODE_ATTRIBUTION":                    "OnlyBash adds no attribution headers",
	"CLAUDE_CODE_PROXY_RESOLVES_HOSTS":           "Go's proxy support resolves through the proxy already",
	"CLAUDE_CODE_PROPAGATE_TRACEPARENT":          "no tracing",
	"CLAUDE_CODE_PROVIDER_MANAGED":               "use managed-settings.json",
	"CLAUDE_CODE_GATEWAY_HINT":                   "OnlyBash sends no gateway hint headers",
	"CLAUDE_CODE_GZIP_REQUEST":                   "requests are not compressed",
	"CLAUDE_CODE_NONSTREAMING":                   "see ONLYBASH_MAX_RETRIES",
	"CLAUDE_CODE_FORK_SUBAGENT":                  "subagents start fresh; /subtask gives one the conversation",
	"CLAUDE_CODE_TASK_LIST":                      "the list of an agent team belongs to its conversation",
	"CLAUDE_CODE_LOOP":                           "/loop runs while the conversation is open",
	"CLAUDE_CODE_WORKER_CHECKIN":                 "background agents report when they finish",
	"CLAUDE_CODE_WARN_":                          "no resource warnings",
	"CLAUDE_CODE_YOU_SHOULD_KNOW":                "Claude Code mods",
	"CLAUDE_CODE_SIMPLE":                         "OnlyBash has one system prompt",
	"CLAUDE_CODE_SCRIPT_CAPS":                    "no script caps",
	"CLAUDE_CODE_SEND_FEEDBACK":                  "no feedback drafts",
	"CLAUDE_CODE_STRICT_INLINE":                  "dangerous removals always ask (docs/configuration.md)",
	"CLAUDE_CODE_EXIT_AFTER_STOP":                "Agent SDK behaviour",
	"CLAUDE_CODE_FULL_SIGN_IN":                   "claude.ai sign-in is not used",
	"CLAUDE_CODE_GIT_BASH_PATH":                  "see ONLYBASH_SHELL",
	"CLAUDE_CODE_POWERSHELL":                     "no PowerShell tool; a PowerShell hook runs with Bypass",
	"CLAUDE_CODE_HIDE_CWD":                       "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_NATIVE_CURSOR":                  "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_NEW_INIT":                       "/init has one form",
	"CLAUDE_CODE_NONBLOCKING_STDOUT":             "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_NO_FLICKER":                     "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_PACKAGE_MANAGER":                "update with onlybash update",
	"CLAUDE_CODE_PERFORCE":                       "no Perforce mode",
	"CLAUDE_CODE_TMUX_TRUECOLOR":                 "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_USER_DIALOG":                    "dialogs wait for the user",
	"CLAUDE_CODE_ALT_SCREEN":                     "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_BS_AS_CTRL":                     "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_ADDITIONAL_DIRECTORIES":         "use permissions.additionalDirectories",
	"ANTHROPIC_CONFIG_DIR":                       "no Anthropic profiles",
	"CLAUDE_CODE_AUTO_BACKGROUND_WORKER_CHECKIN": "removed in Claude Code",
	"CLAUDE_CODE_DIM_BEHIND_DIALOGS":             "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_DISABLE_EARLY_KEY_GUARD":        "no mods, whose panes this is about",
	"CLAUDE_CODE_DISABLE_IN_PROCESS_SHELL_READS": "every command runs in the shell, on Windows too",
	"CLAUDE_CODE_DISABLE_LOOPED_CROSS_CERT_DROP": "Go builds the chain of certificates; OnlyBash drops none of the system's",
	"CLAUDE_CODE_DISABLE_NESTED_SESSION_ID":      "no self-hosted runners",
	"CLAUDE_CODE_DROP_UNAVAILABLE_DEFERRED_TOOL": "a deferred call whose tool is gone is kept; a prompt drops it",
	"CLAUDE_CODE_EMIT_STARTUP_TIMING":            "Agent SDK behaviour",
	"CLAUDE_CODE_ENABLE_DEPRECATED_ADVISOR":      "no advisor tool",
	"CLAUDE_CODE_EXPERIMENTAL_MCP_EVENTS":        "no MCP events",
	"CLAUDE_CODE_IMAGE_THUMBNAILS":               "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_MCP_TOOL_DISCOVERY":             "MCP servers are not told that tools are loaded by name",
	"CLAUDE_CODE_NEW_PAINTER":                    "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_NEW_RENDERER":                   "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_NEW_VIRTUAL_LIST":               "terminal behaviour of Claude Code's own UI",
	"CLAUDE_CODE_RESTORE_CONFIG_FROM_BACKUP":     "there is no ~/.claude.json; a damaged settings file is an error that names it",
	"CLAUDE_CODE_SHOW_HIDDEN_CHARACTERS":         "hidden characters are shown as codes where you approve something; this cannot be switched",
	"CLAUDE_CODE_WEB_SEARCH_MODEL":               "no model runs searches: web_search asks a search engine (docs/web-tools.md)",
	"CLAUDE_GATEWAY_KEY_EXCHANGES":               "no Claude apps gateway",
}

// WhyNot explains why a Claude Code variable has no OnlyBash counterpart.
func WhyNot(ccName string) string {
	best := ""
	for p := range notApplicable {
		if strings.HasPrefix(ccName, p) && len(p) > len(best) {
			best = p
		}
	}
	if best == "" {
		return "a Claude Code feature OnlyBash does not have"
	}
	return notApplicable[best]
}

// Names returns the variables' names, sorted.
func Names() []string {
	out := make([]string, len(Vars))
	for i, v := range Vars {
		out[i] = v.Name
	}
	sort.Strings(out)
	return out
}
