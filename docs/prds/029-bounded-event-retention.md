# PRD-029: Bounded event retention

Status: implemented differently (P148) · Wave: 2 · Depends on: 028 (gap signalling) · Enables: —

## Problem

The event log is the fastest-growing thing OnlyBash stores, and nothing ever
removes anything from it.

1. **Every streamed frame becomes a stored event.** `deltaStream` emits a
   `model.delta` event every 96 bytes or every 30 ms
   (`internal/runtime/delta_stream.go:11-18`, `:75`), and `recordEvent`
   persists every emitted event synchronously
   (`internal/server/executor.go:442-460`, `:771-782`). A 4 KB answer is
   ~40 stored events; a long agent run produces tens of thousands.
2. **Nothing is pruned.** `store.Memory` appends to `m.events` and
   `m.eventsByTask` forever (`internal/store/memory.go:735-759`);
   `store.Postgres` inserts a row per event (`postgres.go:668-702`) and only
   `PurgeSession` deletes any (`postgres.go:412`). PRD-003 §4 proposed a cap
   but the shipped work only added the encode cache and skipping a *terminal*
   task's deltas at save time (`memory_persist.go:185-193`); PRD-003 §5
   deferred deletion to "a separate operational PRD".
3. **It costs memory, disk and replay time.** The daemon keeps the store in
   memory and rewrites `state.json` every 5 s when anything changed
   (`internal/server/server.go:106-113`). On a working daemon,
   `~/.onlybash/daemon/state.json` is 1.6 MB for 56 tasks and 2,143 events,
   and `BenchmarkMemorySave` at 10k events is ~30 ms/op and ~5 MB allocated
   (`evidence/163`). Every SSE attach replays it (028).
4. **Audit is not the same as display.** `docs/ARCHITECTURE.md:139` promises
   "every state change is recorded as an event for audit". A `model.delta`
   is not a state change: it is a display frame whose full text is already in
   the transcript and the task result.

## Goal

One policy, applied in the store, that keeps the event log bounded while
keeping every audit-relevant event:

1. stream frames (`model.delta`, `model.restart`) are kept only as a bounded
   tail per task (default 64 KiB), enough to repaint a reconnecting client;
2. record events are kept by default (audit), with an optional per-task and
   per-age cap a deployment can set;
3. a reader asking for a sequence below the retained window is told, once,
   that events were pruned, with the oldest retained sequence (`events.gap`,
   028 §2), instead of silently missing them;
4. no setting is required for the default to bound the common case.

## Non-goals

- Deleting whole tasks, sessions or checkpoints (`PurgeSession` already does
  that on request; `docs/OPERATIONS.md:164-168` describes workspace cleanup).
- Compressing events or moving them to cold storage.
- Changing the event schema or the SSE format.
- Auto-deleting a user's audit events without an explicit setting.

## Design

### 1. Event classes

One function in `core` (beside `Event`), so every package agrees:

```go
// EventIsStreamFrame reports whether e is a display frame that can be
// reconstructed from the task result and the transcript, not a record of a
// state change: model.delta and model.restart today.
func EventIsStreamFrame(e *Event) bool
```

Nothing else changes type or JSON.

### 2. Retention state per task

`store.Memory` and `store.Postgres` keep, per task, the oldest retained
sequence (`firstSeq`). `AppendEvent` enforces the policy:

- stream frames: while the retained stream-frame bytes for the task exceed
  `DeltaBytes` (default 65,536), drop the oldest stream frames (never the
  newest one);
- record events: while the task's record count exceeds `MaxEventsPerTask`
  (default 0 = keep all), drop the oldest record events; a dropped
  event advances `firstSeq`;
- protected events (`task.completed`, `task.failed`, `task.cancelled`,
  `user.message`) are never dropped by the per-task cap.

`firstSeq` is the only new bookkeeping. In `Memory`, the per-task slice
already exists; trimming the global `m.events` slice lazily (mark and compact
during `Save`) avoids an O(n) delete per frame. In Postgres, `events` gains a
`kind text` generated column (`stream` or `record`, from `data->>'type'`) and
an index `(task_id, kind, seq)`; the prune runs in the same transaction as the
append (030 batches it) or from a small periodic job for existing rows.

`maxAgeDays` (when > 0) is a separate periodic prune: record events older than
the window are deleted by task, the same way, and `firstSeq` advances. It runs
from the autosave tick in `Memory` and from a `PruneEvents(before)` statement in
Postgres; it is off by default, as PRD-003 required for audit data.

### 3. Settings

`settings.json`:

```json
{ "eventRetention": { "deltaBytes": 65536, "maxEventsPerTask": 0, "maxAgeDays": 0 } }
```

Defaults as above (`maxAgeDays: 0` keeps record events forever). A negative
value disables that limit; `deltaBytes: 0` keeps every frame (today's
behaviour). Env override `ONLYBASH_EVENT_RETENTION_DELTA_BYTES` follows the
existing `envvar` pattern.

