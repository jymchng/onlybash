# PRD-028: Resumable event streams

Status: proposed · Wave: 1 · Depends on: 002, 005 · Enables: 029

## Problem

Every SSE subscription starts at sequence zero, and a dropped stream ends the
turn instead of resuming it.

1. **The stream has no cursor.** `streamTaskEvents` starts with
   `var lastSeq int64` and replays every recorded event
   (`internal/api/stream.go:43-45`); the route takes no query parameter
   (`internal/api/routes_tasks.go:39`). The plain event log already supports
   one (`?after_seq=`, `routes_tasks.go:236`), and the workflow event route
   long-polls with `after_seq` (`routes_workflows.go:177-188`), so the cursor
   exists everywhere except on the task stream itself.
2. **No SSE `id:` field.** Frames are written as `data: …\n\n` only
   (`internal/api/stream.go:130`, `:184`), and the client pump ignores every
   line that is not `data: ` (`internal/client/stream.go:152-163`,
   `:236-249`). `StreamEvents(ctx, taskID)` has no cursor argument
   (`client/stream.go:194`), so even a client that knows its last sequence
   cannot say so on reconnect.
3. **A dropped stream ends the turn.** The TUI turns `streamEndMsg` into
   "event stream disconnected … reattach to check its status"
   (`internal/tui/app.go:1427-1441`); print mode fails with "task stream
   closed before completion" (`app.go:2487-2489`); `onlybash run` fails
   (`cmd/onlybash/cli_run.go:72-78`). The task keeps running on the daemon;
   only the view is lost, and the person must reattach and re-read history.
4. **One goroutine, context and channel per wait.** `streamWithNotifier`
   wraps every `WaitEvents` call in a goroutine so the same goroutine can
   write keep-alive pings (`internal/api/stream.go:94-118`), then re-reads and
   deep-copies the task on every wake (`:136`). `WaitEvents` itself has no
   bounded wait (`store/store.go:120-127`, `store/memory.go:771-800`).
5. **Replay cost is proportional to history.** Measured on a working daemon:
   its largest task event log is ~100 KB over 157 events
   (`/v1/tasks/tsk_mxvxq506e5c2a028ec70dab0/events`), all of it re-sent on every
   attach or reconnect. With `model.delta` frames retained (029) it grows
   without bound.

## Goal

A stream that survives a dropped connection:

1. the server accepts a cursor (`?after_seq=`, or `Last-Event-ID`) and sends
   only events after it;
2. every frame carries its sequence as an SSE `id:`, so a standard client can
   resume without knowing the URL;
3. a client helper reconnects with capped backoff, reusing the last sequence,
   until the task is terminal or the caller stops;
4. the TUI keeps rendering the running turn across a reconnect instead of
   ending it; `onlybash run`, `task watch` and print mode use the same helper;
5. the server waits for events without a goroutine and a channel per wait.

## Non-goals

- Changing what an event is or which events are stored (029 owns retention).
- Resuming the change-notification stream (`/v1/events/stream`): its notices
  are hints, and `docs/api.md:653-656` already says a client must keep a slow
  reconciliation poll.
- Multi-daemon failover of a stream. A client reconnects to the same API base
  URL it was given.
- Compression of stream frames (a later transport concern).

## Design

### 1. Cursor on the wire

`GET /v1/tasks/{task_id}/events/stream` gains an optional `after_seq`
(integer ≥ 0). When it is absent, the `Last-Event-ID` request header is used
(EventSource clients send it automatically); when both are present the query
wins. Default 0 keeps today's behaviour exactly.

```
retry: 1000
id: 12
data: {"event_id":"evt_…","task_id":"tsk_…","seq":12,"type":"tool.start",…}

```

- `retry: 1000` is written once at open (1 s reconnect delay).
- Every replayed and live event is written with `id: <seq>` before its
  `data:` line, in `replayEvents` and in `streamWithNotifier`.
- The stream still closes after a terminal event, after replaying the final
  events (`streamTaskEvents` already checks `task.State.Terminal()`).
- A cursor past the newest sequence is valid: the stream waits for new ones.

### 2. Gaps are explicit

If the store no longer holds the event after the cursor (retention, 029),
`ListEvents`/`WaitEvents` clamp to the oldest retained event and the stream
first sends a normal event:

```json
{"task_id":"tsk_…","type":"events.gap","seq":500,"data":{"requested_after":12,"oldest_seq":500},"at":"…"}
```

It is an ordinary `data:` frame, so every existing client decodes it as a
`core.Event` and ignores an unknown type. `events.gap` has no `event_id` of its
own and is never stored.

### 3. Bounded waits, no per-wait goroutine

`streamWithNotifier` becomes:

```
for {
    waitCtx, cancel := context.WithTimeout(ctx, 500ms)
    evs, err := notifier.WaitEvents(waitCtx, taskID, lastSeq, 0)
    cancel()
    if errors.Is(err, context.DeadlineExceeded) {
        if time.Since(lastPing) >= ssePingInterval { write ": ping"; flush }
        if terminal { return }
        continue
    }
    …
}
```

