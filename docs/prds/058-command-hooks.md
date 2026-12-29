# PRD-058: Command hooks

Status: proposed · Wave: 1 · Depends on: — · Enables: —

Research: [Claude Code](../../research/claude-code-features/README.md) (format) ·
[Codex](../../research/codex/README.md) (hash trust) · [Kiro](../../research/kiro/README.md)
(rewrite rules) · [Qoder](../../research/qoder/README.md) (few events, one handler type)

## Problem

1. **Nothing outside OnlyBash can observe or gate a run.** Permission rules match text
   (`internal/runtime/permission_rules.go:48`); a program cannot decide, format after a change, or
   keep a turn going until tests pass.
2. **`hooks` is accepted and ignored** (`internal/config/claudecode.go:45`). Files in use may contain
   hooks, and simply running them would execute code nobody approved for OnlyBash.
3. **There is no folder trust.** A committed settings file may only narrow permissions
   (`internal/config/settings.go:868-875`). MCP approvals are stored by name in the project's
   `settings.local.json` (`internal/config/mcp.go:148`), a file a repository can also ship.
4. **Subagents can lose the project's personal rules.** A child's `project_dir` becomes its new
   worktree (`internal/server/delegator.go:78`), and its rules are read from there
   (`internal/server/executor.go:976`). An untracked `settings.local.json` is not in that worktree,
   so its deny rules do not apply. Found by reading; it needs a failing test first.

## Goal

A person's own programs can gate and react to tool calls, prompts and the end of a turn, in Claude
Code's settings format. None runs without the person's explicit decision, with or without a TUI.

## Non-goals

- `http`, `mcp_tool`, `prompt` and `agent` handlers. A command can call `curl`.
- Hooks on a shared server (`LocalProjects` off), in `run --local`, with `--bare`, from `--settings`.
- A security boundary. Hooks are a guardrail; PRD-060 is the limit.

## Design

### 1. Format and events

```json
{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [
   {"type": "command", "command": "./check.sh", "if": "Bash(git push *)",
    "timeout": 30, "onFailure": "block"}]}]}}
```

| Event | Fires | Exit 2, or `decision: "block"` |
| --- | --- | --- |
| `UserPromptSubmit` | a top-level prompt, or one typed mid-turn | prompt dropped; the reason goes to the person |
| `PreToolUse` | before every tool call | call refused; the reason goes to the model |
| `PermissionRequest` | before a permission prompt | denied |
| `PostToolUse`, `PostToolUseFailure` | after a call | reason added to the result; nothing is undone |
| `Stop`, `SubagentStop` | the model is about to finish | the run continues with the reason |

- `matcher` applies to tool events. Empty or `*` matches all; letters, digits, `_ - , |` and spaces
  mean exact names; anything else is an unanchored RE2 expression. Both names match: `Bash` and
  `bash`, `Task`/`Agent` and `task`.
- `if` is one permission rule, matched as an *ask* rule is (any part of a compound command). A
  command that cannot be parsed runs the hook. `args` works by quoting each one; on Windows with the bash of Git for Windows, not with cmd.exe.
- `hooks` is kept as raw JSON, so a malformed value never stops the settings file from loading.
  `/hooks`, `onlybash config` and `doctor` list each problem.
- Unsupported events, handler types and `async` handlers do not run; they are listed `unsupported`.

### 2. Who may run: approval

| Source | Runs when |
| --- | --- |
| Managed file | that file has `"enableHooks": true` |
| `~/.onlybash/settings.json` | approved, pinned to content |
| Project `settings.json` and `settings.local.json` | approved, pinned to content |

`enableHooks` is a **new key**, so no existing file can contain it. It covers only the
managed file, which only an administrator can write, and is ignored, with a warning, elsewhere. The
user's own hooks are approved and pinned exactly like a project's: the agent can write that file, so
an edit to it must not start running by itself. For them `project` is `~` in the store, and `files`
pins the scripts they name under the home folder. `settings.local.json` counts as project content because a
repository can ship one. When the project is the home folder, its file is simply the user's.

What is pinned, for each project file:
- `hash`: SHA-256 of `onlybash-hooks-v1\n<file name>\n` plus the `hooks` value re-encoded as compact
  JSON with sorted keys. Reformatting does not change it.
- `files`: SHA-256 of every regular file **inside the project** that a word of `command` or `args`
  names, after `$CLAUDE_PROJECT_DIR` is expanded. So editing `check.sh` needs a new approval too.
  Files those scripts load are not covered, and the approval text says so.

**Where it is stored.** `~/.onlybash/hook-approvals.json`: mode 0600, written to a temporary file
and renamed, under a lock file. Never inside the project.

```json
{"version": 1, "approvals": [{
  "project": "/home/me/app", "file": "settings.json",
  "hash": "sha256:…", "files": {"./check.sh": "sha256:…"},
  "decision": "approved", "decided_at": "2026-12-22T10:00:00Z"}]}
```

`project` is the folder with symlinks resolved; a linked Git worktree maps to the same subfolder of
its main checkout, so worktrees share the approval. There is one entry per project and file.
`decision` is `approved` or `denied`; denied content stays quiet until it changes. An unreadable or
unknown-version store approves nothing.

