# PRD-062: Tell the model about tool calls a crash interrupted

Status: implemented · Wave: 2 · Depends on: — · Enables: 063

Research: [Agnes Code](../../research/agnes-code/README.md) (§3.3, candidates 2
and 5), [DeepSeek harness](../../research/deepseek-harness/README.md)
(resume after a restart).

## Problem

Checked at `3c1a45e` with a throwaway test in a scratch copy of the tree: a
child process ran the daemon's server (state file, session logs, local
sandbox) with a scripted model that returned two `bash` calls in one turn.
The child got SIGKILL while the second command ran. A new server then opened
the same files and ran one more turn in the session.

1. **The conversation forgets calls that ran.** The assistant message is
   appended in memory (`internal/runtime/loop.go:456`), results follow
   (`:544`), and the transcript is written after the whole batch (`:602`).
   After the kill, `transcript.json` held only the user's prompt. The next
   model request was `user: "deploy it"`, `user: "continue"`: neither call,
   nor the first call's finished result, nor the text beside them. A model
   asked to continue can repeat a push, a migration or a deploy.
2. **The command can outlive the daemon.** Each command gets its own process
   group (`internal/sandbox/local.go:109`), so the kill did not reach it. The
   second command finished four seconds *after* its daemon was dead. "It was
   interrupted" would be a false statement; the outcome is unknown.
3. **The evidence exists, unused.** `events.jsonl` held `tool.start` and
   `tool.end` for the first call and `tool.start` for the second.
   `tool.start` is written before the tool runs (`loop.go:1417`), and record
   events are stored before `Record` returns
   (`internal/server/event_writer.go:111-113`, `:166-168`).
4. **The task record may be missing.** State is saved every 5 s
   (`internal/server/server.go:115`). Killed before the first save, the task
   was gone (`task tsk_crash: not found`) while its events were on disk.
   Killed after it, the task was `FAILED` with `interruptedError`
   (`internal/store/memory_persist.go:69`, `:196-198`), which people see and
   the model does not.

**A graceful stop is not affected.** `Server.Close` cancels running tasks and
waits up to 5 s (`internal/server/executor.go:96-115`). In the same test the
transcript then held both calls, the first result, and `command interrupted:
context canceled` for the second. The gap is SIGKILL, the OOM killer, a panic
or power loss.

**Related, confirmed by the same test: shells after an unattended run.** A
background shell started by a run was still alive after the task `COMPLETED`,
and after `forgetSession` (`executor.go:649`), which
`--no-session-persistence` calls and which deletes the session's folder. It
died only with `Server.Close` (`server.go:171-173`). Its limit is 24 hours
(`internal/runtime/shells.go:33`). From reading: idle exit counts requests and
tasks, not shells (`server.go:264-269`), so it ends such a shell too. Print
mode says nothing about any of this.

## Goal

After a crash, the next turn of the conversation states which calls started,
which finished and which have an unknown outcome. The model decides what to
do. A print-mode run reports the shells it leaves behind, and a forgotten
session leaves none.

## Non-goals

- Re-running or resuming anything automatically.
- Rebuilding lost results or the lost assistant message in the transcript.
- Finding or killing processes left by a dead daemon.
- Waking a session when a shell ends (065).
- Telling the model to check, retry or avoid anything: the notice is facts.

## Design

### 1. Finding what was lost

New file `internal/server/interrupted.go`:

```go
// interruptedCalls lists the tool calls of this session's crashed runs that
// its transcript does not know about, oldest first.
func (e *Executor) interruptedCalls(ctx context.Context, s *core.Session, current string) ([]lostCall, error)
```

- **When.** Once per session per server process, before the first run in it
  (an in-memory set). A hard kill always means a new process, so later turns
  pay nothing.
- **Which tasks.** Walk the session's tasks newest first, leaving out subagent
  tasks and tasks running in this process. Stop at the first with a terminal
  event (`task.completed`, `task.failed`, `task.cancelled`): crashed runs have
  none, and a graceful stop records one (`executor.go:349`). Two crashes in a
  row are therefore both found. `current` is included, because
  `POST /v1/tasks/{id}/resume` runs the same task again
  (`internal/api/routes_tasks.go:362`).
- **Where the ids come from.** The file store reads the session's log, since
  the task record may be missing (Problem 4): an optional store interface
  `SessionEvents(ctx, sessionID)`, implemented by `Memory` over
  `SessionLogs.Load` (`internal/store/session_log.go:245`). Without it
  (Postgres, where task rows are written at once), use `ListTasks` for the
  session and `ListEvents` for each task.
- **Which calls.** `tool.start` events whose `tool_call_id` is in no
  transcript entry, looking only at events after the task's last
  `context.compacted` event. With a `tool.end` the call *finished*; without, its outcome is
  *unknown*.
- **Told already.** A task whose id appears in a notice already in the
  transcript is skipped. The transcript is saved with the prompt before the
  first model call (`loop.go:272`), so it is the marker. No new record, event
  or schema, and a second crash before that save shows the notice again
  rather than losing it.

### 2. The notice

Queued with `Shells.Notify` (`shells.go:464`) just before the run starts, so
the existing path puts it above the prompt in `<task-notification>`
(`loop.go:260-266`). The loop does not change.

```text
The daemon stopped without warning during an earlier run in this conversation
(task tsk_…, 2026-12-22 14:28 UTC). These tool calls had started and are
missing from the conversation above:
- bash `git push origin main`: outcome unknown. It may not have started, may
  have finished, or may still be running.
- bash `go test ./...`: finished, result lost. Summary: ok 41 packages
```

