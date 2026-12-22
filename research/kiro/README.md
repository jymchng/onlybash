# Kiro: features OnlyBash could use

Studied 2026-12-22 for the PRD series. Nothing of Kiro was run or signed in
to; this is a study of its documentation and public repositories.

## 1. What it is, version, sources

Kiro is AWS's coding agent: an IDE, a CLI, web and mobile clients, and Kiro
Crew (a persistent multi-agent workspace). The clients share one
agent harness reached over ACP (called "V3" in the CLI, its default since 3.0) ([how Kiro works][how]).

| Item | Value |
| --- | --- |
| CLI studied | 3.13.0, released 2026-12-18 ([changelog][cl313]) |
| IDE studied | 1.7.54, released 2026-12-17 ([changelog][cl]) |
| Docs read | `llms-full.txt`, downloaded 2026-12-22 (57,186 lines); pages carry their own "last updated" date |
| Source | IDE and CLI are **proprietary** ("AWS Content", [license]). `kirodotdev/Kiro` @ `efac9e3` is an issue tracker, not the source |
| Open repositories | `kirodotdev/powers` @ `7b2b44a` (licence per power); `kirodotdev/KiroCrew` (Apache-2.0, not studied) |

**Evidence labels.** *Verified* means I read it in the linked official page.
It does not mean I saw it work: every behaviour below is the vendor's
description. *Not confirmed* marks what the pages leave open. No second-hand
sources were used. OnlyBash claims were checked at `3c1a45e`.

## 2. Distinctive features

All verified in the linked page.

| Feature | In one line | Source |
| --- | --- | --- |
| Specs | `requirements.md`/`bugfix.md`, `design.md`, `tasks.md` in `.kiro/specs/<name>/`, with approval between phases | [specs] |
| EARS requirements | `WHEN … THE SYSTEM SHALL …`; bug specs add `SHALL CONTINUE TO` for behaviour that must not change | [ears], [bugfix] |
| Property tests from requirements | Requirements become executable properties, linked to requirement and task. IDE only | [correct] |
| Requirements analysis | Cross-requirement check for contradictions and gaps, answered as questions | [analyze] |
| Task waves | Independent tasks run concurrently, dependent ones in later waves | [specs] |
| Steering inclusion modes | `always`, `fileMatch`, `manual`, `auto`; live `#[[file:…]]` references | [steering] |
| Hooks | JSON files; 15+ triggers, including file and compaction events; can block, rewrite, answer a prompt or report a finding | [hooktypes] |
| Checkpoints | Restore files and conversation together | [checkpoints] |
| Tangents | Nested side conversations whose findings can be merged back as a summary | [tangent] |
| Workflows | Declarative graphs: step, sequence, repeat, parallel, watch. Off by default | [wf], [wfauth] |
| `watch` nodes | Poll a PR or any program with no model turns while idle | [wfauth] |
| Powers | Plugins (MCP + skills + hooks) loaded when keywords match | [powers] |
| Approve for me | A classifier judges only what no rule settles, with a circuit breaker | [perms] |
| Command sandbox | Seatbelt, Bubblewrap or Windows backend around shell commands. Off by default | [sandbox] |
| Validation sub-agent | Fresh-context check of up to five claims, then one correction pass. Gradual rollout | [builtin] |
| Knowledge bases | Local BM25 or MiniLM index, searched on demand | [knowledge] |
| Memory | Typed records scoped to repository or global; off by default in the IDE | [memory] |

Already in OnlyBash, so skipped: skills, MCP, sub-agents, plan mode,
compaction, background commands, mid-turn messages, `/goal`, conversation
fork, hub, headless mode, effort levels.

## 3. Mechanics

### 3.1 Specs

Three artifacts, one per phase. Feature specs run requirements-first or
design-first; the choice is fixed when the spec is created ([best practices][specbp]).
*Quick Spec* asks its questions up front, then writes all three files without
gates ([quick]). `/spec new <name>`, `/spec run <name>` and
`/spec analyze_requirements [name]` drive it in the CLI ([specs], [analyze]).

