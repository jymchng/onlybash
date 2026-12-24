# Claude Code: features OnlyBash could still adopt

## 1. What it is, version, sources

Claude Code is Anthropic's proprietary coding agent (terminal, IDE, desktop, cloud). There is no open-source licence to
reuse: everything below is behaviour described in our own words from public documentation. No product code was read.

- Studied: installed `claude --version` = 2.1.355; the changelog's newest entry is also 2.1.355 (22 Dec 2026).
  Only `--version` and `--help` were run.
- Date: 2026-12-22. OnlyBash at commit 3c1a45e.
- Documentation base: `https://code.claude.com/docs/en/` (written `DOC/` below). Each page is also served as Markdown at `<page>.md`.
- Earlier OnlyBash research, not repeated here: `research/claude-code-agent-ux`, `-cli`, `-settings`.

Marks: **[V]** = read in the vendor's documentation or changelog. That confirms the documented behaviour, not that it was
observed running. **[R]** = second-hand. **[P]** = a proposal or judgement of ours. **[T]** = a small experiment we ran.
Every section 3 heading carries its source, and its content is [V] unless marked otherwise.

Pages downloaded but not studied, so nothing is claimed from them: channels, routines, cross-session messaging,
worktrees, auto-mode configuration, plugin evals, prompt caching, mod events, MCP tool search details.
The `settings-reference` sandbox section and the auto-mode classifier section were read in part.

## 2. Distinctive features

| Feature | In short | Source |
|---|---|---|
| Hooks | User programs run at 35 lifecycle events; can block, rewrite, approve or add context | DOC/hooks |
| File checkpoints | `/rewind` can restore files, conversation or both | DOC/checkpointing |
| Sandboxed shell | OS-level file and network limits around each command | DOC/sandboxing, DOC/sandbox-reference |
| Agent definition files | Markdown subagents with their own prompt, tools, model and limits | DOC/sub-agents |
| Monitor | Each output line of a background command becomes an event for the model | DOC/tools-reference#monitor-tool |
| Session schedule | `/loop`, cron tools, self-paced wake-ups | DOC/scheduled-tasks |
| Path-scoped rules | Instruction files loaded only when matching files are touched | DOC/memory |
| Skill extras | Shell output injected into a skill; run a skill in a subagent | DOC/skills |
| Plugins, mods | Packages of the above; in-process JS that can also draw UI | DOC/plugins/components, DOC/plugins/mods/overview |
| Dynamic workflows, Code Mode | Model-written JS that orchestrates agents or tools | DOC/workflows, DOC/code-mode |
| Output styles | Selectable changes to the system prompt | DOC/output-styles |
| Auto-mode classifier | A second model reviews actions the rules do not settle | DOC/permission-modes |
| Advisor | A stronger model consulted mid-task. Deprecated: it is being switched off in January 2027 | DOC/advisor |

## 3. Mechanics

### 3.1 Hooks (DOC/hooks)

**Configuration**

```json
{"hooks": {"PreToolUse": [{"matcher": "Bash",
  "hooks": [{"type": "command", "if": "Bash(git *)", "command": "./check.sh", "timeout": 30}]}]}}
```

- Sources: user, project, local and managed settings, plugins, skill frontmatter, subagent frontmatter. They add up rather
  than override. The same handler listed in several files runs once.
- Off switches: `disableAllHooks`; managed `allowManagedHooksOnly`. `/hooks` is a read-only viewer. Edits are picked up live.
- Hooks also run inside subagents; the input then has `agent_id` and `agent_type`.

**Events (35)**

| Group | Events |
|---|---|
| Session | SessionStart, Setup, SessionEnd, InstructionsLoaded, ConfigChange, CwdChanged, DirectoryAdded, FileChanged |
| Prompt | UserPromptSubmit, UserPromptExpansion, PreSkillShellCommand |
| Tools | PreToolUse, PermissionRequest, PermissionDenied, PostToolUse, PostToolUseFailure, PostToolBatch |
| Turn | Stop, StopFailure, Interrupt, Notification, MessageDisplay |
| Agents, tasks | SubagentStart, SubagentStop, TaskCreated, TaskCompleted, TeammateIdle |
| Other | PreCompact, PostCompact, PreModelSwitch, PostModelSwitch, WorktreeCreate, WorktreeRemove, Elicitation, ElicitationResult |