**How a person decides.**

| Situation | What happens |
| --- | --- |
| TUI | A start-up line, `2 project hooks need approval · /hooks`. The `/hooks` sheet shows source, event, matcher, full command, pinned files and what changed; the person approves or denies. It never blocks start-up |
| CLI | `onlybash hooks list`, `approve`, `deny`, `revoke` for the current folder. `approve` prints the definitions and asks |
| No terminal (CI) | `onlybash hooks approve --file settings.json --hash sha256:…`. It fails unless the hash equals the current one. The printed hash covers both `hash` and `files` |
| `-p` | Never asks. Withheld hooks do not run; one line on stderr names the count and the command to approve them |
| Daemon, nobody attached | The same: it never waits. The run records `hooks.withheld`, so a client attaching later sees it |
| Remote host | Approve on that host. The API is read-only: `GET /v1/hooks?project_dir=` |

The daemon reads settings and approvals at the start of each run, so a decision applies from the
next run. Before each execution it compares the pinned files again; a changed script is withheld
with reason `changed` (a swap after that check is a remaining race). User hooks that are not
approved show the same start-up line.

`--require-hooks` (task metadata `require_hooks`) fails the run before the first model call if any
configured hook is withheld, invalid or unsupported, for unattended runs that rely on a guard.

**Switching off.** `disableAllHooks` in the managed file stops everything; in the user file, user and
project hooks; in a project file, only its own, so a repository cannot disable a person's guard.
`allowManagedHooksOnly` works in the managed file. `--setting-sources` selects hooks as it does rules.

### 3. Running a hook

- Through `sandbox.NewLocal`, which already provides stdin, a timeout, process-group kill and output
  caps. On the host, in the run's folder, outside any sandbox.
- Environment: `PATH`, `HOME`, `USER`, `SHELL`, `LANG`, `LC_*`, `TMPDIR`, plus `CLAUDE_PROJECT_DIR`
  and `ONLYBASH_PROJECT_DIR`. Never provider keys.
- In parallel, at most 8 at once; identical hooks run once. `timeout` is in seconds: default 600, or
  30 for `UserPromptSubmit`. Cancelling the run kills its hooks.

**Input** is one JSON object using Claude Code's names: `session_id`, `prompt_id` (the task id),
`transcript_path`, `cwd`, `permission_mode` (`manual` is sent as `default`), `model`,
`hook_event_name`; `agent_id` in a subagent; `tool_name`, `tool_input`, `tool_use_id`;
`tool_response`, `duration_ms`; `prompt`; `stop_hook_active`, `last_assistant_message`. For Bash,
`timeout_seconds` becomes `timeout` in milliseconds; for file tools, `path` becomes `file_path`. The
transcript is OnlyBash's own format.

**Result.** Exit 0: stdout is parsed if it is one JSON object. Exit 2: block, stderr is the reason.
Anything else, a timeout or a failure to start: a warning, and the action goes ahead, as in Claude
Code. With `onFailure: "block"` (opt-in) those cases refuse the action, and so does invalid JSON or an
invalid matcher. `onFailure` applies to `PreToolUse`, `PermissionRequest` and `UserPromptSubmit`.

Fields read: `decision`, `reason`, `systemMessage`; in `hookSpecificOutput`, `permissionDecision`,
`permissionDecisionReason`, `updatedInput`, `additionalContext` and
`decision.behavior`/`decision.message`. `continue: false` on `PreToolUse` refuses the call. Others are
ignored and named in `hook.finished`. Plain stdout is context for `UserPromptSubmit`; a blocked
top-level prompt ends the task as failed. Text for the model is labelled as hook output and capped at
10,000 characters, with the full text in the session folder.

### 4. Decisions

- `PreToolUse` runs in `runToolCall` (`internal/runtime/loop.go:1416`) before `tool.start`; `permit`
  (`permissions.go:188`) gets its decision in the context. Conflicts resolve deny > ask > allow.
- **Deny rules beat a hook's allow.** An allow counts as an allow *rule* for that one call: it does
  not lift a deny or ask rule, plan mode or a mode ceiling. A hook's deny holds in bypass mode; its
  ask behaves like an ask rule.
- `updatedInput` replaces the arguments, which then pass every check again. If one hook rewrites,
  another's allow is dropped. With two rewrites, the last in file order wins.
- `PermissionRequest` runs in `ask` (`permissions.go:254`) before the prompt, so it also answers in
  `-p`. It may deny anything, but may not allow what an ask rule sent there.
- A call with a matching hook is not `concurrentSafe` (`parallel_tools.go:30`): it runs alone.
- `Stop` runs before `CloseInbox` (`loop.go:486`), and before a `finish` or structured result is
  accepted. At most 8 continuations in a row (`ONLYBASH_STOP_HOOK_BLOCK_CAP`), reset by a tool call,
  and 50 per run. Each one uses a turn of the budget.

### 5. Settings folder and events