No goroutine, no result channel, no per-iteration `GetTask` clone: the task is
re-read when events arrive or every few seconds, not on every wake. The
polling fallback keeps its ticker. `WaitEvents`' signature does not change;
the bounded context is the caller's.

### 4. Client helper

```go
// StreamEventsFrom opens the SSE stream after afterSeq.
func (c *Client) StreamEventsFrom(ctx context.Context, taskID string, afterSeq int64) (*EventStream, error)

// FollowEvents consumes stream until a terminal event or ctx ends,
// reconnecting after a dropped connection with capped backoff
// (250 ms doubling to 2 s) from the last sequence seen. onEvent (may be
// nil) sees every event once, in order.
func (c *Client) FollowEvents(ctx context.Context, taskID string, afterSeq int64, onEvent func(*core.Event)) error
```

`EventStream` records the last delivered sequence (`LastSeq()`). The pump
updates it after decoding. `FollowEvents` returns the terminal error if the
task failed, `nil` when the stream ended after a terminal event, and the last
connection error only when `ctx` is still live but reconnection has exhausted
its retry window (e.g. the daemon is gone).

### 5. Consumers

- **TUI** (`internal/tui/app.go`): a `streamEndMsg` while `m.running` starts a
  reconnect command (`FollowEvents`-equivalent reading from `LastSeq`) instead
  of `finishTurn` with an error. A single notice row says "Reconnecting…";
  it is replaced when the stream resumes. After three failed attempts the
  turn ends as today. The stream stays a Bubble Tea command, so no blocking
  read runs on the UI goroutine.
- **`onlybash run`** (`cmd/onlybash/cli_run.go:64`) and **print mode**
  (`internal/tui/app.go:2481`) use the helper; a reconnect no longer fails a
  run whose task is healthy.
- **`onlybash task watch`** (`cmd/onlybash/cli_task.go:215`) uses it too.

## Alternatives

- **Poll the REST event log instead** (`GET …/events?after_seq=`): already
  possible, but it loses push latency and costs one request per tick; the SSE
  endpoint exists to avoid that.
- **Keep the goroutine-per-wait but reuse it**: a long-lived wait goroutine
  per stream with a command channel is more code for the same result as a
  bounded wait.
- **WebSocket**: a larger protocol change for no capability SSE lacks once it
  has ids and cursors.

## Compatibility

- `after_seq` is optional; without it the server behaves as today, except
  that `id:` and `retry:` lines are also written. Existing clients ignore
  lines they do not parse (`internal/client/stream.go` reads only `data:`).
- `events.gap` is a normal event whose type no existing consumer matches.
- `docs/api.md` "Streaming format" (`:618-636`) gains the cursor, id and gap
  semantics.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S28-1 | Reconnect with `after_seq=N` delivers only events > N; the concatenation of both reads has every event exactly once | new `internal/api/stream_test.go` |
| S28-2 | `Last-Event-ID` is honoured when `after_seq` is absent; the query wins when both are set | same |
| S28-3 | Frames carry `id: <seq>` and the stream opens with `retry:` | same |
| S28-4 | `events.gap` is the first event when the cursor is below the retained window (uses a store fake that reports `oldest_seq`) | same |
| S28-5 | A ping is written while no event arrives, and the handler spawns no extra goroutine per wait (goleak or a goroutine-count delta across 100 waits) | same |
| S28-6 | `FollowEvents` reconnects after the server closes the connection mid-task, resumes from `LastSeq`, and sees no duplicate | `internal/client/stream_test.go` |
| S28-7 | TUI: a `streamEndMsg` while running starts a reconnect and does not finish the turn; a terminal event still finishes it | `internal/tui/stream_restart_test.go` |
| S28-8 | `onlybash run` against a flaky server (`httptest` hijacks the first stream after two events) still prints the result | `cmd/onlybash/cli_test.go` |

Regression: the existing `BenchmarkStreamDelivery` and
`TestPerformanceBudgetStreamLatency` (`internal/api/stream_bench_test.go`)
must still pass, and a new `BenchmarkStreamReconnect` measures bytes and
allocations for resuming at event 900 of 1,000.

## Acceptance

- Reconnecting at sequence N transfers only the remaining events: the wire
  bytes of a resume after 900 of 1,000 events are ≤ 15 % of a full replay.
- `TestPerformanceBudgetStreamLatency` stays under its budget with the
  bounded-wait loop, under `-race` too.
- No goroutine growth per wait: the S28-5 delta is zero.
- The TUI keeps the running answer across a killed connection in a live
  `tmux` check, recorded in `evidence/`.
- `go build ./...`, `go vet ./...`, `go test -race ./internal/api
  ./internal/client ./internal/tui ./internal/store` pass.

## Rollout

One PR behind the normal branch flow. Server first (the cursor and `id:`
lines are backward compatible), then the client helper and its consumers.
`docs/api.md` and `docs/guides/questions-answered.md` are updated in the same
PR. No settings key: reconnection is always on, with a fixed capped backoff.
