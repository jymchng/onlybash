# Qoder: features worth a counterpart in OnlyBash

Studied 2026-12-22. OnlyBash side: this worktree, v0.8.140 plus unreleased
(`3c1a45e`).

## 1. What it is, version, sources

Qoder is Alibaba's proprietary agentic coding platform: a desktop app
("Qoder"), an older IDE, a JetBrains plugin, a terminal agent (Qoder CLI,
command `qoder`, also `qodercli`), agent SDKs and hosted Cloud Agents.
The model backend is Qoder's own, billed in Credits, with some BYOK providers.

Version studied: **Qoder CLI 1.2.3**, released 2026-12-22 (changelog and npm
`latest` agree). It ships almost daily: 1.0.0 was 2026-05-20.

How it was read: the public docs as Markdown (`docs.qoder.com/llms.txt` index,
220 pages downloaded, about 25 read in full or in part), the CLI changelog
(searched by keyword, recent releases read), and npm registry metadata. The
CLI package was **not** downloaded, unpacked or run. Its npm metadata declares
no licence; the open repositories named below are MIT.

Labels: **[V]** = I read it in the vendor's own page at the URL. That verifies
what Qoder documents, not that the product behaves so. **[R]** = second-hand.
**[?]** = the source does not say. Nothing here was observed in a running
product.

| Key | Source |
| --- | --- |
| CL | <https://changelog.qoder.com/cli> (cited by version) |
| UNDO | <https://docs.qoder.com/cli/undo-restore.md> |
| CKPT | <https://docs.qoder.com/cli/sdk/checkpoint.md> |
| HOOKS, HREF | <https://docs.qoder.com/cli/hooks.md>, <https://docs.qoder.com/cli/hooks-reference.md> |
| MEM | <https://docs.qoder.com/cli/memory.md> |
| PERM | <https://docs.qoder.com/cli/permissions.md> |
| TOOLS | <https://docs.qoder.com/cli/tools.md> |
| TS | <https://docs.qoder.com/cli/sdk/references-typescript.md> |
| POLICY | <https://docs.qoder.com/cli/sdk/model-policy.md> |
| MODEL | <https://docs.qoder.com/qoder/model-selector.md>, <https://docs.qoder.com/cli/model.md> |
| WIKI | <https://docs.qoder.com/cli/repo-wiki.md>, <https://docs.qoder.com/qoder/repo-wiki.md>, <https://docs.qoder.com/user-guide/repo-wiki.md> |
| CARDS | <https://docs.qoder.com/qoder/knowledge-cards.md> |
| INDEX | <https://docs.qoder.com/qoder/indexing.md>, <https://docs.qoder.com/user-guide/indexing.md> |
| QUEST | <https://docs.qoder.com/release-notes/quest-retirement-notice.md> |
| FORGE | <https://docs.qoder.com/qoder/forge.md> |
| RUN | <https://docs.qoder.com/cli/run-tasks.md> (worktrees) |
| WF | <https://docs.qoder.com/cli/workflows.md> |
| LOOP, CRON, GOAL | <https://docs.qoder.com/cli/loop-reference.md>, <https://docs.qoder.com/cli/scheduled-reference.md>, <https://docs.qoder.com/cli/goal-reference.md> |
| REV, ULTRA | <https://docs.qoder.com/cli/review-changes.md>, <https://docs.qoder.com/user-guide/chat/ultra-review.md> |
| SEC | <https://docs.qoder.com/qoder/code-security.md>, <https://docs.qoder.com/cli/sdk/security-scan.md> |
| CONN | <https://docs.qoder.com/qoder/connectors.md> (CodeMode V2) |
| BH | <https://github.com/QoderAI/better-harness> at `c6240a8`, MIT (README read only) |

## 2. Feature inventory (distinctive only)

