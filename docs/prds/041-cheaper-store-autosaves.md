# PRD-041: Cheaper store autosaves

Status: proposed · Wave: 3 · Depends on: 003 (indexes), 004 (coalesced saves), 031 (save coalescing) · Enables: 038 (profile input)

Measured with `go test -run '^$' -bench 'BenchmarkMemorySave' -benchmem ./internal/store`
on the v0.8.133 dev tree (Go 1.27.4, linux/amd64).

## Problem

The per-user daemon rewrites `state.json` on every autosave tick
(`internal/server/server.go:115`; `internal/store/memory_persist.go:241`),
and one save at the 10,000-event steady state costs:

**28.8-42.7 ms/op, 5,155,044-5,155,615 B/op, 10,112-10,150 allocs/op**
(`BenchmarkMemorySave`: one appended event then `Save`, after PRD-004's
encoding cache exists).

Three costs are visible in the code and in the allocation profile:

1. **A fresh key string per record per save.** Every record's cache key is
   built by concatenation: `"e:"+e.ID+":"+itoa(e.Seq)`
   (`memory_persist.go:374`), and the same for agents, sessions, tasks and
   workflow runs (`:344`, `:354`, `:364`, `:412`). At 10k events that is
   ~10k string allocations per save - the allocation count is the record
   count.
2. **The encode buffer grows from zero every time.**
   `var buf bytes.Buffer` (`:322`) is new on each save, so appending ~5 MB of
   cached raw JSON re-grows and copies it. In the allocation profile
   `bytes.growSlice` is 27.56 MB of 76.18 MB total (36 %), and
   `Memory.Save` another 16.72 MB flat (22 %) - both dominated by the buffer.
   The next save throws the capacity away.
3. **The cache map is rebuilt on every save.** `next := make(map[string]json.RawMessage, …)`
   (`:309`) allocates a map sized for every record, then replaces
   `m.encodeCache` (`:422`); the old map is garbage.

The final `data := buf.Bytes()` (`:424`) is written synchronously by
`writeFileAtomic` (`:492-513`), so the buffer's lifetime could extend across
saves without any copy.

## Goal

Keep the same state file format and the same per-record encoding cache, but
make a save allocate in proportion to what changed, not to the whole store:
no per-record key strings, a reused and pre-sized buffer, and a reused cache
map.

## Non-goals

- Changing the state file format, its JSON field names or its contents.
- Changing when saves happen (autosave, coalescing, flush-on-shutdown).
- Moving events to the per-session logs (`logs != nil` already skips them,
  `memory_persist.go:276-278`).
- Changing the memory/Postgres store semantics or the clone-on-write
  isolation of `AppendEvent` (`memory.go:1282`, `:1350`): callers may keep
  mutating the event they passed.

## Design

### 1. Struct cache keys

```go
type encKey struct {
    kind byte // 'a', 's', 't', 'e', 'w'
    id   string
    ver  int64 // version, or seq for events
}
map[encKey]json.RawMessage
```

No allocation; `id` is the existing string header. The cache hit condition is
the same (kind, id, version/seq).

### 2. Reuse the encode buffer

`Memory` keeps `encBuf []byte` and `encLen int`:

- on save: `buf := m.encBuf[:0]`; if cap is short,
  `buf = make([]byte, 0, m.encLen+m.encLen/8+64<<10)`;
- append JSON with `append(buf, ...)` (or a `bytes.Buffer` initialized over
  it via `bytes.NewBuffer(buf)` and read back with `Buffer.Bytes()`);
- after a successful write, `m.encBuf, m.encLen = data, len(data)`.

`writeFileAtomic` copies to the kernel before returning, so reuse after it is
safe. A failed write keeps the old buffer contents (harmless: the next save
starts at `[:0]`).

### 3. Reuse the cache map

Keep two maps and swap: `next := m.encodeSpare; clear(next); …; m.encodeSpare = m.encodeCache; m.encodeCache = next`.
`clear` on a map of the same size class keeps its buckets, so the steady
state allocates nothing for the cache.