**Matcher.** Empty, omitted or `*` matches all. A value made only of letters, digits, `_`, `-`, space, `,` and `|` is an
exact name or list. Anything else is an unanchored JavaScript regular expression. What it is compared with depends on the
event: tool name; SessionStart source (`startup|resume|clear|compact|fork`); compaction trigger (`manual|auto`); subagent
type; error type; notification type. Some events, such as UserPromptSubmit and Stop, take no matcher.

**Handler types**

| Type | Main fields | Notes |
|---|---|---|
| `command` | `command`, `args`, `async`, `asyncRewake`, `shell`, `onFailure` | With `args` there is no shell |
| `http` | `url`, `headers`, `allowedEnvVars`, `onFailure` | POSTs the JSON; only listed variables expand in headers |
| `mcp_tool` | `server`, `tool`, `input` | `${tool_input.x}` placeholders |
| `prompt` | `prompt`, `model` | A model answers `{"ok": bool, "reason": ...}` |
| `agent` | as `prompt` | Experimental; up to 50 turns |

Common fields: `if` (one permission rule, tool events only), `timeout` in seconds, `statusMessage`. `if` is best effort:
if the command cannot be parsed, the hook runs. All matching hooks run in parallel.

**Input on stdin**

- Common: `session_id`, `prompt_id`, `transcript_path`, `cwd`, `permission_mode`, `model`, `hook_event_name`.
- PreToolUse adds `tool_name`, `tool_input`, `tool_use_id`. PostToolUse also adds `tool_response`, `duration_ms`.
- UserPromptSubmit adds `prompt`. SessionStart adds `source`. PreCompact adds `trigger`, `custom_instructions`.
- Stop adds `stop_hook_active`, `last_assistant_message`, `background_tasks`. StopFailure adds `error`, `error_details`.

**Exit codes**

| Exit | Effect |
|---|---|
| 0 | Success. Stdout is parsed if it is exactly one JSON object |
| 2 | Block, with stderr as the reason. Overrides an "allow" in the JSON |
| other | Non-blocking error; the action goes ahead unless `onFailure` is `"block"` |

- Exit 2 stops a tool call, prompt or compaction. On Stop and SubagentStop it makes the agent continue. On PostToolUse the
  tool has already run, so stderr is only shown to the model. On Notification and SessionEnd it has no effect.
- Plain stdout becomes context on SessionStart and UserPromptSubmit, and compaction instructions on PreCompact.

**JSON output**

- Any event: `continue: false` with `stopReason` ends the turn; `systemMessage` is shown to the user.
- Many events: `decision: "block"` with `reason`; `hookSpecificOutput.additionalContext`.
- PreToolUse: `permissionDecision` = `allow|deny|ask|defer`, `permissionDecisionReason`, `updatedInput` (replaces the whole
  input, and rules are checked again). Several hooks combine as deny > defer > ask > allow. **Deny and ask rules still apply
  whatever a hook returns.**
- `defer` ends a `-p` run with `stop_reason: "tool_deferred"` and the pending call, for a later resume.
- PermissionRequest: `decision` with `behavior`, `updatedInput`, `updatedPermissions`, `message`, `interrupt`.
- PostToolUse: `updatedToolOutput`. SessionStart: `initialUserMessage`, `sessionTitle`, `watchPaths`, and a `CLAUDE_ENV_FILE`
  whose exports persist for later shell commands.
- Each string is capped at 10,000 characters. Longer text goes to a file, and the model gets the path and a 2,000-character preview.

**Timeouts and failure**

| Case | Default |
|---|---|
| command, http, mcp_tool | 600 s (30 s on UserPromptSubmit, Interrupt and model switches; 10 s on MessageDisplay) |
| prompt / agent | 30 s / 60 s |
| SessionEnd | 1.5 s in total; a per-hook `timeout` raises it, up to 60 s |