| Feature | In one line | Where | Label |
| --- | --- | --- | --- |
| Rewind with files | Restore conversation, files, or both to before a user message, after an impact preview | UNDO, CKPT | V |
| Hooks | 29 lifecycle events; handlers are a command, HTTP, one model call, or a subagent | HREF | V |
| Monitor | A background command whose output lines arrive as events that start a turn | TOOLS, TS | V |
| CodeMode | One tool that scripts multi-step tool use and loads MCP tools on demand; off by default in the CLI | CL 1.1.81, CONN | V (thin) |
| Scoped rules | `.qoder/rules/**/*.md`, loaded always, by hand, by file glob, or by the model from a description | MEM | V |
| Auto-memory | `MEMORY.md` index plus topic files; four types; `/remember` proposes promotion to AGENTS.md; shared across worktrees | MEM, CL 1.1.96 | V |
| Repo Wiki, Knowledge Cards | Generated repo documentation, refreshed from commit diffs, cited in tasks | WIKI, CARDS | V |
| Workspace index | Embeddings computed in Qoder's cloud from uploaded code files | INDEX | V |
| Model tiers | Auto, Ultimate, Fast, Efficient, routed server-side; SDK callback picks a model per request purpose | MODEL, POLICY | V |
| Auto permission mode | Two-stage model classifier with user-written natural-language rules and a circuit breaker | PERM | V |
| Workflows | JavaScript orchestration of subagents, no direct shell/file/network access from the script | WF | V |
| Forge / Quest | Staged SDLC workflows. **The Quest window was retired 2026-10-15**; `/quest` is still listed as a CLI skill | FORGE, QUEST, RUN | V |
| Review | `/review`: five intensity levels; PR, branch, path targets; severity-ranked. Ultra Review: three parallel lenses then merge | CL 1.2.2, ULTRA | V |
| Security scan | Local static check, plus lightweight and deep scans; cloud scans upload the selected code | SEC | V |
| Loop / schedule | `/loop 5m …` or self-paced; cron tasks; turn and credit ceilings | LOOP, CRON | V |
| Worktree extras | `.worktreeinclude`; create/remove hooks; exit prompt on dirty worktrees | RUN, HREF | V |
| Better Harness | Reads project and session evidence, reports workflow gaps | BH | V (README) |

## 3. Mechanics of the strong features

### 3.1 Checkpoints and rewind (UNDO, CKPT) [V]

- **Anchor:** the user message UUID, valid only in the session that made it.
- **CLI scopes:** conversation and files (default), conversation only, files
  only. The dialog shows a count such as "3 files (+42 -17)" before applying.
- **SDK:** `enableFileCheckpointing: true`, then
  `rewindFiles(id, {dryRun})` returning
  `{canRewind, error?, filesChanged?, insertions?, deletions?}`. A dry run
  reports failure in the result; a real run throws. Files only, never history.
  The equivalent setting is `general.fileCheckpointing.enabled`.
- **Recorded:** edits made through its Write/Edit tools.
  **Not covered:** files written by Bash, manual edits, other sessions, MCP and
  remote side effects; created directories may remain.
- **Failure:** since 1.1.74 a failed backup no longer fails the edit, and
  rewind restores what it can and lists what it could not. Rewind after
  auto-compaction needed later fixes (1.1.29, 1.1.91).

The important point for us: Qoder's design **depends on dedicated edit tools**.
OnlyBash's agent changes files only through `bash`, so copying this design
would record nothing. A counterpart must observe the working tree.

### 3.2 Hooks (HOOKS, HREF) [V]

Configuration, in user, project or project-local settings, or `--settings`:

```json
{"hooks": {"PreToolUse": [{"matcher": "^Bash$", "sequential": false,
  "hooks": [{"type": "command", "command": "./check.sh", "timeout": 600,
             "if": "Bash(git push *)", "statusMessage": "Checking"}]}]}}
```

- **Events (29):** PreToolUse, PostToolUse, PostToolUseFailure,
  PermissionRequest, PermissionDenied; SessionStart, UserPromptSubmit, Stop,
  StopFailure, QueryEnd, SessionEnd; SubagentStart/Stop, TaskCreated,
  TaskCompleted, TeammateIdle; Pre/PostCompact, Pre/PostModelSwitch;
  ConfigChange, InstructionsLoaded; CwdChanged, FileChanged,
  WorktreeCreate/Remove; Notification, Elicitation, ElicitationResult.