- **Bug specs** record current behaviour, expected behaviour and unchanged
  behaviour. The design names properties for three claims: the bug exists
  today, the fix works, and unrelated behaviour is intact ([bugfix]).
- **Tasks.** A parent completes when its required sub-tasks do; sub-tasks
  marked `*` are optional ([specs]). Property tests are optional by default.
- **A failing property** is reported with a shrunk counter-example, and the
  user chooses to fix the code, the test or the requirement ([correct]).
- **Not confirmed:** the exact `tasks.md` grammar (checkbox and
  requirement-reference syntax) and how dependencies between tasks are
  derived. The docs describe both only in prose.

**Compared with goal-max.**

| | Kiro spec | goal-max |
| --- | --- | --- |
| Durable plan | Markdown in the repository, reviewable in a PR | Goal records in the workflow store |
| Human gates | After each document | Clarify questions; edits at any time |
| Phase change | Conversation and UI | Only a successful tool call (stronger) |
| Plan changes mid-run | Edit the file, then sync | Typed operations with receipts (stronger) |
| Order | Dependency waves | Strictly sequential |
| Definition of done | EARS criterion, optionally an executable property | Free text; the model says `satisfied=true` with prose evidence |
| Bug fixes | Must-not-change behaviour is written down | Nothing specific |

The gap worth closing is the last-but-one row. `verify_goal` checks that
evidence is non-empty, never that it is true
(`internal/workflow/goalflow/tools.go:232-256`). The three-document ceremony
is not worth copying: it is a methodology, and a skill can supply it.

### 3.2 Steering

Markdown in `.kiro/steering/` or `~/.kiro/steering/`, with YAML front matter
that must be the first thing in the file ([steering]):

| `inclusion` | Other fields | Loaded |
| --- | --- | --- |
| `always` (default) | | every interaction |
| `fileMatch` | `fileMatchPattern`: a glob or an array | when working with a matching file |
| `manual` | | on `#name` or `/name` |
| `auto` | `name`, `description` (both required) | when the request matches the description |

- Workspace files win over global ones when they conflict.
- `AGENTS.md` is always included and is also found in subdirectories.
- `#[[file:path]]`, `:line`, `:start-end` and `#[[folder:path]]` pull in live
  text, subject to read permissions. A broken reference leaves a visible
  marker.
- Warnings appear above 40,000 characters for one file or 100,000 in total.
  They only report; the text is still sent.
- An untrusted workspace's steering is not loaded ([perms]).

### 3.3 Hooks

`.kiro/hooks/*.json` in a project and `~/.kiro/hooks/` globally ([hooks]):

```json
{"version": "v1", "hooks": [{"name": "lint", "trigger": "PostFileSave",
  "matcher": "\\.ts$", "action": {"type": "command", "command": "npx eslint"}}]}
```

Other fields: `description`, `timeout` (seconds, default 60, 0 = none),
`enabled` (default true) and, on `Stop`, `confirm`. The actions page gives a
CLI default of 30 s and a `timeout_ms` field, so the documentation disagrees
with itself ([hookact]). An `agent` action injects a prompt instead.

The event arrives as JSON on stdin: `hook_event_name`, `cwd`, `session_id`,
plus trigger fields. Exit codes differ by trigger ([hooktypes]):

| Trigger | Exit 0 | Exit 2 | Other |
| --- | --- | --- | --- |
| `UserPromptSubmit` | stdout becomes context, or a JSON block | prompt rejected | prompt sent, output dropped |
| `PreToolUse` | allow, or a JSON decision | blocked, stderr to the model | warn, allow |
| `PermissionRequest` | JSON `allow`/`deny`, else prompt | deny | prompt |
| `PostToolUse` | optional JSON finding | stderr to the model as a finding | warn |
| `Stop`, `SubagentStop` | finished, or JSON `block` = continue | informational | **exit 1 continues**, stderr is the reason |
| `PreCompact` | continue, stdout is context | cancel compaction | not documented |
| `PostCompact` | gets `summary` and `summary_path` | | |

Also `SessionStart`, `SessionEnd`, file create/save/delete and pre/post task
execution. Details worth keeping:

- `PreToolUse` JSON is `permissionDecision` (`allow`/`ask`/`deny`), a reason
  and `updatedInput`, which replaces the whole input. `deny` beats `ask`,
  which beats `allow`. A rewrite cancels an earlier hook's `allow`.
- A hook's `allow` covers one call and never overrides a policy `deny`.
- `matcher` for compaction selects `manual`, `auto`, `overflow` or
  `model_handoff`. Session hooks can select `main`, `subagent` or
  `workflow_step`.
- Output over 3,000 characters is saved to a file; the model gets the start
  and the path.
- **File triggers fire only for the agent's changes**, not manual edits. The
  page does not say whether changes made by a shell command count.
- Writes to the `hooks` directory always prompt, whatever the allow rules
  ([perms]).

### 3.4 Checkpoints and rewind

Two designs ([checkpoints]):

- **IDE:** a checkpoint per prompt. *Restore* rewinds files and conversation
  together. It copies a file when a built-in edit tool changes it, so
  **changes made by shell commands or MCP tools are not tracked**, and a
  manual edit made after the copy is lost on restore.
- **CLI (V2 harness, experimental):** a temporary shadow bare Git repository,
  deleted when the session ends. `/checkpoint list|expand|diff|restore|clean`.
  A soft restore keeps files created later; `--hard` deletes them. The table
  marks this as V2 only, so the default V3 harness has no file restore.

`/rewind` in the CLI forks the conversation and never touches files.

### 3.5 Tangents

`/tangent [name]` opens a side session that inherits the history; tangents
nest. `/tangent merge [dest]` runs one summary turn inside the tangent and
sends only that summary to the parent, `root` or a named session. The tangent
is kept. An unknown destination is an error ([tangent]).

### 3.6 Workflows and `watch`

JSON or YAML recipes in `.kiro/workflows/`; at most 50 steps and 8 levels.
Each step is a fresh session. `repeat` needs `maxIterations` and an
`onMaxIterations` of `abort`, `continue` or `pause`; `parallel` has a
`joinPolicy` of `all`, `allSettled` or `any` ([wfauth]). Two ideas stand out.

**A gate reads evidence, not prose.** `stopCondition.fileCheck` compares a
JSON file's value at `jsonPath` with an expected `value`.

**`watch` with `handler: "command"`.** The program runs once per poll:

- stdin: `{"cursor", "config", "workspacePath", "additionalDirectories"}`;
  the first cursor is `null`.
- stdout: `{"outcome": "idle"|"new-activity"|"terminal-state", "cursor", "payload"?}`.
- The cursor is opaque, required, and survives a resume.
- `pollIntervalSec` defaults to 60 (minimum 10); `commandTimeoutSec` is
  optional; `idleTimeoutSec` ends a watch that stays quiet.
- Exit 2, 126 or 127, or malformed output on exit 0, fails the watch. Any
  other failure counts as an idle poll and is retried.
- Each run goes through the launching session's permissions and sandbox.
- Delivery is at least once. The payload has no size cap.

### 3.7 Permissions, powers, knowledge

- Effects rank `deny > ask > allow > evaluate`. `evaluate` is the classifier.
  Since 3.13.0 it asks the user after 1 blocked step in a row or 20 blocks in
  total, both configurable ([perms]).
- Per-project permission rules live outside the repository, so a clone cannot
  grant itself anything. Trust is stored outside it too.
- A recursive delete of root or home is refused even against an `allow` rule.
- Powers use the Agent Plugins format: `plugin.json` with `keywords`, plus
  `skills/`, `mcp.json` and `hooks.json` ([powercreate]).
- Knowledge: `/knowledge add --name N --path P [--include] [--exclude]
  [--index-type Fast|Best]` ([knowledge]).

## 4. Gap table