- A timeout is "no decision", so the default is fail-open. `onFailure: "block"` (2.1.295 for command and HTTP hooks; added
  later for `mcp_tool`, DOC/changelog) makes it fail closed. It does not apply to Stop, SubagentStop or async hooks.
- A Stop hook may force at most 8 continuations in a row. A tool call resets the count.

**Security**

- Hooks run with the user's rights, outside the sandbox.
- Interactive sessions hold back settings hooks until the folder is trusted. **`-p` and SDK runs treat the folder as
  trusted, so a repository's hooks run there.** OnlyBash should not copy that.
- The documentation recommends permission rules, not hooks, for hard enforcement.

### 3.2 File checkpoints (DOC/checkpointing)

- Every prompt that starts a turn is a checkpoint. The latest 100 per session are kept, survive resume, and are removed with
  the session after about 30 days (`cleanupPeriodDays`). Setting: `fileCheckpointingEnabled`.
- `/rewind` or Esc Esc offers: code and conversation, conversation only, code only, summarise from here, summarise up to here.
- Only edits by the file tools are tracked. **Changes made by shell commands are not**, and subagent edits usually are not.
  Symlinks and hard links are skipped, with a count shown.

### 3.3 Sandboxed shell (DOC/sandboxing, DOC/sandbox-setup, DOC/sandbox-reference, DOC/settings-reference)

- Off by default. macOS uses Seatbelt; Linux and WSL2 need `bubblewrap` and `socat`. The documentation says it is not a
  security boundary.
- Files: writes only to the working directories and a session temp directory. Most files are readable, but common credential
  locations are hidden: `~/.ssh` (except `known_hosts` and public keys), `~/.aws`, `~/.config/gcloud`, `~/.azure`, `~/.gnupg`
  and others. Always write-protected: agent settings, `.mcp.json`, `.git/hooks`, `.git/config`, shell start-up files, editor folders.
- Network: a local proxy with a domain allowlist that starts empty. An unlisted host is settled by the permission mode.
  Tools that ignore proxy settings fail.
- Settings under `sandbox`:

| Key | Meaning |
|---|---|
| `enabled`, `failIfUnavailable` | Without the second, a missing sandbox means commands run **unsandboxed** |
| `autoAllowBashIfSandboxed` | Skip prompts for sandboxed commands |
| `excludedCommands` | Commands run outside; every part of a compound command must match |
| `allowUnsandboxedCommands` | Default true: the model may ask to rerun a command outside |
| `filesystem.{allowWrite,denyWrite,denyRead,allowRead,ask,disabled}` | Path lists, merged across settings files |
| `network.{allowedDomains,deniedDomains,strictAllowlist,allowUnixSockets,allowLocalBinding}` | Network limits |
| `credentials.{files,envVars}` | `deny`, or `mask`: the command sees a stand-in and the proxy puts the real value in outgoing requests |

- `mask` needs TLS termination in the proxy (`network.tlsTerminate`), and mask entries in project files are dropped.
- Environment tokens stay visible to commands unless denied or masked.
- Hooks, MCP servers and user-typed `!` commands run outside the sandbox.
- Typical errors: "Read-only file system" on Linux, "Operation not permitted" on macOS.

### 3.4 Agent definition files (DOC/sub-agents)

- Markdown with YAML frontmatter; the body is the system prompt. Precedence: managed > `--agents` JSON > `.claude/agents/`
  (walking up to the repository root, nearest wins) > `~/.claude/agents/` > plugins. Reloaded within seconds.
- Required: `name`, `description`. Optional: `tools`, `disallowedTools` (applied first), `model`, `effort`, `permissionMode`,
  `maxTurns`, `skills` (up to 32 preloaded), `mcpServers`, `hooks`, `memory`, `background`, `omitClaudeMd`,
  `isolation: worktree`, `color`, `initialPrompt`.