- **Input** (stdin, or POST body): `hook_event_name`, `session_id`,
  `transcript_path`, `cwd`, `workspace_dirs`, `permission_mode`, and for tools
  `tool_name`, `tool_input`, `tool_use_id`, `tool_response`.
- **Exit codes:** 0 = done, stdout may be text or JSON; 2 = reject, reason on
  stderr; anything else = script error and the operation *usually continues*.
- **JSON output:** `hookSpecificOutput.{hookEventName, permissionDecision:
  allow|ask|deny, permissionDecisionReason, updatedInput, updatedToolOutput,
  additionalContext}`, plus `decision: "block"`, `continue: false`,
  `systemMessage`, `suppressOutput`.
- **Order:** parallel by default; one `sequential: true` group makes all
  sequential. Conflicts resolve deny > ask > allow. Identical commands run once.
- **Timeouts:** command and http 600 s, prompt 30 s, agent 60 s and 50 turns;
  QueryEnd hooks share 5 s, at most 15 s.
- **`asyncRewake`:** a background hook that exits 2 wakes the agent.
- **Security:** interactive sessions need project trust. PreToolUse deny holds
  even in bypass mode. HTTP URLs can be restricted (`allowedHttpHookUrls`).
- **Open question [?]:** CL 1.0.29 speaks of PreToolUse "fail-closed"
  behaviour, while HREF says other non-zero exits usually continue and that an
  HTTP error may let the call proceed. The effective rule is unclear.

### 3.3 Monitor (TOOLS, TS, CL) [V]

A long-lived command runs in the background; **each complete output line is an
event** for the main session, delivered as a `<task-notification>` with the
task id. It is separate from ordinary background Bash, which notifies once at
exit. The docs tell users to keep the command selective. 1.1.105 capped its
lifetime and 1.2.0 added WebSocket sources. The lifetime value and any rate
limit are not documented [?].

### 3.4 Scoped rules and context caps (MEM) [V]

Frontmatter selects how a rule loads:

| `trigger` | Needs | Behaviour |
| --- | --- | --- |
| `always_on` (default) | — | body in context |
| `manual` | — | never injected |
| `model_decision` | `description` | only path and description injected; the model reads the body if relevant |
| `glob` (or just `paths`) | globs, gitignore style | body injected after the agent successfully reads a matching file |

Reading a file in a subdirectory also loads unloaded `AGENTS.md` and
`AGENTS.local.md` above it. Caps: AGENTS.md 24 KiB per file and 32 KiB total;
rules 8 KiB per file and 16 KiB total; on truncation the model is told to read
the rest. Edited rules are picked up on the next turn.

### 3.5 CodeMode (CL 1.1.81 to 1.1.101, CONN) [V, thin]

Enabled with `QODER_ENABLE_CODE_MODE=1`; `/settings` offers `on` and `only`.
The changelog states its purpose: multi-step orchestration and on-demand MCP
tools "to reduce context usage". With it on, regular MCP tools move behind
tool search. Bash started from it can be backgrounded, automatically on
timeout. The script language, sandbox and API are not documented in any page I
found [?].

### 3.6 Memory (MEM) [V]

`~/.qoder/projects/<project>/memory/` holds `MEMORY.md` (first 200 lines or
about 25 KB loaded) and topic files read on demand. Types: `user`, `feedback`,
`project`, `reference`. Off unless enabled. Headless extraction needs
`QODER_MEMORY_HEADLESS_EXTRACTION_EVERY_N_TURNS`. Project memory is shared by
all worktrees of a repository since 1.1.96.

### 3.7 Repo Wiki and Knowledge Cards (WIKI, CARDS) [V]

- **CLI:** `qoder wiki [--repo P]… [--language en,zh] [--branch B]
  [--regenerate]`. It downloads a separate component on first use, runs several
  local agents, and is only ever started explicitly.