Task metadata gains `settings_dir`: the folder whose settings govern the run. The server sets it to
the parent's `settings_dir` or `project_dir` whenever OnlyBash creates a worktree
(`delegator.go:78`, `spawner.go`), and message-started turns carry it
(`internal/server/messenger.go:344`). Hooks and permission rules use it, which fixes problem 4.

New events: `hook.started` and `hook.finished` (event, source, command, `exit_code`, `duration_ms`,
`outcome`, `tool_call_id`), and `hooks.withheld` (file, count, reason). They omit hook output.

## Alternatives

- **Block by default when a hook crashes** (Qoder study). Breaks Claude Code scripts.
- **Approvals in `settings.local.json`, as for MCP.** Repositories can ship it; worktrees lack it.

## Compatibility

With no `hooks` key a run is unchanged: same requests, events and tool order. Files that have one
keep loading and gain a notice; nothing runs. `hooks`, `disableAllHooks` and `allowManagedHooksOnly`
leave the ignored list. Document the differences from Claude Code: approval (in `-p` too),
`PermissionRequest` and ask rules, RE2 without lookaround, the environment.

## Security

Hooks run with the person's rights, and so does the agent: without a sandbox it could edit the
approval file, though it could then already run any command. Auto mode treats `onlybash hooks approve`
and writes to that file as sensitive. Under PRD-060, commands must not be able to write
`~/.onlybash`, or a hook becomes a way out. Hook output is untrusted text to the model.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S58-1 | Matcher, `if`, name aliases; malformed `hooks` still loads the file | `internal/hooks/config_test.go` |
| S58-2 | Event × exit 0, 2, 1, timeout, bad JSON, with and without `onFailure`; the daemon's secrets are absent | `internal/hooks/run_test.go` |
| S58-3 | Hash: reformatting keeps it; a changed command or script does not; a corrupt store approves nothing | `internal/hooks/approval_test.go` |
| S58-4 | Existing user, local, project and managed files with hooks and no decision: nothing runs | `internal/server/hooks_test.go` |
| S58-5 | Headless run: withheld event, no wait; approve by hash, next run uses it; wrong hash refused; `require_hooks` fails first; a script changed mid-run is withheld; a worktree shares the approval | same |
| S58-6 | Deny rule, plan mode and ask rule each beat a hook's allow; a hook's deny holds in bypass | `internal/runtime/hooks_test.go` |
| S58-7 | A rewrite into a denied command is refused; two reads with a hook run one after the other | same |
| S58-8 | `Stop` continues, then stops at the cap; a blocked prompt is not in the transcript; without hooks the event list equals a recorded run | same |
| S58-9 | A subagent in a worktree obeys a deny rule in the untracked `settings.local.json` | `internal/server/delegator_test.go` |

## Acceptance

- A repository's hook runs nothing in the TUI, `-p` or a background session until a person approves it.
- A Claude Code script that reads `tool_input.command` and exits 2 blocks the call unchanged.
- `go test -race ./internal/hooks ./internal/runtime ./internal/server` passes offline.

## Rollout

1. `settings_dir` and S58-9, a fix on its own. Then `internal/hooks` and `onlybash hooks`.
2. Runtime call sites behind an interface on `runtime.Config`; the API route, sheet and docs.

`SessionStart`, `SessionEnd`, `PreCompact` and `Notification` were added with
card #263 ([configuration.md](../configuration.md#hooks)).

`StopFailure` was added with card #354.

**Later:** `async`,
`updatedToolOutput`, a files-changed event from PRD-059's snapshots.

## Implementation notes

Shipped as designed: `internal/hooks`, the runtime call sites, `onlybash hooks`, `/hooks`,
`GET /v1/hooks`, `--require-hooks` and `settings_dir`. Decided while building:

- The managed file's hooks need `enableHooks: true` there, so that an upgrade does not start hooks an
  administrator wrote for Claude Code. An unreadable managed file turns every hook off.
- The arguments are normalised before a hook sees them (one spelling and one value per key), so the
  model cannot show the hook one command and run another.
- A linked worktree shares its main checkout's approval only when the checkout also names the
  worktree; a forged `.git` file gets no approval.
- `updatedInput`, `ask` and `allow` count for tools that have a permission check.
- A `PermissionRequest` hook does not run in `dontAsk` mode, and may not answer another hook's `ask`.
- `onFailure: "block"` also refuses when a pinned script changed during the run.
- `--require-hooks` counts denied and switched-off hooks as missing, and fails with `--bare` and on a
  shared server.
- `hook.finished` carries `systemMessage` as `message`; other output stays out of the events. A blocked
  message typed during a turn is a `user.message` event with `blocked` and `reason`.
- `/hooks` approves only after every line was on screen, and starts on Back.
- A settings file's `env` can no longer set the variables that locate OnlyBash's own files, which would
  have let a repository bring its own approvals.
- `continue: false` is honoured on `PreToolUse` only, as designed.

Not done, or remaining: user hooks whose script lives in whatever project is open cannot be pinned (the
approval says so); a script swapped between the check and its start is a race; a process a hook leaves
in the background outlives the hook when it exits normally; a repository's settings `env` can still
set other variables for the daemon (`ONLYBASH_SHELL`, for example), as before this PRD.