- Model order: call parameter, frontmatter, environment, parent.
- A child cannot get bypass mode unless the parent has it; plan mode stays plan mode.
- Invalid files are skipped with a debug-log entry. If no listed tool exists, the launch fails and names them.
- Frontmatter hooks and inline MCP servers need explicit trust.
- `memory` gives the agent its own `MEMORY.md`; the first 200 lines or 25 KB are loaded.
- `claude --agent NAME` runs the main session as that agent.

### 3.5 Monitor (DOC/tools-reference#monitor-tool, DOC/plugins/components)

- Runs a command in the background; each stdout line is an event delivered to the model.
- Default deadline 5 minutes, maximum 30 (10 in `-p`), ending with one notice. Same permission rules as the shell.
- Can also watch a WebSocket; private addresses are refused.
- Plugins can declare monitors that start with the session.

### 3.6 Session schedule (DOC/scheduled-tasks)

- `/loop 5m <prompt>` repeats on an interval. Without an interval the model picks each delay, from 1 minute to 1 hour, or stops.
  With no prompt it uses `.claude/loop.md`, `~/.claude/loop.md` (up to 25,000 bytes) or a built-in maintenance prompt.
- Tools: CronCreate (five-field cron, `prompt`, `recurring`), CronList, CronDelete. Local time zone, at most 50 per session.
- Fires only between turns, with jitter. Recurring entries expire after 30 days. Restored on resume.
- They need a running session; separate cloud and desktop schedulers cover the rest.

### 3.7 Smaller items

- **Path-scoped rules** (DOC/memory): `.claude/rules/**/*.md`. With `paths:` globs a file loads when a matching file is read
  or written, including through `cat` or `head`; without them it loads at launch. User rules live in `~/.claude/rules/`.
- **Skill shell injection** (DOC/skills): a `` !`command` `` in a skill is replaced by its output before the model sees it. It is
  permission-checked, has a 2-minute limit, and a failure aborts the skill. `disableSkillShellExecution` turns it off.
  Arguments are substituted into the command as typed; no quoting is documented. In auto mode a command that would need
  approval is left to the model. Changelog: 2.1.346 `-p` exits 1 when a skill cannot build its prompt; 2.1.348 lines that use
  piped arguments beyond one plain word are left to the model.
- **`context: fork`** (DOC/skills): runs the skill in a subagent, optionally a named `agent`.
- **One conversation in two places**: the changelog of 2.1.354 has "Added a notice when you resume a conversation in a terminal
  while it's still open in the desktop app or another terminal, because the two can't see each other's work". DOC/sessions:
  "If you resume the same session in two terminals or two `claude -p` runs at the same time, both write to one transcript. When
  you resume that session later, messages from one of them can be missing. To keep both conversations, add `--fork-session` to each
  `claude` command."
  The notice's own text is not documented. OnlyBash keeps both turns' messages instead (docs/tui.md, "A conversation open in
  two places").
- **Classifier** (DOC/permission-modes): rules first, read-only actions and project edits pass, the rest goes to a model. Broad
  allow rules such as `Bash(*)` are suspended while auto mode is on.

### 3.8 Where skills and commands come from (DOC/skills, read 2026-12-23)

- `~/.claude/skills`, and `.claude/skills` of the start folder and every folder above it up to the repository root (in a
  worktree: up to its own root).
- `.claude/commands/deploy.md` is `/deploy`, `.claude/commands/frontend/component.md` is `/frontend:component`. Same
  frontmatter as a skill, except `name` and `paths`. The model may run them too, unless `disable-model-invocation`.
- All fields are optional. Without `description` the first non-empty line of the text is used. A header that cannot be read
  leaves the text with no fields set.
- Same name: managed, then personal, then project. A skill goes before a command file. A skill replaces the built-in command
  of its name in a local terminal session, but not the built-in's aliases. Skills of one name in two folders of a repository
  both load, the nested one as `/apps/web:deploy`.
- OnlyBash follows this since card #283. What it does differently is listed in `docs/skills-and-mcp.md`. [P]

### 3.9 Changing the model or the effort (DOC/prompt-caching, read 2026-12-24)

- Each model has its own cache, so after `/model` the next request reads the whole history without it. On most models the
  same holds for each effort level.
- `/model` asks to confirm "only while the cache is still warm and the new model isn't the one that produced the last
  response". It is warm for one cache lifetime after the last request or response. `/effort` asks while it is warm.
- With an API key or a subscription, Fable 5.1, Opus 5.5, Sonnet 5.5, Haiku 5.5 and later keep the cache: the level goes in a
  message of its own. OnlyBash sends one level for the whole request, so there the cache is lost, and it asks. [P]
- Vendors: Anthropic's prompt-caching page has a table of what a new `output_config.effort` invalidates (the messages on
  every model, tools and system on Opus 5, Sonnet 5, Fable 5 and earlier); naming the default level loses nothing.
  OpenAI's says that another `reasoning.effort` can rewrite the hidden system instructions.