| Feature | OnlyBash today | Verdict |
| --- | --- | --- |
| File restore | `/rewind` cuts the transcript only (`internal/tui/rewind_cmd.go:24-28`). `Checkpoint.WorkspaceRef` holds a path, not a snapshot (`internal/runtime/loop.go:839`) | **Missing. Candidate 1** |
| Hooks | `hooks` is accepted and ignored (`internal/config/claudecode.go:45`) | **Missing. Candidate 2** |
| Executable definition of done | Prose evidence (`goalflow/tools.go:232-256`); `/goal` asks a model to read the transcript (`internal/runtime/goal.go:32`) | **Missing. Candidate 3** |
| Import a task list as goals | One goal per line (`cmd/onlybash/cli_goalflow.go:75`); a `- [ ]` line keeps its marker in the text | Partial. In candidate 3 |
| Path-scoped instructions | Files from the repository root down to the start folder, all loaded (`internal/memory/memory.go:94-118`); 16 KiB each, 48 KiB total (`:21-22`) | **Missing. Candidate 4** |
| `manual`, `auto` steering | Skills with `disable-model-invocation` and `description` (`internal/skills/skills.go:53-74`) | Have it |
| Wait on an external event | A background command reports only when it ends. An idle session is woken by the open TUI (`internal/tui/bgshells.go:142-147`), not by the daemon | **Partial. Candidate 5** |
| Tangent | `/branch` copies the session (`internal/tui/side_cmds.go:117`); `/btw` asks aside. No merge back | Partial. Small add-on |
| Specs, EARS, waves | goal-max (`internal/workflow/goalflow`) | Not in the runtime; see section 6 |
| Declarative workflows | Go code only (`internal/workflow/workflow.go`); an authoring language is a non-goal of PRD-018 | Rejected for now |
| OS command sandbox | Docker or local; no Bubblewrap, Landlock or Seatbelt in `internal/sandbox` | Missing; other studies cover it better |
| Classifier approvals | `auto` mode uses fixed patterns (`internal/runtime/permissions.go:234-249`) | Missing; same note |

## 5. Ranked candidates

### 1. Workspace snapshots, with files restored by `/rewind` — M

**Value.** Undo what the agent did to files. This matters more here than in
Kiro: OnlyBash's agent changes files only through `bash`, which is exactly
what Kiro's IDE checkpoints miss.

**Why it fits.** Infrastructure state, invisible to the model. No prompt text,
no tool, no required step.

**Design.**

- New `internal/snapshot`: a bare shadow repository per project in
  `$ONLYBASH_DATA_DIR/snapshots/<project-hash>.git`, mode 0700, with its own
  index per session. The project's `.git` is never written.
- A snapshot is `git add -A` and `git write-tree` with `GIT_DIR`,
  `GIT_WORK_TREE` and `GIT_INDEX_FILE` set. Isolate it from the user's Git:
  `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_SYSTEM=/dev/null`,
  `core.hooksPath=/dev/null`, `core.autocrlf=false`.
- Take one before and one after each top-level task. The pair shows the
  turn's own changes and reveals later manual edits. Keep trees reachable
  with refs under `refs/onlybash/<session>/<task>/{before,after}`.
- `/rewind n` asks: conversation, files, or both; files are never restored
  silently. Restore first takes a safety snapshot, so it can be undone.
- A file whose content differs from the last `after` tree was changed by
  someone else. List it and skip it unless the user forces it.
- API: `GET /v1/sessions/{id}/snapshots`, `…/{snap}/diff`, `POST …/restore`.
- Settings: `fileSnapshots` (default to be decided by the owner),
  `snapshotRetentionDays`, and limits on file size and file count. Over a
  limit, skip the snapshot and say so once.

**Cost.** Measured on this repository (1,090 files) in one quick run: 0.41 s
for the first snapshot, about 8 ms for each unchanged repeat, 6.6 MB on disk.
A large repository was not measured.

**Files.** `internal/snapshot/` (new), `internal/server/executor.go`,
`internal/api/`, `internal/client/`, `internal/tui/rewind_cmd.go`,
`internal/config/`, `docs/`.

**Risks.** Ignored files (build output, `.env`) are not restored, and an
untracked secret that is not ignored is copied into the data directory.
Submodules and nested repositories are not covered. Commits, pushes and
databases are not undone, and the UI must say so. Two sessions in one folder
can overlap, which the changed-since check catches per file. Refuse to
snapshot a home directory or `/`.

