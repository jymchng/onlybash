# PRD-002: Push event delivery and adaptive polling

Status: implemented · Depends on: 003 (store event indexes) · Enables: 005

## Problem

Everything live is discovered by polling:

- **SSE** (`internal/api/stream.go:12,47-71`): each subscriber's goroutine
  ticks every 250 ms and calls `ListEvents` + `GetTask`. With K watchers on
  one server that is 4K store scans per second per task, and every event is
  seen up to 250 ms late. There is no notification when an event is
  appended.
- **TUI agent loop** (`agents_state.go:35`, `app.go:916-927`): every 1.2 s
  it schedules `loadSubagents()` and `loadHub(true)`; `loadHub` lists *all*
  tasks and *all* sessions even when the hub overlay is closed.
- **Inbox** (`inbox.go:16`): every 2 s, `ListTasks(session_id)`.
- **Shells** (`bgshells.go:57`): every 1 s, `ListShells(session)`.
- **Animation** (`anim.go:13`): 100–380 ms frames while running; `View`
  costs dominate (see PRD-001).

## Goals

- Event delivery latency ≤ 50 ms from append to SSE write for local
  subscribers (no fixed 250 ms poll).
- Zero store polling when no task is watched and nothing is live.
- One hub refresh per actual change, not per 1.2 s tick.
- Keep the SSE wire format unchanged (still `data: <json>\n\n`, ping every
  15 s, close on terminal state).

## Design

1. **Store change notifications.** Add an optional interface (kept optional
   so third-party `Store` implementations still compile):

   ```go
   // EventNotifier is implemented by stores that can wake waiters when
   // events are appended for a task.
   type EventNotifier interface {
       WaitEvents(ctx context.Context, taskID string, afterSeq int64) ([]*core.Event, error)
   }
   ```

   `Memory` implements it with a per-task `sync.Cond`/channel broadcast
   incremented on `AppendEvent` (and signalled on `PurgeSession`/delete);
   `Postgres` implements it with in-process broadcast hooks plus a slow
   fallback tick (e.g. 2 s) so cross-process writers (another server on the
   same DB) still arrive. `streamTaskEvents` uses `WaitEvents` when
   available, otherwise falls back to the current poll with a configurable
   interval (`ONLYBASH_SSE_POLL_MS`, default unchanged 250 for unknown
   stores).

2. **Server-side event bus for list-level changes.** The executor already
   owns every state change (`recordEvent`, `transition`, `CreateTask`). Add a
   small in-process `Hub` in `internal/server` (or `internal/api`) that
   publishes `{kind: "task"|"session"|"agent", id, at}` after each mutation.
   Expose an SSE endpoint:

   `GET /v1/events/stream` (SSE, same framing), with optional filters
   `?session_id=&agent_id=`. Events are lightweight notifications:
   `{"type":"task.changed","task_id":"…","session_id":"…","state":"…","seq":N}`
   and `session.changed`, `agent.changed`. Document in `docs/api.md`.

3. **TUI: subscribe, stop polling.**
   - Replace `agentPollTick`/`loadSubagents`/`loadHub(true)` loops with one
     long-lived `EventStream` subscription (reconnect with backoff while the
     TUI runs). On `task.changed` for a relevant session/task, debounce
     (e.g. 100 ms coalescing) and issue the narrow fetch (`GetTask`,
     `Subagents(task)`, `GetSession`).
   - Keep one slow safety reconciliation poll (e.g. 15 s) while anything is
     live, as a fallback if the stream drops; none when idle.
   - Hub: refresh only when the hub overlay is open *and* a relevant change
     arrives; never call `ListTasks(nil)` on a timer. Use the new paginated
     project-scoped endpoint from PRD-003 (`GET /v1/sessions?project_dir=…`
     or the slim list) instead of all tasks + all sessions.
   - Inbox: subscribe to `task.changed` for the current session instead of
     the 2 s `ListTasks(session_id)` poll.
   - Shells: the server already knows when a shell ends; emit
     `shell.changed` on the same stream (or include shell state in
     `GetTask`/the task event stream). If a server does not emit shell
     events, keep the existing 1 s poll only while a shell runs.

4. **Adaptive fallback polling.** For older servers without
   `/v1/events/stream` (404), keep the current loops but back off when the
   window is unfocused or the response is unchanged (exponential up to 10 s),
   and stop when idle. This keeps the TUI compatible with a mixed-version
   daemon during rollout.

## Non-goals

- No change to task execution or event content.
- No NATS/fabric change; notifications are per-daemon API concerns.

## Acceptance

- `TestStreamEventsPush`: append event → subscriber writes it within 50 ms
  (no 250 ms wait) on `Memory`; test via `httptest.Server` + SSE client.
- `TestStreamWaitsWithoutPolling`: a stream for a task with no new events
  performs no `ListEvents` calls between appends (counting wrapper store).
- `TestTUIStopsPollingWhenIdle`: with no running task/view/hub open, no
  periodic HTTP requests for 3 s.
- `TestHubRefreshesOnChangeOnly`: feed a `task.changed` notification, count
  hub fetches = 1; no tick-triggered fetches.
- Legacy fallback path still passes existing SSE tests (`stream_test.go`,
  `api_test.go`, `agents_*_test.go`).
- `docs/api.md` updated for `/v1/events/stream`; `CHANGELOG.md` entry.