### 4. Pre-size the raws slice

The `raws []json.RawMessage` scratch slice (`:342`) is reused across the
arrays already; give it the capacity of the largest array once and reuse it
for the whole save (no per-array growth).

## Alternatives

- **Write the file incrementally as records are appended** (no whole-file
  rewrite): the state file is one JSON object, so that needs a new format or
  a compaction step - out of scope, and PRD-029 already moved events out.
- **Drop the encoding cache and marshal everything each save:** removes the
  key cost but re-marshals 10k records per save; the cache exists because
  that is slower.
- **Keep the cache keyed by pointer identity:** records are replaced, not
  mutated (`memory_persist.go:254-257`), so `*core.Event` identity would work
  for the cache, but the pointer is not stable across the clone on append and
  would tie the cache to the event's lifetime. The struct key is simpler.
- **Do nothing because saves are async:** `Save` holds `m.save` and runs on
  the autosave goroutine, but it also holds `m.mu.RLock` for the copy phase
  and burns CPU/GC that competes with request handling; 5 MB per save at the
  daemon's cadence is real pressure.

## Compatibility

- The state file is byte-compatible (same JSON), proven by
  `TestMemoryFileRoundTrip` and the existing save tests.
- Cache semantics are unchanged: an entry is reused only for the same
  (kind, id, version/seq); a version bump re-encodes.
- No settings, API, CLI or TUI change.

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- the memory/file round-trip tests unchanged (`memory_persist_test.go`);
- `go test -race ./internal/store ./internal/server ./internal/api`;
- the e2e suite (the daemon persists and restores sessions);
- `testdata/inventory.golden` (036) unchanged;
- `BenchmarkAppendEvent` and `BenchmarkListEvents` no worse than 10 %.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S41-1 | `BenchmarkMemorySave`: ≤ 2,500 allocs/op, ≤ 2,000,000 B/op, benchstat ≥ 30 % faster | `internal/store/perf_bench_test.go` |
| S41-2 | A save after one append encodes exactly one record (cache miss counter) | new test |
| S41-3 | Two saves with no changes produce identical bytes apart from `saved_at`, and the second is a no-op via the fingerprint (`:248-252`) | `memory_persist_test.go` |
| S41-4 | Round-trip: save, reopen, save, decode - every field equal, including events, workflow runs and event_seq | `memory_persist_test.go` |
| S41-5 | `AppendEvent` and `ListEvents` regress by no more than 10 % | benchmarks |
| S41-6 | A failed write (read-only dir) leaves the old file intact and the next save succeeds | new test |
| S41-7 | `go test -race ./internal/store ./internal/server` passes | CI |

## Acceptance

- `BenchmarkMemorySave` at 10k events: allocs/op ≤ 2,500 (from ~10,130),
  B/op ≤ 2 MB (from 5.15 MB), and ≥30 % faster by benchstat over 10 runs
  (from the 28.8-42.7 ms range).
- The state file decodes to the same data as before (S41-4).
- No regression beyond 10 % on the append/list benchmarks.
- `go test -race ./...` and the e2e suite pass.

## Rollout

One PR: key type first (mechanical), then buffer reuse, then map reuse, each
with the benchmark in the commit message. No user-visible change; no docs
change beyond a line in `docs/OPERATIONS.md` if the save cadence notes need it.

## Implementation note (P152 wave 3, 2026-12-21)

All four changes shipped: `encKey{kind, id, ver}` cache keys, a reused encode
buffer (`Memory.encBuf`), two swapped cache maps cleared in place, and a
pre-sized raws slice. Measured `BenchmarkMemorySave` at 10k events:
23,691,894 ns → 16,066,401 ns, 5,155,390 B → 350,713 B and 10,130 → 33
allocs, against targets of ≥ 30 % faster, ≤ 2 MB and ≤ 2,500 allocs. Evidence:
`evidence/167-hot-paths-wave3.txt`.