### 4. Readers

`ListEvents` and `WaitEvents` clamp `afterSeq` to `firstSeq` and, exactly once
per request whose `afterSeq < firstSeq`, prepend the synthetic
`events.gap` event (028 §2) with `{requested_after, oldest_seq}`. A request
at or after `firstSeq` is unchanged.

The TUI already reconciles a partial delta stream at the end of a turn:
`deltaStream.finish` compares the emitted text with the final answer and sends
the missing tail (or `model.restart` plus the whole text,
`delta_stream.go:103-119`). A gap therefore costs at most a partial repaint,
never a wrong answer.

## Alternatives

- **Fan deltas out live without storing them** (a per-task pubsub separate
  from the log): architecturally cleaner, but it adds a second event source
  to the stream handler and a second path for every subscriber. Retaining a
  bounded tail gets most of the win and keeps one source of truth. Revisit if
  the tail ever costs more than it saves.
- **Keep everything and make the store cheaper** (031/030): helps constant
  factors, not the unbounded growth.
- **Delete by age only**: a burst of deltas within one hour is still
  unbounded; the byte tail is what bounds it.

## Compatibility

- Default settings change what a long-running task can replay: a client that
  reconnects after more than 64 KiB of streamed text sees `events.gap` and a
  partial tail. The final answer is unaffected.
- `GET /v1/tasks/{id}/events` may return an `events.gap` first element where
  it previously returned the requested events. It is additive and documented
  in `docs/api.md`.
- Existing state files load unchanged; `firstSeq` is derived (the oldest
  event's sequence) when absent.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S29-1 | Appending 1 MB of `model.delta` keeps ≤ 64 KiB of frames; the newest frame is kept | `internal/store/memory_test.go` |
| S29-2 | Record events are all kept by default; with `maxEventsPerTask=100` the oldest are dropped and `firstSeq` advances | same |
| S29-3 | Terminal and user-message events survive the cap | same |
| S29-4 | `ListEvents(after < firstSeq)` returns `events.gap` once then the retained events; `ListEvents(after ≥ firstSeq)` returns no gap | same |
| S29-5 | SSE with a stale cursor starts with `events.gap` and then live events (with 028) | `internal/api/stream_test.go` |
| S29-6 | Postgres: prune keeps the same set as Memory for the same appends; the generated `kind` column backfills | `internal/store/postgres_test.go` (skips without `ONLYBASH_DB_URL`) |
| S29-7 | A synthetic run with 10,000 stream frames leaves `state.json` below its size before the run + one frame | `internal/store/memory_persist_test.go` |
| S29-8 | `TestMemoryFileRoundTrip` still passes (a terminal task's deltas remain absent after restore) | `memory_persist_test.go` |

## Acceptance

- `BenchmarkAppendEvent` does not regress by more than 20 % at 100k events
  when trimming is enabled (evidence/163 baseline: 1.1 µs/op).
- `BenchmarkMemorySave` with 10k events of which 9k are stream frames drops
  by at least 5× versus the recorded ~30 ms (`docs/OPERATIONS.md`
  "Performance budgets").
- A one-hour synthetic streaming run keeps the per-task stream-frame bytes at
  or below the configured bound; the state file does not grow with frames.
- No `task.*`, `tool.*`, `turn.start`, `permission.*`, `workflow.*` or
  `goal.*` event is dropped with the default settings (property test over the
  event types the runtime emits).
- `go test -race ./internal/store ./internal/api ./internal/runtime` passes.

## Rollout

Store enforcement first (Memory, then Postgres), then the settings plumbing.
`docs/api.md` (event log), `docs/configuration.md` (the new block),
`docs/OPERATIONS.md` (retention guidance) and
`docs/guides/questions-answered.md` are updated in the same PR. Defaults are
safe to ship on: no record event is deleted.

## Implementation note (P148, 2026-12-21)

The owner asked for this PRD "in a different way: each session should store
its own data in sqlite or in ~/.onlybash/sessions like how claude code does
it." The shipped implementation keeps the retention policy but changes where
events live:

- Each session's events go to `$ONLYBASH_DATA_DIR/sessions/<id>/events.jsonl`
  (`store.SessionLogs`), one append-only JSONL file per session, as Claude
  Code keeps one transcript per session under `~/.claude/projects`
  (`research/claude-code-agent-ux/session-storage.md`).
- Stream frames are kept as a bounded tail per task (64 KiB, compacted down to
  half so the rewrite is amortised); record events are kept. The live
  in-memory indexes apply the same bound.
- A cursor below the retained window gets one synthetic `events.gap` event
  with `requested_after` and `oldest_seq`.
- The per-user daemon's `state.json` no longer stores events; existing events
  are migrated into the session logs on first open, de-duplicated by event id.
  `PurgeSession` removes the session's log.

Not shipped from the rest of this PRD: the `eventRetention` settings block
(fixed 64 KiB default), the optional record-event and age caps, and the
Postgres changes. They can follow if a deployment needs them.