## 4. Gap table

| Feature | OnlyBash today | Verdict |
|---|---|---|
| Hooks | None. `hooks` is accepted and ignored: `internal/config/claudecode.go:45`, `docs/configuration.md:802` | **Adopt** |
| File restore | `/rewind` is conversation only: `internal/tui/slash.go:58`, `internal/tui/rewind_cmd.go:27`, `docs/reference.md:160` | **Adopt**, covering shell edits too |
| OS sandbox | Executors are local, docker, none (`docs/configuration.md:121`). Local uses only the workspace, `AllowHostFS` (`internal/sandbox/local.go:228`) and `AllowedEnv` (`:51`) | **Adopt** |
| Agent files | `resolveChild` finds an API agent or clones the parent: `internal/server/delegator.go:226`, `:257` | **Adopt** |
| Monitor | Background shells report only when they end: `internal/runtime/shells.go:442` | **Adopt** |
| Schedule, `/loop` | None, though a tip advertises it: `internal/tui/anim.go:33` | **Adopt** with Monitor |
| Path-scoped rules | Fixed file list per directory: `internal/memory/memory.go:94` | Later, small |
| Skill injection, fork | `$ARGUMENTS` only: `internal/skills/skills.go:257` | Later, small |
| Output styles | Ignored key: `internal/config/claudecode.go:48` | Reject |
| Plugins | Ignored key: `internal/config/claudecode.go:41` | Reject for now |
| Mods, workflows, Code Mode, LSP tool | None found | Reject |
| Model classifier | Heuristics: `commandSensitive` in `internal/runtime/tools.go`, refusal at `internal/runtime/permissions.go:246` | Reject; prefer the sandbox |
| Goal evaluation | Exists: `internal/runtime/goal.go` | Already covered |

Existing PRDs 000-053 do not cover the adopted items. The next free number is 054.

**Problems found in OnlyBash along the way** (by reading code; none was reproduced)

1. `internal/tui/anim.go:33` recommends `/loop`, which does not exist.
2. The local executor ignores `Network`, CPU, memory and PID limits without an error. Only Docker applies them
   (`internal/sandbox/docker.go:174-183`). `docs/EXTENDING.md:82` says an executor must refuse what it cannot enforce.
3. Only the TUI starts a turn when background work ends in an idle session (`internal/tui/agents_state.go:566`), so a session
   with no client attached is not woken.
4. `docs/configuration.md:802` lists the status line and themes as missing, but `statusLine` (line 102) and `/theme` exist.

## 5. Ranked candidates [P]

### 1. Hooks (size L; M for a first slice)

**Value.** Users enforce their own policy: format after edits, refuse a command, require tests before stopping, add context,
send notifications. Existing Claude Code hook scripts become largely reusable.

**Fit.** The runtime prescribes nothing. Hooks are opt-in user programs, and they can only tighten deny rules.

**Design**
- New `internal/hooks`: configuration, matcher, runner. Passed to the engine through `runtime.Config` as an interface.
- First slice: `command` handlers for SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, PostToolUseFailure, Stop.
  Then PermissionRequest, SubagentStart/Stop, PreCompact, Notification, StopFailure, SessionEnd, and `http` handlers.
- Keep Claude Code's input names, exit codes and JSON output. Report the shell tool as `Bash` with `tool_input.command`, and
  accept both spellings in matchers.