"May not have started" is needed: `tool.start` precedes `dispatch`, where
permission is asked. The text comes from the event's `command` preview and
`summary`, each cut to 200 characters on one line. At most 10 calls are
listed, unknown outcomes first, then `and N more`.

If the log cannot be read, log a warning and run the turn without a notice.

### 3. Shells left by a print-mode run

- **Report.** When a `-p` run ends, the client lists the session's running
  background shells (`internal/client/shells.go:44`). Text mode writes one
  line to **stderr**: `2 background shells still running: sh_12_1 (npm run
  dev), sh_12_2 (…)`. The JSON result gets `background_shells: [{id,
  command}]`. With none running, output is byte-for-byte what it is today.
- **Forgotten sessions.** `forgetSession` first kills the session's running
  shells through `Shells.List` and `Shells.Kill`. Nothing can address them
  once the session is deleted. This is a defect fix.
- With persistence on, shells keep running as today; a dev server started
  with `-p` may be the point.

## Alternatives

- **Save the assistant message before running its tools.** The most direct
  fix, but providers reject calls without results, so every load would have to
  invent results. It also adds a full transcript write per tool turn, and still
  loses finished results within a batch.
- **Save after every result.** Same invalid state on disk, more writes.
- **Kill commands with the daemon** (Linux `Pdeathsig`). Linux only, does not
  reach grandchildren, and cannot undo what already ran.
- **Resume automatically**, as the DeepSeek harness can. Repeating unknown side
  effects is the harm this PRD prevents.
- **Tell the running model about its shells before it ends**, as the study
  proposed. It costs a model call in every such run; the person who started
  the run is the one who needs to know.

## Compatibility

No schema, route or setting changes. `background_shells` is an additive JSON
field, omitted when empty. Older session logs work: the event fields used
already exist. Remote mirrors are skipped, since the owning host has the log.

Limits, to be documented:

- The log is not fsynced (`session_log.go:149-163`): it survives a killed
  process, but power loss can drop its last lines.
- On Postgres a crashed task stays `RUNNING`, so its notice appears when that
  task is resumed or after it is cancelled, not before.
- A subagent's inner calls are not listed; its parent's call is.

## Security

The notice repeats text the model wrote and its tools returned, from the same
session. Summaries are untrusted output, as they were in the lost result: one
line, control characters removed, and any `</task-notification>` neutralised.
Nothing is executed or approved because of it.

## Tests

| ID | Test | File |
| --- | --- | --- |
| S62-1 | Child server SIGKILLed in the second of two calls: the next request names both, one unknown, one finished (fails today) | `internal/server/interrupted_test.go` (unix) |
| S62-2 | Same, killed before the first state save (task record missing) | same |
| S62-3 | Graceful `Close` in a call: no notice | same |
| S62-4 | The notice appears once: not on the second turn, nor after another restart | same |
| S62-5 | Crash after the notice is queued but before the transcript save: shown again | same |
| S62-6 | Two crashed runs in a row are both reported; a completed run before them is not | same |
| S62-7 | More than 10 calls, long commands, control characters, a closing tag in a summary | same |
| S62-8 | `ListTasks`/`ListEvents` path gives the same list as the session log | same |
| S62-9 | Unreadable log: the turn runs and a warning is logged | same |
| S62-10 | `forgetSession` kills the session's shells and no other session's | `internal/server/executor_test.go` |
| S62-11 | `-p` text and JSON with a running shell; output unchanged without one | `internal/tui/print_json_test.go`, `internal/tui/app_test.go` |
| S62-12 | The same for `-p --goal-max` | `cmd/onlybash/cli_goalflow_test.go` |

## Acceptance

- S62-1 to S62-11 pass with `-race`; Windows and macOS build.
- By hand: `kill -9` the daemon during `sleep 60`, continue the conversation,
  and the model can say which command has an unknown outcome.
- Requests of sessions that never crashed are identical to before.

## Rollout

One PR. Document the notice in `docs/OPERATIONS.md` and the print-mode field in
`docs/reference.md`; add both to `CHANGELOG.md`.

**Later:** a subagent's inner calls; shells lost with a restart (with 065).

## Implementation notes

Shipped as designed: `internal/server/interrupted.go`, the optional
`store.SessionEventStore`, the shell report (`internal/tui/print_shells.go`)
and the `forgetSession` fix. Differences and additions:

- **What ends the walk.** A terminal event alone is not proof that a run
  stopped by itself. A cancel request for a dead task records a
  `task.cancelled` without data, and a turn that fails before it begins (no
  provider) records `task.failed`; neither stops the search. A crashed run
  that had compacted does: it was told about earlier crashes, and the summary
  replaced those notices.
- **Which calls are lost.** Some providers use a call id again, so an id counts
  as known only if the transcript recorded it after its previous use began.
  Calls before the last known one are not lost: they were pruned.
- **`/compact`** runs the same check first, while the transcript still has its
  calls. The notice waits in memory for the next turn.
- The limit of 10 calls is per crashed run; each run has its own notice,
  because its task id marks it as told.
- On Postgres, tasks that have not ended are skipped unless they are the one
  being run, as another server may be running them. `POST
  /v1/tasks/{id}/resume` of a `RUNNING` task is refused by the state machine
  (`RUNNING` to `RUNNING`) and fails the task; the notice then appears in the
  next turn. That behaviour is older than this PRD and unchanged.
- With `--no-session-persistence` print mode reports no shells, since the
  daemon is stopping them.
- **`-p --goal-max`** gives the same report (card #107), with
  `background_shells` in its own result object. It reports with
  `--no-session-persistence` too: goal-max keeps its session, so the shells
  keep running. As with plain `-p`, a run stopped by ctrl+c reports none.

Not done: the hand check with a real model.