- **Files:** `.qoder/repowiki/<lang>/content/`,
  `meta/repowiki-metadata.json`, and cards under
  `.qoder/repowiki/knowledge/<lang>/`.
- **Steering:** `.qoder/repowiki/wiki_plan.yaml` with `version: 1`,
  `repowiki.{template, notes[], documents[{title, goal, parent, hints}]}`,
  `knowledgecard.notes[]`, `scope.{include, exclude}`.
- **Updates:** compares commits and refreshes affected pages; auto-update and
  auto-export are off by default in the desktop app. The IDE documents a limit
  of 10,000 files. The IDE page says manual edits are protected; the desktop
  page says later updates may regenerate affected pages.
- **Cost:** Credits, rising with file count.
- Qoder's own docs warn that the wiki can differ from runtime behaviour.

### 3.8 Index, tiers, auto mode (INDEX, MODEL, POLICY, PERM) [V]

- **Index:** uploads code files to compute vectors in the cloud, then deletes
  the files and keeps the vectors. Automatic below 10,000 files. I found no
  semantic-search tool documented for the CLI.
- **Tiers:** documented reference multipliers are Auto ~0.3×, Fast ~0.6×,
  Efficient ~0.1×, Ultimate ~2.0×. Routing happens on the server and its logic
  is not published. The reusable idea is the SDK's **purpose** list: `main`,
  `subagent`, `compact`, `web_fetch`, `image_gen`.
- **Auto mode:** reads and in-project writes skip the classifier. Stage 1 can
  only approve; only stage 2 can block. An unreachable classifier denies.
  Repeated blocks trip a breaker into a prompt. `autoMode.{allow, soft_deny,
  hard_deny, environment}` take 20 entries of 200 characters and are read
  **only from the user's global settings**, because any file in the workspace
  can arrive with a checkout.

### 3.9 Worktrees and automation (RUN, LOOP, CRON) [V]

- `.worktreeinclude` at the repo root: files that match **and** are
  git-ignored are copied into a new worktree. The base is `origin/HEAD`, then
  `origin/main`, then `HEAD`.
- `/loop`: minimum 1 minute; self-paced delays clamped to 60–3600 s;
  `--max-turns`, `--max-credits`.
- Cron tasks live in `.qoder/scheduled_tasks.json`: at most 50, recurring ones
  expire after 7 days, deterministic jitter, one process holds the lock.

## 4. Gap table

| Feature | OnlyBash today | Verdict |
| --- | --- | --- |
| Restore files on rewind | Conversation only: `internal/tui/rewind_cmd.go:26` ("Files the agent changed are not restored") | **Gap; build (C1)** |
| Hooks | None. `hooks` is an accepted-but-ignored key (`internal/config/claudecode.go:45`, `docs/configuration.md:802`) | **Gap; build a small subset (C2)** |
| Command output as events | A background shell notifies once, when it ends (`internal/runtime/shells.go`, `TakeNotices`; `tools_bash.go:165`) | **Gap; extend `bash` (C3)** |
| Scoped rules | Root-to-cwd instruction files only (`internal/memory/memory.go:42`, `:114`), all loaded, 48 KiB total (`:22`) | **Gap; index only (C4)** |
| On-demand MCP | Every connected tool's full schema is sent (`internal/server/extensions.go:69`, `internal/runtime/tools.go`, `buildTools`); no `mcp call` command (`cmd/onlybash/cli_mcp.go:59`) | **Gap; spike (C5)** |
| Model per purpose | Subagents by env var (`internal/server/delegator.go:362`); goal-max per phase (`internal/config/goalflow.go:23`); web_fetch uses the main model (`internal/runtime/tools_web.go:143`); `Compact` takes a model name but has no setting | Small gap (S1) |
| `.worktreeinclude` | Absent from both creation paths (`cmd/onlybash/cli_worktree.go:54`, `internal/server/worktree.go`) | Small gap (S2) |
| Auto-memory | One 8 KiB document (`internal/memory/memory.go:20`) | Different by choice; no change |
| Auto mode | Heuristic: risky commands refused (`internal/runtime/permissions.go:188`) | Works without a model; C2 covers custom policy |
| Goal, staged delivery | `/goal`, goal-max (PRDs 017–027) | Has it |
| Parallel work | Subagent worktrees, `-w`, spawned and remote sessions | Has it, arguably further along |
| Review | No built-in; skills work | Skill, not runtime |
| Loop, schedule | None (`internal/envvar/registry.go:258`) | Rejected for now |
| Wiki, index | None | Rejected |