- Call sites: PreToolUse and PostToolUse around `dispatch` (`internal/runtime/loop.go:1426`); PermissionRequest in `permit`
  (`permissions.go:188`), after deny rules; Stop where a turn would complete; PreCompact in `compactRun` (`loop.go:1245`).
- An `updatedInput` must go through `permit` again. Read-only calls run in parallel, so the runner must be concurrency-safe.
- Copy the 10,000-character cap and the limit of 8 Stop continuations. Continuations still spend the turn budget.
- **Trust:** user hooks run. Project hooks run only after the user approves them, pinned to a hash of their definition, in
  `-p` too. The approach follows the existing MCP approvals (`internal/config/mcp.go:148`). The hash does not cover a script
  the hook calls, so the approval text must say so.
- Emit `hook.started` and `hook.finished` events. Add `disableAllHooks` and a `/hooks` viewer.

**Files.** `internal/hooks/`, `internal/config/{settings,claudecode}.go`, `internal/runtime/{runtime,loop,permissions}.go`,
`internal/server/executor.go`, TUI viewer, docs.

**Risks.** Hooks run on the host, so a remote daemon must refuse client-supplied ones. Slow hooks stall turns. Fail-open is
surprising, so show failures clearly. Go regular expressions lack lookaround: report such a matcher as an error.

**Tests.** Shell-script hooks in a temp directory with the fake provider: each exit code, timeout, malformed JSON, deny beating
allow, rewritten input re-checked, the Stop limit, an unapproved project hook not running.

### 2. File checkpoints for `/rewind` (size M)

**Value.** Undo for everything a turn did. OnlyBash works mostly through the shell, which is what Claude Code's version misses.

**Fit.** Pure infrastructure: no prompt or tool changes. It is operational state, separate from the transcript.

**Design**
- Before each user turn, snapshot the working tree into a private bare Git repository under the session directory, with its own
  index: `git --git-dir=<shadow> --work-tree=<dir> add -A`, then `write-tree`.
- `/rewind <n> [code|conversation|both]`. Take a safety snapshot first, show the changed files, then restore: write back
  changed and deleted files, remove files added since.
- Store turn number to tree id. Keep 100 per session and delete them with the session. Setting: `fileCheckpointingEnabled`.
- API: list checkpoints, diff, restore. Refuse to restore while a turn runs.

**What we tried [T]** (git on Linux, scratch directories)
- Modified, deleted and added files were restored correctly, including names with spaces. The user's own index was unchanged.
- Setting `* -filter -text -ident -working-tree-encoding` in the shadow's `info/attributes` kept CRLF bytes intact and
  stopped a filter named in the project's `.gitattributes` from being used.
- Ignored files were not captured, so they are not restored.
- First snapshot of this repository's worktree: 0.14 s and 6.3 MB. Large repositories were not measured.
- **Nested repositories need handling.** One with no commits makes `git add -A` fail outright (exit 128). One with commits is
  stored only as a pointer, so its files are not protected. Exclude both and tell the user.

**Files.** New `internal/checkpoint/`, `internal/server/executor.go` and routes, `internal/tui/rewind_cmd.go`, `client/`, docs.

**Risks.** Parallel sessions in one folder: restoring can undo another session's work, so compare the current tree with the last
known one and warn. Large untracked files need a size cap. Secrets in files that are not ignored get copied, so use private
permissions. Without `git`, turn the feature off with a notice.

**Tests.** Temp directories and local `git` only.

### 3. OS-sandboxed local executor (size L)

**Value.** Fewer prompts with a real limit behind them; today's auto mode depends on matching command text.

**Fit.** Exactly where the project says constraints belong.

**Design**
- An OS wrapper in `internal/sandbox`: `bwrap` on Linux, `sandbox-exec` on macOS. Settings: a subset of the `sandbox` keys above.
- Slice 1: workspace and temp directory writable, credential paths hidden, `.git/hooks`, `.git/config` and agent settings
  read-only, network fully on or off.