**Tests.** Temporary directories and local `git`: create, edit, delete and
rename through a fake `bash` turn; a manual edit is kept; the project's index
and `HEAD` are byte-identical afterwards; restore, then undo it. Skip when
`git` is absent.

### 2. Command hooks — L (first slice M)

**Value.** Users enforce their own rules without asking the model: format
after a change, refuse a command, add context, stop a turn that leaves tests
failing.

**Why it fits.** The workflow belongs to the user and lives in their settings;
the runtime only provides the events. With none configured, a run must be
byte-identical to today's. Leave out Kiro's `agent` action: a command can
return text, so it adds nothing but a way to script prompts.

**Design.**

- Read the `hooks` key OnlyBash already accepts from shared Claude Code
  settings, rather than invent a second file format. The Claude Code study
  owns the exact shape; Kiro contributes the semantics below.
- Slice 1: `PreToolUse`, `PostToolUse`, `UserPromptSubmit`, `Stop`. Slice 2:
  `SessionStart`, `SessionEnd`, `SubagentStop`, `PreCompact`, `PostCompact`,
  `PermissionRequest`.
- Slice 3: `FilesChanged`, once per tool round, with the created, modified and
  deleted paths. It comes from candidate 1's snapshot diff, so it covers
  `bash`, and it fires once instead of once per file.
- `PreToolUse` runs before `permit`. A hook `allow` answers an ordinary
  prompt for that call; deny rules, plan mode and a workflow's mode ceiling
  still win. An `updatedInput` is re-checked by the same rules.
- Findings go beside the tool result. Hook text is labelled as hook output,
  and long output is spilled to a file as PRD-046 does.
- A `Stop` hook may continue the run at most N times in a row (default 5).
  Run budgets still apply.
- Emit `hook.started` and `hook.completed` with name, exit code and duration.

**Security.** OnlyBash has no folder trust and a committed settings file may
only narrow permissions. A committed hook is arbitrary code, so it must not
run until the user approves it, keyed by a hash of its definition, as project
MCP servers are approved (`internal/config/mcp.go:144`). An edited hook asks
again. The hash covers the definition, not a script it calls; say so. Hooks
run with the environment allow-list and never on a remote host by default.

**Files.** `internal/hooks/` (new), `internal/runtime/loop.go` (run start,
`runToolCall`, turn end, `compactRun`), `internal/runtime/parallel_tools.go`,
`internal/runtime/permissions.go`, `internal/config/`,
`internal/server/executor.go`, `internal/tui/`, `docs/`.

**Risks.** Slow hooks (timeouts, visible names), endless `Stop` loops (the
cap), and parallel read-only calls: a call with a matching hook should run
alone.

**Tests.** Fake provider and small shell scripts: a table of trigger × exit
code; deny beats a hook's allow; a rewrite is re-checked; an unapproved
project hook does not run; timeout and cancellation; a golden test for a run
without hooks.

### 3. Goals with executable checks, and task-list import — M

**Value.** goal-max is left running unattended, so "done" should not rest on
the model's word. This is the useful core of Kiro's property tests and
`fileCheck`, without its document ceremony.

**Why it fits.** Confined to goal-max, which is opt-in, and optional per goal.
It gates a claim; it does not tell the model how to work.

**Design.**

- `Goal` gains an optional `check {command, timeout_seconds, source}` and
  `check_result {exit_code, output_tail, ran_at}`.
- `finalize_goals`, `append_goal` and `insert_goal` accept `check`. The person
  can set one with `onlybash goal-max check RUN_ID N -- CMD` and in the Goals
  tab. **The model cannot change or remove a check set by the person.**
- On `verify_goal(satisfied=true)` the daemon runs the check through the
  session's executor and permission rules. Exit 0 records the verdict.
  Anything else returns `check_failed` with the output's tail and keeps the
  phase open, so the model can fix its approach or call `satisfied=false`.
- Exits 126 and 127, a timeout or a permission refusal are reported as "could
  not check", not as a failed goal. The existing attempt budget then leads to
  the give-up question.
- Optional `must_fail_first`: run the check once before implementation and
  record the result. This is the bug-spec idea that a test should show the bug
  before the fix. A pass is reported to the model, not treated as an error.
