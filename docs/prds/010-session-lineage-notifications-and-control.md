# PRD-010: Lineage, completion notices and control of spawned sessions

Status: proposed · Wave 1 · Depends on: 009 · Enables: 012, 014, 015

## Problem

After `spawn_session` (009) the spawner knows an id and nothing else. A
subagent's answer comes back as a notice (`Shells.AgentEnded`,
`runtime/shells.go:310`) because the parent waits on it in-process; a
session does not report back, cannot be asked "are you done?" without a
message that starts a turn, and cannot be stopped by the model that started
it. Nothing records who spawned what, so cleanup, audit and the hub cannot
group them.

## Goal

Spawned sessions stay independent (PRD-008, principles): nothing here makes
a spawned session's behaviour depend on its spawner. Lineage is a record;
notices and control are things the spawner can do, not constraints on the
spawned session.

The spawner (a) gets one notice when a spawned session's turn ends, with
its outcome and final answer; (b) can read a session's status and recent
output without disturbing it; (c) can stop it; and (d) every spawned
session records its lineage in the store.

## Design

1. **Lineage record.** `core.Session` gains

   ```go
   SpawnedBy *SpawnOrigin `json:"spawned_by,omitempty"`
   type SpawnOrigin struct {
       SessionID  string    `json:"session_id"`
       TaskID     string    `json:"task_id"`
       ToolCallID string    `json:"tool_call_id,omitempty"`
       Host       string    `json:"host,omitempty"`    // spawner's host when spawned remotely (012)
       At         time.Time `json:"at"`
   }
   ```

   Set once at creation (009). Both stores persist it with the session
   document (Postgres keeps it in the `data` JSON column); filtering needs
   an index: Postgres gains an indexed `spawned_by_session` column (a
   migration), the memory store a `sessionsBySpawner` map.
   `GET /v1/sessions` gains `?spawned_by=<session_id>`.
2. **Completion notices.** When a task of a spawned session reaches a
   terminal state, the executor posts a notice to the spawner session. If
   the spawner's turn is running, it is a queued message
   (`Shells.PostUserMessage`, read at the next tool boundary). When the
   spawner is idle, `PostUserMessage` reports false; the notice is then kept
   as a pending notice in the store (`session_notices`, keyed by spawner
   session, so it survives a daemon restart) and prepended to the spawner's
   next turn. Settings `notifySpawner: "queue" | "turn"` (default `queue`):
   `turn` starts a turn for it instead, as `send_message` does for an idle
   recipient. `queue` is the default so two sessions cannot wake each other
   forever. Notice text:

   ```
   Session "<name>" (<session_id>) finished its turn: <completed|failed|cancelled>.
   <final answer, capped at 8 KiB, or the error>
   Reply with send_message, follow it with session_status, stop it with session_status action=stop.
   ```

   Only the first-generation spawner is notified (no fan-out up a chain).
   Opt-out per spawn: `spawn_session(notify: false)`.
3. **`session_status` tool** (one tool, several actions, mirroring
   `transcript`'s shape):
   * `action: "status"` (default) — `{session_id, name, host, status
     (running|idle|stopped|failed), current_task, last_task_state,
     turns, tokens, cost_usd, started_at, updated_at, spawned_by}` from the
     store; no model call, no turn.
   * `action: "output"` — the last N (default 20, ≤ 200) transcript
     entries or the latest task's result, truncated to the tool output
     budget.
   * `action: "stop"` — cancel the running task (`Executor.Cancel`) and mark
     the session stopped; the conversation is kept (Claude Code's
     `claude stop`).
   * `action: "list"` — sessions this conversation spawned
     (`spawned_by` = any session of the conversation, via P105's
     `conversationID`).

   Scope rule: a run may read or stop only sessions spawned by its own
   conversation.
4. **Cleanup.** Deleting a session (`DELETE /v1/sessions/{id}`) leaves the
   sessions it spawned alone (they are independent conversations) but clears
   their pending notices to it. `onlybash rm` on a spawner lists its
   spawned sessions in the confirmation.
5. **send_message listing.** `Recipients` marks spawned sessions with kind
   `spawned` and includes `host` (012), so the model can tell them from
   unrelated sessions.

## Public surface

* `core.Session.spawned_by`; `GET /v1/sessions?spawned_by=`.
* Tool `session_status` (`session_id`, `action`, `limit`).
* `spawn_session.notify` (bool, default true).
* Settings `notifySpawner`; event `session.notice_delivered` on the
  spawner task.
* `docs/api.md` (session fields, filter), `docs/protocol.md` (notice is a
  `task.completed` derivative delivered to an inbox).

## Compatibility and parity

Claude Code notifies the parent when a background agent completes and
offers `notify_when_idle` for other sessions; `claude logs`/`stop` read and
stop a background session. This PRD provides the same three to the model.
Sessions without `spawned_by` behave as before.

## Risks

* **Notice storms** when many sessions finish together: notices are
  coalesced per spawner turn boundary (one queued message listing each).
* **Stale notices** after the spawner was deleted: dropped, logged.
* **Privacy across conversations:** the scope rule above.

## Tests

* `TestSpawnedSessionRecordsLineage`, `TestListSessionsBySpawnedBy`
  (memory and Postgres store suites).
* `TestSpawnedSessionNoticeQueuedWhileSpawnerRuns`,
  `TestSpawnedSessionNoticeWaitsWhenSpawnerIdle`,
  `TestSpawnNotifyFalseSendsNothing`, `TestNoticesCoalesce`.
* `TestSessionStatusActions` (status/output/stop/list),
  `TestSessionStatusRefusesForeignSession`.

## Acceptance

The model spawns two sessions, keeps working, receives one notice per
session when each finishes, reads one's output with `session_status`, and
stops the other mid-turn; `onlybash agents` shows the stopped one as
stopped and attachable.