- Slice 2: domain allowlist through a proxy written in Go. Slice 3, if wanted: credential masking.
- **Fail closed:** if enabled but unavailable, refuse to run. This differs from Claude Code's default.
- An unsandboxed retry is a separate, clearly marked permission request. Never automatic, and never available in `-p` without a rule.
- `autoAllowBashIfSandboxed` is opt-in; deny and ask rules still apply.
- Independently and first (size S): make the local executor reject or report limits it cannot enforce. Check the defaults
  before turning this into an error, because it could break existing agents.

**Files.** `internal/sandbox/`, `internal/server/{executor,executor_mode}.go`, `internal/runtime/permissions.go`, `internal/config/`,
`onlybash doctor`, docs.

**Risks.** Some Linux systems restrict user namespaces. Development tools need caches outside the project. `sandbox-exec` is, to our
knowledge, deprecated by Apple [R]. Do not describe it as a full security boundary.

**Tests.** Check generated arguments and profiles everywhere; run real isolation tests only where `bwrap` exists (it is not
installed on this machine), using a local listener for network checks.

### 4. Agent definition files (size M)

**Value.** Reusable specialists kept in the repository, such as a read-only reviewer or a cheap searcher.

**Fit.** User-written definitions; the model still chooses whether to delegate.

**Design**
- Load `.onlybash/agents` and `.claude/agents`, project and user, plus an `--agents` JSON flag.
- Fields first: `name`, `description`, `tools`, `disallowedTools`, `model`, `effort`, `maxTurns`, `permissionMode`, `skills`,
  `isolation`, `omitClaudeMd`. Warn about others.
- Look up definitions first in `resolveChild` (`internal/server/delegator.go:226`), and list names and descriptions for the model.
- **Only narrowing:** tools are intersected with the parent's, permission mode is capped by the parent's, and project files cannot
  add hooks or MCP servers. `tools: Read, Grep` cannot map directly to a shell-only agent: treat a list without `Bash`, `Write`
  or `Edit` as read-only mode, and document it.

**Files.** New `internal/agentdefs/`, `internal/server/delegator.go`, `internal/runtime/tools_task.go`, `internal/config/`, CLI, docs.

**Risks.** A name clash with API agents needs a fixed order. The list costs prompt tokens, so cap it. A project file is untrusted
prompt text, like `AGENTS.md`.

**Tests.** Parser tables, plus a fake-provider delegation that checks the child's prompt, tools, model and mode.

### 5. Monitor and session schedule, with wake-up in the server (size M-L)

**Value.** Watch a log, CI run or deployment without polling, and repeat a prompt. It also fixes problems 1 and 3 above.

**Fit.** Mechanism only: the user or the model decides what to watch, within limits.

**Design**
- First, move wake-up into the server using `startMessageTurnMeta` (`internal/server/messenger.go:333`) and `sessionBusy`
  (`internal/server/spawner.go:739`). Claim each notice atomically so the TUI and server cannot both start a turn.
- Monitor: an option on background `bash` that reports new lines. Batch them, cap the rate and size, set a deadline.
- `/loop <interval> <prompt>`, list and cancel. Stored in the store, at most 50 per session, 30-day expiry, fired only when the
  session is idle, one catch-up run after downtime.
- Scheduled turns keep the session's permission mode and count towards its budget.

**Files.** `internal/runtime/{shells,tools_bash}.go`, `internal/server/`, `internal/store/`, `internal/tui/`, docs.

**Risks.** Unattended spending: require an expiry and show active schedules. An idle daemon must not exit while schedules exist.
Output lines are untrusted text.

**Tests.** Injected clock, fake provider and short shell commands; restart with the store reopened.

### Good small follow-ups

- Path-scoped rules (S). Shell commands hide which files are touched, so matching is approximate.
- Skill `` !`command` `` injection through the permission check, and `context: fork` (S-M, the latter after candidate 4).

### Rejected