- `--goal-max-goals FILE` learns Markdown task lists: `- [ ]` items become
  goals, `- [x]` items are skipped, and nested items join their parent's
  text. Recognise a trailing `(check: \`cmd\`)`. This also reads a typical
  Kiro `tasks.md`, but confirm its grammar with a real file first (3.1).

**Files.** `internal/workflow/goalflow/{goals,tools,prompts,flow}.go`, the
snapshot codec (PRD-022), `internal/server/workflow.go`, `internal/api/`,
`cmd/onlybash/cli_goalflow.go`, `internal/tui/goalflow.go`, PRDs 019 and 020.

**Risks.** The model can write a trivial check, so show its source and command
in the receipt. `transition` holds the run lock while a tool body runs
(`goalflow/tools.go:82-111`); **the check must run outside that lock**, then
re-validate the phase and revision before recording. A check that outlives a
daemon restart is simply run again.

**Tests.** Scripted provider: pass; fail then fix; exit 127; timeout; pause
during a check; goal deleted during a check; crash between check and save; old
snapshots still decode. Golden test: a goal without a check behaves as today.

### 4. Path-scoped instructions — M

**Value.** Large repositories need local rules without paying for them on
every request, and today everything competes for 48 KiB.

**Why it fits.** It delivers user-written context when it becomes relevant. It
adds no instruction of OnlyBash's own. Of Kiro's four modes only `fileMatch`
is new; skills already cover `manual` and `auto`.

**Design.**

- Sources: `.onlybash/rules/*.md` with a `paths:` glob or list, and an
  `AGENTS.md`/`CLAUDE.md` in a subdirectory, scoped to that subdirectory.
  Agree the format with the Claude Code study, whose rules files are similar.
- A rule loads once per session, when a tool call touches a matching path. It
  is appended after that call's result through the turn-context mechanism
  (`internal/runtime/turn_context.go`), so the cached prefix does not change
  (PRD-044). After compaction it may load again.
- **Finding touched paths is the hard part**, because the only file tool is
  `bash`. Use existing paths named in the command, plus changed paths from
  candidate 1 when it is on. Never execute or expand anything to find out.
- `/memory` and `/context` list each scoped file, whether it loaded, and why.
- Budget: the same 16 KiB per file and a separate 32 KiB per session. When it
  is used up, name the remaining files instead of loading them.

**Files.** `internal/memory/`, `internal/runtime/{loop,turn_context,tools_memory}.go`,
`internal/config/`, `internal/tui/{memory,extra_cmds}.go`, `docs/`.

**Risks.** Path detection misses `cd x && cat y` and globs unless handled, and
false matches cost context. A rule can arrive after the first read, though
usually before the first edit. Symlinks must not lead outside the project.

**Tests.** A table of commands to paths; a rule loads once, survives resume
and reloads after compaction; the request prefix stays byte-identical;
budgets; a symlink outside the project.

### 5. Durable watches — M

**Value.** "Tell me when CI fails or a review arrives" with no model turns
while nothing happens, even with the terminal closed. Today a shell loop can
wait for one event, but it must end to report, dies with the daemon, and does
not wake a session nobody has open.

**Why it fits.** An event source, not a procedure. The model or the person
decides what to watch and how to respond.

**Design.**

- Kiro's `command` protocol (3.6): cursor in, outcome out. No GitHub handler;
  a script using `gh` can be a skill.
- One tool, `watch {command, interval_seconds, idle_timeout_seconds,
  description}`, stopped with `kill_shell`. Offer it only when setting
  `watches` is on (default off), to keep the tool list small.
- Persist the watch and its cursor in the store; re-arm when the daemon
  starts. Save the notice and the new cursor together, before delivery.
- Deliver through `Shells.Notify`. When the session is idle, start a turn as
  `notifySpawner: "turn"` does (`internal/server/spawner.go:707-717`).
- Limits: interval at least 10 s, 5 watches per session, 16 KiB of payload,
  maximum lifetime (7 days), and maximum turns started per hour. The last one
  bounds spending while nobody is looking.