Two defects noticed on the way:

- `internal/tui/anim.go:33` advertises `/loop`, which OnlyBash does not have.
- `docs/configuration.md:802` still lists status line and themes as missing;
  both exist (`internal/config/settings.go`, `Theme` and `StatusLine`).

## 5. Ranked candidates

### C1. Working-tree snapshots, and `/rewind` that restores files — M

**Value.** In auto mode a bad turn can touch many files, and today the only
way back is manual git work. Because the agent edits with `bash`, observing
the tree also covers `sed`, generators and formatters, which Qoder's
tool-based record explicitly misses.

**Fit.** No new tool and no prompt text. The model never sees it; it is a
safety net owned by infrastructure.

**Design.**

- In a git project, record a tree at the start and end of each top-level turn,
  using a **private index and private object directory** in the session's state
  folder: `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, and
  `GIT_ALTERNATE_OBJECT_DIRECTORIES` pointing at the repository. Then
  `git add -A` and `git write-tree`. The user's index, refs, stash and object
  store are not written.
- Store `{task_id, prompt_index, tree_before, tree_after, skipped[]}` in the
  session's state folder, never derived from the transcript.
- `diff(before, after)` of a turn is what changed *during* it;
  `diff(after_n, before_n+1)` is what changed *between* turns. Restore only
  paths changed during the dropped turns. A path also changed between turns,
  or since the last snapshot, is a **conflict**: listed and left alone unless
  the user confirms.
- `/rewind <n>` previews files and line counts, then offers both,
  conversation, or files. Snapshot first, so a rewind can itself be undone.
  Restore what is possible and list failures.
- API: `POST /v1/sessions/{id}/rewind`
  `{prompt, scope: both|conversation|files, dry_run, force}`. This also moves
  the cut out of the TUI and onto the server.
- Setting `fileSnapshots` (default to be decided; I suggest on in git
  projects), a size cap for untracked files, and age/size pruning.

**Files.** New `internal/snapshot/`; `internal/server/executor.go` (around the
run); `internal/api/routes_sessions.go`; `internal/client/`;
`internal/tui/rewind_cmd.go`; `internal/config/settings.go`; docs.

**Risks.** Ignored files are not captured, so say so in the preview.
"During a turn" is not proof of authorship: a person or another session may
edit the same folder meanwhile. `git add` runs configured clean filters (LFS)
and may use fsmonitor, so disable fsmonitor and test filters. Submodules are
recorded as links only. A tree may refer to repository objects that a later
`git gc` removes, so check objects before restoring. Outside git, report the
feature as unavailable.

**Probe done here.** With a private index and object directory, `add -A` plus
`write-tree` took 5 ms on this repository (1,090 files, warm index, clean
tree). In a scratch repo a private index alone captured modified and untracked
files, skipped ignored ones, and left `git status` unchanged. Large, dirty or
cold repositories were not measured; that is the PRD's first gate.

**Tests, no network.** Temp repos: modify/add/delete/rename/mode/symlink;
ignored and oversized files; between-turn conflict; interrupted run; byte
comparison of the user's `.git/index` and refs before and after; restore, then
undo; fake provider issuing `sed -i`.

### C2. Command hooks, a deliberately small set — M (first phase)

**Value.** Teams get enforceable policy, audit and notification without a
fork. Permission rules match text; a hook can decide with a program.

**Fit.** It is a constraint point owned by the operator, off when
unconfigured, and prescribes nothing. Qoder's 29 events and four handler types
are the opposite of our rule. One handler type is enough, since a command can
call `curl` or `onlybash -p`.

**Design.** Use the Claude Code-compatible `hooks` key we already accept, with
`type: "command"` only.

- **Phase 1 events:** `PreToolUse` (deny, or force a prompt),
  `PostToolUse` (add context), `PermissionRequest` (allow or deny instead of
  the dialog), `Notification`.
  **Phase 2, if wanted:** `UserPromptSubmit`, `SessionStart`, and `Stop` with
  a continuation cap.
- JSON on stdin; exit 0 or 2 as in 3.2; deny > ask > allow. A PreToolUse
  `allow` must **not** override a deny rule, plan mode or a mode ceiling.
- Deny holds in bypass mode. For PreToolUse, a timeout, crash or bad JSON
  **denies**, with the reason; for other events it is logged. Default timeout
  60 s, charged to the run's wall time, cancelled with the run.
- Unsupported events and types are reported by `onlybash config` and
  `doctor`, never silently dropped.
- **Trust:** user and managed hooks run. Hooks in a repository's shared
  settings need approval of their exact content, as `.mcp.json` servers do;
  a changed hook asks again. Minimal environment, no provider keys. A managed
  switch can allow managed hooks only.

**Files.** New `internal/hooks/`; `internal/runtime/permissions.go` (`permit`,
`ask`); `internal/runtime/loop.go` (`runToolCall`);
`internal/runtime/parallel_tools.go` (a call a hook may stop is not
pre-approved); `internal/config/{settings,claudecode}.go`; the approval UI;
docs.

**Risks.** Existing files with a `hooks` key would start executing after an
upgrade, so ship with explicit enablement and a notice. Hook latency lands on
every call. Subagents and Docker runs need a stated rule; run hooks on the
host, for children too. Hook output is untrusted text to the model.

**Tests, no network.** Temp scripts for each exit code, bad JSON, timeout with
a surviving grandchild, conflicting decisions, bypass mode, unapproved and
changed project hooks, parallel calls, subagents.

### C3. Background commands that report matching lines — S/M

**Value.** The agent can watch CI, a dev server or a log and react, instead of
sleeping, polling, or hearing only at exit.

**Fit.** A parameter on `bash`, not a `Monitor` tool. The model writes the
filter in shell.

**Design.** Add `notify_on` (RE2) to `bash`, valid only with
`run_in_background`. Complete matching lines are queued through the existing
`Shells.Notify` path and reach the model at the next tool boundary, or start a
turn in an idle TUI as shell completion does now
(`internal/tui/bgshells.go:146`). Batch lines for about 2 s; cap each notice
at 20 lines and 4 KiB. After a cap on wakes per shell, stop notifying and say
so once; the command keeps running. Lines are marked as command output, not
instructions. `kill_shell` stops it.

**Files.** `internal/runtime/{shells,tools_bash}.go`,
`internal/tui/bgshells.go`, `internal/api/routes_shells.go`, docs.

**Risks.** Wakes cost tokens, so the cap matters most. The idle wake is
client-driven today: a session with no TUI attached would not wake, and that
must be documented or moved to the server. A match and the exit should not
wake twice.

**Tests, no network.** Shell loops with split writes, no trailing newline,
floods, CRLF, match then exit, bad regex, and a fake clock for batching.

### C4. An index of scoped instruction files — S

**Value.** Large repositories can keep detailed rules out of every prompt.

**Fit.** Qoder's `model_decision` trigger is progressive disclosure: name the
file, let the model `cat` it. Its glob trigger relies on a read tool, and
guessing paths from bash commands would be fragile, so leave that out.

**Design.** Discover `.onlybash/rules/**/*.md`, plus nested `AGENTS.md` below
the working directory. Files with `description` or `paths` frontmatter
contribute one line each (path, description, globs) to the instructions block;
a rule with neither loads in full, as now. Cap the index at 4 KiB inside the
existing 48 KiB, deterministic order, and say how many were omitted. Compute
once per run so the prompt stays cache-stable (PRD-044). `/memory` lists them.

**Files.** `internal/memory/memory.go`, `internal/config/memory.go`,
`internal/runtime/prompt*.go`, `internal/tui/memory.go`, docs.

**Risks.** The model may not read a relevant rule; hard requirements belong in
permissions or hooks. Bound the walk and honour .gitignore. Reading
`.qoder/rules` or `.claude/rules` for compatibility is a separate decision.

**Tests, no network.** Golden prompt, caps, malformed frontmatter, symlink
escape, byte-identical prompt across turns.

### C5. MCP tools through `bash` — L, spike first

**Value.** Large MCP servers cost context on every request, and results could
be piped through `jq` instead of passing through the model.

**Fit.** The closest match to "one general tool", and a simpler answer than
CodeMode's extra scripting tool.

**Design.** Opt-in `mcpMode: "bash"`: send server names and tool counts only.
The agent runs `onlybash mcp tools [server] [--schema tool]` and
`onlybash mcp call server tool '<json>'`. Calls go over the session's control
socket to the daemon, which uses its live connection and applies the same
`permit` check for `mcp__server__tool`.

**Risks.** The security boundary is the hard part. The call arrives from
inside a running `bash` call, so it must be bound to that run by a short-lived
token; `Bash(onlybash *)` must never imply MCP approval; prompts may nest; the
Docker executor has neither the binary nor the socket. Prompt caching may
already make the schemas cheap.

**Spike gate.** Measure schema bytes and cached cost with 1, 5 and 20 servers.
Stop if the saving is small.

**Tests, no network.** In-process stdio MCP server; deny/ask rules; expired
and foreign tokens; cancellation; large results.

### Small additions

- **S1, model per purpose (S):** settings `models.compact`,
  `models.webFetch`, `models.subagent`, checked against `availableModels`.
  Static choice only. A smaller compaction model may lack the context window,
  so fall back to the session's model.
- **S2, `.worktreeinclude` (S):** copy files that match and are git-ignored
  into new worktrees, from both creation paths. Refuse symlinks and paths
  outside the repository, and list copied names. For subagents it should be
  opt-in, because it hands them secrets.

Suggested order: **C1, C3, C4, C2, C5**. C2 ranks second on value but needs
the most security review. S1 and S2 fit anywhere.

### Rejected

| Feature | Why |
| --- | --- |
| Repo Wiki, Knowledge Cards | Fixed generation pipeline, recurring cost, and prose that drifts from code. A skill can write docs to the repo |
| Cloud embedding index | Uploads code; adds a service and a bespoke search tool where `rg` works |
| Quest, Forge, `/quest` | Prescribed stages. Goal-max already covers opt-in staged work |
| Auto model routing | Unpublished server-side logic; hides cost and model choice. S1 is the transparent part |
| Model-based auto mode | Extra latency and spend per call, non-deterministic. C2 lets those who want it add one |
| JavaScript workflows | A second runtime. `bash` with `onlybash -p` and `--json-schema`, or `task`, composes the same |
| Built-in review, security scan | Good prompts, wrong layer: ship as skills. Three lenses, then merge with evidence, is a sound recipe |
| 25 other hook events; http, prompt and agent handlers | Surface without new power; a command can do each |
| Loop and cron | OS cron plus `onlybash -p` works. A server-side timer needs its own study of unattended spend and approvals |
| Typed topic memory | More structure than the 8 KiB note has been shown to need |
| Insights, Better Harness | Useful offline analysis; belongs in a skill or separate tool |

## 6. Not verified

- No product was run; every behaviour is as documented.
- CodeMode's script language and sandbox, Monitor's limits, auto-routing
  logic, and the PreToolUse failure rule are undocumented or unclear.
- Snapshot cost on large or dirty repositories, and the token savings claimed
  for C4 and C5, are unmeasured.
- Changelog entries before 1.1.0 were searched by keyword, not read through.