| Idea | Reason |
|---|---|
| Plugins and marketplaces | Packaging for hooks and agents, which must exist first; adds supply-chain risk |
| Mods | Untrusted code inside the process, and needs a JavaScript engine |
| Dynamic workflows, Code Mode | Needs a script engine; the shell plus existing delegation covers much of it |
| Output styles | `--append-system-prompt` and instruction files do the job |
| Model classifier | Extra cost, latency and uncertain decisions; the sandbox gives a firmer limit |
| Advisor | Being retired by its vendor |
| `prompt` and `agent` hooks | Hidden model spending; `/goal` covers the main use. Reconsider after hooks ship |
| LSP tool | The agent can run compilers and linters in the shell |
| Agent teams, cloud schedules, artifacts | Overlap with existing messaging, or depend on vendor services |

### Names that are no command (read 2026-12-23)

From the public pages `errors.md` ("Unknown command") and `commands.md`: in a terminal session Claude Code answers
`Unknown command: /hepl. Did you mean /help?` and sends nothing; elsewhere (`-p`, the SDK) the text goes to the model with a
note that the command did not run. A first word that is a path or starts with punctuation is an ordinary prompt. OnlyBash does
the same. Its `/fork` differs: here it is `/branch`; Claude Code's copies the conversation into a background session.

## Addendum (2026-12-23): imports in CLAUDE.md (card #278)

Sources: DOC/memory ("Import additional files", "HTML comments") and the changelog. No product was run.

- [V] `@path` anywhere in a CLAUDE.md loads the file with it. Relative to the importing file, `~/` and absolute paths,
  four hops, `\ ` for a space, not in code spans or fenced blocks, not when the path is in quotes.
- [V] From a project's file, a path that resolves outside the working directory needs an approval, asked for once in an
  interactive session with a list of the files. After a no they stay off and the dialog does not come back. Otherwise they
  load only if already approved. Files of user scope need none. Links are followed first (changelog).
- [V] Block-level HTML comments are taken out, except in code blocks. A comma or period after the path is not part of it.
  Binary files are not loaded (changelog).
- [P] OnlyBash adds: `Read` deny and ask rules, the sandbox's hidden files and OnlyBash's own files hold for imports; an
  import made by a project's file is the project's, also when the person's own file imported that one; imports appear as
  sections of their own after the importing file; left-out ones are named by `/memory` and on stderr with `-p`.

## Addendum (2026-12-23): /code-review and /security-review (card #251)

Sources: DOC/commands, DOC/skills, DOC/code-review-local and the changelog. No product was run.

- [V] `/code-review [effort] [--fix] [--comment] [--include-nits] [--include-pre-existing] [--max-findings n] [pr#|branch|path]` is
  a bundled skill; `/review` is its alias. Without a target it takes the branch's commits ahead of `origin`'s default branch
  plus uncommitted changes to tracked files. Ranges such as `main...my-feature` are targets too. Without `--fix` the instructions
  ask for a report only; edits go through the permission mode.
- [V] `/security-review` is a built-in command without documented arguments; it reviews the diff to `origin`'s default branch.
- [V] A personal or project skill of the same name replaces the bundled one; the alias still runs the bundled one. `/skills` omits
  bundled skills. `skillOverrides` can switch one off.
- [P] OnlyBash differs: untracked files count as changes; without an `origin` the local `main` or `master` is the base;
  `/security-review` takes targets; only a person can start them; they run as an ordinary turn, not in a background subagent;
  no pull request numbers, `--comment`, `ultra`, nit or count options.

## Addendum (2026-12-24): a comment with the answer to a permission prompt (card #285)

Sources: DOC/permissions ("Add a comment when you answer a permission prompt") and DOC/interactive-mode. No product was run.

- [V] Tab on Yes or No opens the field, Enter sends the answer with the comment, an empty field is an answer without one. Tab closes
  the field without answering; the text is only sent after Tab opens it again. Shift+Tab in the field closes it too.
- [V] Yes runs the action and sends the comment after the result. No gives it as the reason and the turn goes on; No without a
  comment stops the turn. Options that save a rule or allow for the session take no comment.
- [V] WebFetch and browser prompts have no field there.
- [P] OnlyBash differs: its web prompts have the field as every other permission prompt.
