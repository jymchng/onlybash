# PRD-009: `spawn_session` — start a top-level local session from a tool call

Status: proposed · Wave 1 · Depends on: — · Enables: 010, 012, 015

## Problem

A run can start a subagent (`task`): a child that inherits the project,
works under the parent's permission mode, reports back once and disappears
from view when done. It cannot start a **session**: an independent
conversation the person can see in the agents hub, attach to, continue and
resume, in another folder or with another model. Today only the CLI does
that (`onlybash --bg`, `cmd/onlybash/cli_chat.go:548-561`: create a project
session, mark it background, submit its first task with
`project_dir` and `interactive` metadata). Asked to "start a session in
~/src/api that upgrades the Go toolchain and leave it running", the model can
only print the command for the person to run.

## Goal

One tool call starts a background session on this daemon, with a first
prompt, and returns its id and name at once. The session is
indistinguishable from one started with `onlybash --bg`: listed in the
agents hub and `onlybash agents`, attachable with `onlybash attach`,
resumable with `--resume`.

## Non-goals

Remote hosts (012). Lineage-based notifications and control (010).
Replacing `task`: subagents stay the way to split work inside one
conversation.

## Design

1. **Tool.** `spawn_session`, registered when the run has a `SessionSpawner`
   (injected like `Delegator` and `Messenger`; `runtime.Config.Spawner`).

   ```go
   type SpawnRequest struct {
       Prompt         string // first message, required
       Name           string // display name (hub, attach); optional
       ProjectDir     string // absolute or relative to the run's workspace; default: the run's project dir
       Model          string // optional; "provider/model" or a model the provider offers
       Effort         string // optional: low…max
       PermissionMode string // optional; default: the project's default mode, as for any new session
       Isolation      string // "worktree" | "none" (default: none; a project folder is the session's own)
       Host           string // "" = this daemon (remote: PRD-012)
       ToolCallID     string // idempotency
   }
   type SpawnResult struct {
       SessionID, TaskID, Name, Host, ProjectDir, Status string // Status: "started"
   }
   type SessionSpawner interface {
       Spawn(ctx context.Context, req SpawnRequest) (*SpawnResult, error)
   }
   ```

2. **Server implementation** (`internal/server/spawner.go`): the same steps
   the CLI takes, through the store and executor rather than HTTP:
   resolve the agent the way `onlybash --bg` does for that folder (the
   daemon's default agent, with `Model`/`Provider` replaced when given;
   nothing is copied from the spawner), create a project session (`Workspace` = resolved
   `ProjectDir`, `Background: true`, `Title` = `Name`), create the first
   task `ACCEPTED` with `project_dir`, `interactive` (its prompts reach the
   person through the hub, as for any background session) and
   `spawned_by_session` /
   `spawned_by_task` / `spawned_by_tool_call` metadata, then
   `Executor.Run(context.Background(), task.ID)`.
   * **No `parent_task_id`.** The spawned session is a new conversation:
     its model requests send its own session id, and P105's
     `conversationID` must not walk into the spawner. Lineage lives in the
     `spawned_by_*` metadata and the session record (010).
   * **Idempotency.** Claim `spawn:<session>:<tool_call_id>` with
     `Store.ClaimIdempotency`; on a duplicate, return the session already
     created (looked up by the `spawned_by_tool_call` metadata).
   * **Project folder.** Resolve relative to the run's project dir; require
     that it exists and is a directory (no implicit `mkdir`); `~` expands.
     The folder becomes the new session's own sandbox root, as
     `onlybash --bg` run there would make it; the spawner's root, allow
     rules and `--add-dir` grants do not apply to it.
   * **Worktree.** `isolation: "worktree"` reuses `addWorktree`
     (`server/worktree.go`) on the target project and records
     `worktree`/`worktree_branch` like a subagent's.
3. **Events.** The spawner's task records `session.spawned`
   `{session_id, task_id, name, host, project_dir, tool_call_id}` so
   clients render it (015) and audit sees it.
4. **Result to the model.** `{"session_id","task_id","name","host":"local",
   "project_dir","status":"started","attach":"onlybash attach <name|id>"}`.
   The model talks to it with `send_message` (the new session appears in
   `Recipients` as kind `session`, already supported) and follows it with
   `session_status` (010).
5. **Description** (tool text, no workflow): what a session is, how it
   differs from `task` (independent conversation that persists, the person
   can attach; use `task` for work whose answer you need in this
   conversation), and that the session does not see this conversation, so
   the prompt must stand on its own.

## Public surface

* Tool `spawn_session` (`prompt` required; `name`, `project_dir`, `model`,
  `effort`, `permission_mode`, `isolation`, `host`).
* Event `session.spawned` on the spawner's task (`docs/api.md`, event table).
* Session field `spawned_by` (010).
* Settings `spawnSessions: true|false` (default true) and
  `ONLYBASH_DISABLE_SPAWN_SESSIONS`, to remove the tool (`docs/configuration.md`).

## Compatibility and parity

Matches Claude Code's `--bg` session (listed by `agents`, opened by
`attach`), reached from a tool the way Claude Code's Agent tool reaches
`isolation: "remote"`. Sessions started by the CLI are unchanged.

## Risks

* **Runaway spawning.** Every spawned session is visible in the agents hub
  and can be stopped there; `spawnSessions: false` removes the tool.
* **Executor serialisation.** One engine per session already (executor
  comment at `engine.Run`); a spawned session gets its own.
* **Model confusion between `task` and `spawn_session`.** Mitigated by the
  descriptions and by `send_message`'s listing showing both kinds.

## Tests

* `TestSpawnSessionStartsBackgroundSession`: session row has
  `Background`, `Workspace`, `Title`; first task runs; hub listing
  (`GET /v1/sessions?project_dir=`) includes it.
* `TestSpawnSessionIsIdempotentPerToolCall`.
* `TestSpawnSessionHasNoParentTask` and its model calls carry its own
  session id (`fake.SessionIDs()`).
* `TestSpawnSessionModelOverride`, `TestSpawnSessionRejectsMissingDir`,
  `TestSpawnSessionWorktree`.
* Tool schema test in `internal/runtime` (tool registered only with a
  Spawner; disabled by setting).

## Acceptance

From a TUI turn, "start a session in /tmp/demo that writes hello.txt" →
one `spawn_session` call; `onlybash agents` lists the session with its name;
`onlybash attach <name>` shows its transcript; the file exists. Live tmux
capture saved under `evidence/`.
