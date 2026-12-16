# PRD-003: Indexed store, paginated lists, incremental autosave

Status: implemented · Depends on: — · Enables: 002

## Problem

`store.Memory` is correct and concurrency-safe but linear-scan and
deep-copy on every list:

- `ListEvents` scans the global `m.events` slice per call, clones matches and
  sorts (`memory.go:557-575`). Measured 19–25 µs at 1k, 117–138 µs at 10k,
  1.37–1.64 ms at 100k events — and it runs on every SSE tick (PRD-002) and
  every subagent poll.
- `ListTasks`, `ListSessions`, `ListAgents` iterate all records, clone, sort,
  then `limit` (`memory.go:175-198, 358-388, 502-528`). Cloning is needed for
  isolation, but not for records that will be discarded by filter/limit.
- Several HTTP handlers scan all tasks themselves: `/v1/tasks/{id}/subagents`
  (`routes_tasks.go:317-335`), idempotency replay `findTaskByKey`
  (`routes_tasks.go:175-186`), session delete (`routes_sessions.go:214`),
  compact's running check (`routes_compact.go:52`), `messenger.recipients`
  (`messenger.go:50-115`).
- Persistence: `StartAutosave` every 5 s serializes the whole store
  (`memory_persist.go:128-181`); measured ~8–13 ms / 0.3 MB at 1k events and
  153–190 ms / 4.9 MB at 10k events; grows linearly forever. Only `model.delta`
  events of *finished* tasks are dropped; all other events and all tasks
  remain in memory and in the snapshot forever.
- Postgres: `ListEvents` is indexed and ordered by `(task_id, seq)`, good;
  `AppendEvent` does `SELECT MAX(seq)+1` in a transaction per event, O(log n)
  but two round-trips and contention per delta chunk. `ListTasks`/`ListSessions`
  have indexes on filter columns but no `(session_id, created_at)` ordering
  index for pagination keyset scans; no `parent_task_id` column/index for
  subagents; no retention/partitioning.

## Design

1. **Memory indexes.**
   - `eventsByTask map[string][]*core.Event` (append-only per task, naturally
     sorted by seq). `ListEvents` binary-searches `afterSeq` and clones only
     the requested window; honour `limit` *before* cloning. `AppendEvent`
     stays O(1). Remove the per-call sort.
   - `tasksBySession map[string][]string`, `tasksByAgent`, `tasksByState`,
     `tasksByParent map[string][]string` (insertion-ordered or backed by a
     sorted slice kept on write). `ListTasks` picks the narrowest index for
     the filter, applies `limit` before cloning, returns in created order.
   - Same for sessions by agent/status and agents by name.
   - A secondary index `taskByIDKey map[string]string` for idempotency key →
     task id so `findTaskByKey` is O(1).
   - All indexes updated in the same critical sections as the maps; tests
     compare index behaviour against a brute-force reference on random ops.

2. **Store interface additions** (backwards-compatible; implement both
   stores):
   - `ListSubagents(ctx, parentTaskID, limit)` (used by `/subagents` and the
     TUI tree fetch).
   - `FindTaskByIdempotencyKey(ctx, key)` (used by replay).
   - Keep existing `ListTasks`/`ListSessions` signatures; add optional
     `TaskPage`/`SessionPage` keyset pagination (`?after_id=&limit=`) so the
     hub and API never need every task: `GET /v1/tasks?session_id=&limit=200`
     already exists; hub should request by session or a bounded recent page.
   - `TaskFilter.ParentTaskID` and `TaskFilter.ProjectDir` (or a dedicated
     `ListTasksByProject`) so the hub can fetch only its directory.
   - `SessionFilter.UpdatedSince`/keyset cursor for hub incremental refresh.

3. **Trim listing payloads.** Add `?view=slim` (or default slimming for
   list responses) so `GET /v1/tasks` and `/v1/sessions` omit large fields
   (`result`, `input` truncated? Keep `input` because the hub shows brief;
   `result` is the big one) and add `GET /v1/sessions/count?alive=true`
   (or reuse `GET /v1/sessions?alive=true&count=true`) for the footer badge.
   Document any new parameter in `docs/api.md`.

4. **Incremental autosave.**
   - Write a **journal/append or per-entity dirty set**: keep an in-memory
     `dirtyAgents`, `dirtySessions`, `dirtyTasks`, `dirtyEventsAfterSeq` set;
     `Save` writes only changed entities to a sidecar log (`state.wal.jsonl`
     or a temp-dir of records) and compacts into `state.json` less often
     (e.g. every 5 min or when WAL > threshold). On load, replay WAL over
     the snapshot.
   - Simpler alternative acceptable for first step: keep `state.json` format
     unchanged but track `fingerprint` per map so `Save` skips unchanged
     sections and generates the JSON once; plus **event retention**: drop
     `model.delta` events for *all* tasks older than a bounded window (e.g.
     keep last 10 min / last task's deltas), and cap stored events per task
     with a documented policy. Must update
     `TestMemoryFileRoundTrip` expectations (still: finished task's deltas
     dropped, running task's kept) and `docs/api.md`'s daemon persistence
     note.
   - Ensure `Save` never holds the write lock during I/O (already snapshot
     first; keep it) and coalesce if a save is running.

5. **Postgres.**
   - Add schema migration (idempotent DDL in `schema`): `parent_task_id text`
     column + index `(parent_task_id)`, `(session_id, created_at, id)`
     index, `events(task_id, seq)` already exists; `idempotency_key` column on
     tasks with unique partial index for O(1) replay lookup.
   - `ListEvents` already keyset-indexed; ensure `limit` default sensible.
   - Retention job (optional, off by default) deleting old events by
     `task_id`/age would be a separate operational PRD; do not auto-delete
     user audit data without an explicit setting.

## Compatibility

- Wire format of stored state stays readable: loader accepts old
  `state.json`; WAL is a new optional file under `daemon/`. If WAL approach
  is too large for first PR, ship the per-section fingerprint + indexes
  first and add WAL as a follow-up commit on the same PRD branch.
- API additions are additive; update `docs/api.md`.

## Acceptance

- `BenchmarkListEvents`: 100k events, window of 10, < 5 µs/op and constant
  allocs independent of total (from ~1.4–1.6 ms).
- `BenchmarkAppendEvent`: 100k events, < 2 µs/op, no allocation growth with
  total events (from ~16–23 µs due to map/lock/ID; remove the clone in
  hot path only if callers pass fresh events; otherwise keep clone and
  show O(1) scaling).
- `BenchmarkSave`: 10k events < 15 ms/op (from 153–190 ms) after
  incremental/retention changes.
- Brute-force property test for every index.
- API tests for subagents route using `ListSubagents` (no `ListTasks` call,
  verified with a counting store), idempotency replay O(1), hub slim list.
- Existing store tests (`memory_test.go`, `memory_persist_test.go`,
  `postgres_test.go`) pass; Postgres schema applies idempotently.
