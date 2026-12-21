# PRD-030: Batched event persistence

Status: proposed · Wave: 1 · Depends on: 003 · Enables: 029 (cheaper pruning)

## Problem

Every event is one synchronous store write, on the model's streaming path.

1. **One event, one write, no batching.** `recordEvent` calls
   `Store.AppendEvent` for every event, synchronously and best-effort
   (`internal/server/executor.go:442-460`). `deltaStream` emits from two
   goroutines (the provider callback and the 30 ms timer,
   `internal/runtime/delta_stream.go:20-61`), so a turn interleaves many
   single writes with its tool calls.
2. **Postgres pays four round trips per 96-byte frame.** `AppendEvent` opens a
   transaction, runs `SELECT COALESCE(MAX(seq),0)+1`, marshals, inserts and
   commits (`internal/store/postgres.go:668-702`). Streaming a 4 KB answer
   is ~40 transactions; a long turn is thousands.
3. **Sequence numbers can collide.** The `events` table has no unique
   constraint on `(task_id, seq)` (`postgres.go:74-81`) and `MAX(seq)+1` takes
   no lock. Two concurrent appenders for one task (a delta timer and the main
   loop; or two servers on one Postgres) can both pick the same `next`, and
   `ListEvents(after_seq)` then drops one of the two.
4. **The assigned sequence never reaches the notifier.**
   `AppendEvent(&ev)` assigns `Seq` to its own clone (`memory.go:745-754`,
   `postgres.go:687-691`); `recordEvent` then publishes `Seq: ev.Seq`
   (`executor.go:458`), which is always zero. `docs/api.md:648` documents a
   real `"seq":12` in the notification.

## Goal

1. One store round trip per batch of events instead of one per event.
2. A single writer per task assigns contiguous, unique sequences, so
   `after_seq` never skips an event.
3. The sequence assigned by the store is returned to the caller, so
   notifications carry it.
4. Streaming stays as live as today: a delta is visible to subscribers within
   the existing latency budget, and durable events (questions, approvals,
   terminal states) are never delayed behind a queue.

## Non-goals

- Retention (029) or the SSE read path (028).
- Changing event JSON or the store's read APIs.
- A message queue or an out-of-process writer: the queue is in-process and
  drained on shutdown.
- Making `AppendEvent` asynchronous for callers that need the sequence: the
  single-event method stays, implemented on top of the batch path.

## Design

### 1. Store interface

```go
// EventBatchStore is implemented by stores that persist events in batches.
// AppendEvents assigns each event its sequence and returns them in input
// order (e.Seq is set on the caller's value); on error no event is assumed
// stored.
type EventBatchStore interface {
    AppendEvents(ctx context.Context, events []*core.Event) error
}
```

`Memory` implements it under one `mu.Lock`: assign `eventSeq[task]++` per
event, append, index, notify once. `Postgres` implements it in one
transaction: lock per task (`SELECT pg_advisory_xact_lock(hashtext($task))`),
read the maximum once, insert all rows (a single multi-row `INSERT` or
`pgx.CopyFrom`), commit. A unique index `events_task_seq_uniq (task_id, seq)`
is added after a one-time de-duplication migration; a duplicate can then no
longer be lost silently.

`AppendEvent` stays in `EventStore` and is implemented as a one-element
`AppendEvents`.

### 2. The writer

`internal/server` gets one `eventWriter` per `Server`:

```
Record(ev core.Event)            // enqueue, never blocks for stream frames
FlushTask(taskID string) error   // drain that task's queued events
Close() error                   // drain all, then stop
```

- A bounded queue (default 4,096 events) grouped per task by the writer.
- The writer drains when the queue reaches a batch size (default 64), on a
  10 ms tick, or when `FlushTask` is called.
- **Durable events flush immediately**: anything that is not a stream frame
  (029 §1), and every approval/question-related event, is flushed before
  `Record` returns, preserving today's ordering guarantee that a client which
  is told about a question can fetch it.
- **Backpressure**: when the queue is full, stream frames are dropped (the
  final text reconciles, `delta_stream.finish`); record events block until
  space is available or `ctx` ends.
- On task end the executor calls `FlushTask` before the final transition, so
  `task.completed`/`failed` are stored before the task state they describe
  (the existing `completionHold` reason, `executor.go:742-752`).
- The writer returns the assigned sequence through the notification callback:
  `recordEvent` publishes after the append, with `Seq` from the stored event.

### 3. Ordering

Per task, the queue preserves call order. Across tasks there is no order to
preserve. `WaitEvents` readers see a prefix of each task's log, as today;
nothing depends on two tasks' events being interleaved in a particular way.

## Alternatives

- **Only optimise Postgres** (`INSERT … SELECT MAX+1` in one statement):
  halves the round trips but keeps one statement per event and does not fix
  the notification sequence.
- **A sequence per task in memory, persisted with the event**: the same
  single-writer idea, but two daemons on one Postgres would still collide
  without the advisory lock or a database sequence.
- **`nextval` on one global sequence**: breaks per-task contiguity that
  `after_seq` and retention rely on.

## Compatibility

- Additive interface; stores without `EventBatchStore` are wrapped by the
  writer calling `AppendEvent` in order.
- Notifications start carrying a non-zero `Seq`, which clients already accept
  (`Notification.Seq` has `omitempty`).
- The unique index may reject historical duplicate `(task_id, seq)` rows:
  the migration keeps the lowest `id` per pair and deletes the others, after
  logging the count. `docs/OPERATIONS.md` documents it.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S30-1 | 1,000 stream frames reach the store in ≤ 20 `AppendEvents` calls (fake store counts calls) | `internal/server/executor_test.go` |
| S30-2 | Order is preserved per task and sequences are contiguous from the cursor | same |
| S30-3 | Two goroutines append to one task concurrently 1,000 times: `(task_id, seq)` is unique and every event is listed after its predecessor (Memory and Postgres) | `internal/store/memory_test.go`, `postgres_test.go` |
| S30-4 | A question/approval event is stored before the tool returns (a client reading right after gets it) | `internal/server/executor_test.go` |
| S30-5 | The notification for a stored event carries its sequence | same |
| S30-6 | A full queue drops stream frames but never a record event; `Close` drains everything | same |
| S30-7 | The migration removes duplicate `(task_id, seq)` rows and the unique index rejects a new duplicate | `internal/store/postgres_test.go` (skips without `ONLYBASH_DB_URL`) |

Regression: `BenchmarkAppendEvent`, `TestPerformanceBudgetStore` and the SSE
latency budget must still pass.

## Acceptance

- With the Postgres store, a 1,000-frame stream performs ≤ 20 transactions
  (instrumented `pgx` tracer or a counting wrapper), from ~1,000 transactions
  (~4,000 round trips).
- Memory `AppendEvent` at 100k events does not regress more than 10 % against
  `evidence/163` (1.1 µs/op), and the batched path is at least 2× faster per
  event.
- The SSE latency budget (≤ 200 ms, `TestPerformanceBudgetStreamLatency`)
  holds with the queue in front of the store.
- No test observes a missing or duplicated sequence under `-race`.
- `go build ./...`, `go vet ./...`, `go test -race ./internal/server
  ./internal/store ./internal/api` pass.

## Rollout

Store interface and implementations first (opt-in via type assertion), then
the writer in the executor, then the Postgres unique index migration as its
own commit with the de-duplication report. `docs/OPERATIONS.md` gains the
migration note; no user-facing setting changes.