- A live watch keeps the daemon up, as running shells do
  (`internal/server/server.go:257`).

**Files.** `internal/watch/` (new), `internal/store/`,
`internal/server/{server,executor,messenger}.go`, `internal/runtime/`,
`internal/api/`, `internal/tui/bgshells.go`, `docs/`.

**Risks.** Unattended spending; prompt injection, because payloads are
outside text (label them as data and keep the session's permission mode); and
duplicate delivery after a crash (stated in the notice).

**Tests.** Fake clock and scripts: idle, activity, terminal and malformed
output; exit codes; the cursor survives a restart; an idle session gets one
turn and a busy one gets a notice; the hourly cap.

### Order

1 → 2 (slice 1) → 3 → 4 → 5. Candidate 3 depends on nothing and can go in
parallel. The file parts of 2 and 4 use 1.

**Small add-on, S:** `/branch merge` — summarise a branch and deliver it to
the session it came from. It needs a recorded parent session, which `/branch`
does not store today.

## 6. Rejected

| Idea | Reason |
| --- | --- |
| Requirements → design → tasks as a runtime mode | It prescribes a workflow. Ship it as an example skill, with goal-max taking the task list (candidate 3) |
| Enforcing EARS | A writing style; a skill can teach it |
| Built-in property-test generation | Language-specific, and the model can already write such tests; candidate 3 runs them |
| Automatic validation sub-agent | "Always check after a big change" is workflow. A user can get it from a `Stop` hook |
| Dependency waves in goal-max | Parallel writers in one folder conflict; the run is one session by design. Revisit with worktrees |
| Workflow recipe language | Large, and a stated non-goal of PRD-018. Candidates 2, 3 and 5 give most of the value |
| Powers and keyword activation | Skills and MCP cover the content; keyword matching is a worse trigger than the model's judgement |
| Knowledge bases | `rg` over files does the lexical part; embeddings add a model and an index to maintain |
| Typed or synced memory | `auto_memory` covers the need; sync needs a hosted service |
| Capability-based permission file | OnlyBash uses Claude Code's rule format on purpose |
| OS sandbox, classifier approvals | Worth having, but other products studied in this series document them better |

## 7. Not verified

- No Kiro behaviour was observed running. Documentation can be ahead of or
  behind the product, as the two hook timeout defaults show.
- The `tasks.md` grammar and how task dependencies are found.
- Whether file hooks fire for files changed by a shell command.
- Kiro Crew was not studied.
- Snapshot cost on a large repository.

[how]: https://kiro.dev/docs/how-kiro-works/
[cl]: https://kiro.dev/changelog/
[cl313]: https://kiro.dev/changelog/cli/3-13/
[license]: https://kiro.dev/license/
[specs]: https://kiro.dev/docs/specs/
[ears]: https://kiro.dev/docs/specs/feature-specs/
[specbp]: https://kiro.dev/docs/specs/best-practices/
[quick]: https://kiro.dev/docs/specs/quick-spec/
[bugfix]: https://kiro.dev/docs/specs/bugfix-specs/
[correct]: https://kiro.dev/docs/specs/correctness/
[analyze]: https://kiro.dev/docs/specs/analyze-requirements/
[steering]: https://kiro.dev/docs/steering/
[hooks]: https://kiro.dev/docs/hooks/
[hooktypes]: https://kiro.dev/docs/hooks/types/
[hookact]: https://kiro.dev/docs/hooks/actions/
[checkpoints]: https://kiro.dev/docs/checkpoints/
[tangent]: https://kiro.dev/docs/cli/chat/tangent/
[wf]: https://kiro.dev/docs/workflows/
[wfauth]: https://kiro.dev/docs/workflows/authoring/
[powers]: https://kiro.dev/docs/powers/
[powercreate]: https://kiro.dev/docs/powers/create/
[perms]: https://kiro.dev/docs/permissions/
[sandbox]: https://kiro.dev/docs/sandbox/
[builtin]: https://kiro.dev/docs/custom-agents/built-in/
[knowledge]: https://kiro.dev/docs/cli/experimental/knowledge-management/
[memory]: https://kiro.dev/docs/memory/
