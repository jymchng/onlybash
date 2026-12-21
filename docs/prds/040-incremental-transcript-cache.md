# PRD-040: Incremental transcript cache for scrolled updates

Status: proposed · Wave: 3 · Depends on: 001 (render cache), 006 (off-main work), 007 (benchmarks) · Enables: 038 (profile input)

Measured with `go test -run '^$' -bench 'BenchmarkScrolledUpdate|BenchmarkView1000$' -benchmem ./internal/tui`
on the v0.8.133 dev tree (Go 1.27.4, linux/amd64, noisy shared machine - use ranges).

## Problem

PRD-001 caches each history entry's spaced layout and the flattened line list,
but the cache is still rebuilt too eagerly:

1. **Every dynamic entry is re-expanded on every call.**
   `prepareCache` (`internal/tui/render_cache.go:81-107`) walks all entries and
   leaves dynamic ones (`ce.dynamic`) without a cached layout; `historyFlatLines`
   (`:149-219`) then calls `m.expandEntry` for each dynamic entry on every
   invocation (`:166-173`) just to compute the cache signature, even when
   nothing changed. `expandEntry` (`:112-124`) runs string replacement and up to
   three marker expansions (`expandToolGroups`, `expandAgentRows`,
   `expandErrors`).
2. **`hasDynamic` is a full scan.** `render_cache.go:135-142` walks every entry
   on every call.
3. **The whole flat list is rebuilt when the signature changes.** Any change
   in one dynamic entry (`:180-213`) re-runs `spaceBlocks` for all dynamic
   entries and re-appends every line of the transcript - thousands of lines
   for the 1,000-block benchmark history.
4. **The work happens twice per tick.** `conversationBody`
   (`internal/tui/app.go:2273`) runs from the update path and again from
   `View` (`render_cache.go:311`, `:320`), so a scrolled animation tick pays
   both.
5. **It shows in the profile.** Over `BenchmarkScrolledUpdate` +
   `BenchmarkKeyRune` (6.59 s of samples): `historyFlatLines` 1.37 s
   cumulative (20.8 %), `prepareCache` 0.78 s (11.8 %), plus ~40 % in GC and
   runtime work (memmove, span scanning, object scanning) driven by the
   271 KB allocated per scrolled update.
6. **The numbers.** `BenchmarkScrolledUpdate`: **1.87-3.43 ms/op,
   271,165-271,188 B/op, 109 allocs/op**. `BenchmarkView1000`: 299-378 µs,
   12,072 B/op, 59 allocs.

## Goal

Make a scrolled update touch only what changed: O(1) dynamic detection,
cached dynamic expansions, and an incrementally spliced flat line list, with
byte-identical rendering.

## Non-goals

- Changing the visual output, the layout, or the marker syntax.
- Rewriting rendering to a retained-mode widget tree.
- Touching the live tail (shell/answer/queue) path.
- `internal/tui/slash.go` or the command surface: another change is in flight
  there.

## Design

### 1. Track dynamic entries instead of scanning

`renderCache` gains `dynCount int` (and `dynIdx []int`, the entry positions),
maintained by `prepareCache` as it syncs entries. `hasDynamic()` becomes
`rc.dynCount > 0`.

### 2. Cache each dynamic entry's expansion

```go
type cachedEntry struct {
    ...
    expanded     string // dynamic: expandEntry(raw) result
    expandedKey  uint64 // hash of raw, width, plain, expandTools, headerDone
}
```

`historyFlatLines` computes the key for each dynamic entry from cheap inputs
(no expansion), compares it with `expandedKey`, and calls `expandEntry` only
on a miss. The header replacement is first-header-only and positional, so
`headerDone` is part of the key (it is already threaded through the loop).

### 3. Splice the flat list incrementally

`renderCache` keeps `flatStart []int` (the index in `flat` where each entry
begins) alongside `flat`. On a signature change:

1. find the first entry whose key changed (the loop in §2 already visits
   them in order);
2. truncate `flat` to `flatStart[i]` and recompute only entries `i..n`;
3. keep the prefix and the `lastNonEmpty`/`endsNL` bookkeeping for it.

A streaming tail changes only the last dynamic entry, so a tick becomes
O(tail lines) instead of O(transcript lines).

### 4. Reuse the scratch slice

`dynTexts` (`:163-165`) moves onto `renderCache` so a call allocates no
scratch slice.

### 5. Measure twice

The acceptance benchmark runs `Update` + `View` exactly as the benchmark does
today (`perf_bench_test.go:49-58`) so the double walk is included; the design
should make the second walk hit the cache.

## Alternatives

- **Only drop `sc.Text()`-style costs in the TUI.** Not where the profile is.
- **Cache the final `conversationBody` string keyed by the whole model.** Any
  field change invalidates it; the model is large and value-copied, so the key
  costs as much as the render.
- **Memoise `expandEntry` with a global map.** Unbounded growth across a
  session; the per-entry cache is bounded by the history length.

## Compatibility

- Pure rendering cache change: the bytes drawn are identical (S40-1).
- No settings, no API, no CLI change.
- Memory: `flatStart` and per-entry expanded strings are proportional to the
  transcript already held; dynamic entries are few (tool groups, agent rows).

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- a golden test that, for a corpus of histories (static only, dynamic markers,
  header marker, tool groups, agent rows, error markers, trailing no-newline,
  mixed), asserts `cachedHistoryBody` equals the existing `legacyHistoryBody`
  oracle byte for byte whenever `historyFlatLines` reports `ok`;
- the existing `render_test.go` and `ui_responsiveness_test.go` unchanged;
- `scripts/model-gate.sh`, which drives the TUI's own key handling end to end;
- `go test -race ./internal/tui`;
- `testdata/inventory.golden` (036) unchanged.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S40-1 | Golden parity: new cache output == `legacyHistoryBody` for every corpus model | `internal/tui/render_cache_test.go` |
| S40-2 | benchstat (10 runs, 95 %): `ScrolledUpdate` ns/op −30 %, B/op −50 % | `perf_bench_test.go` |
| S40-3 | `View1000` and `View1000Styled` do not regress by more than 5 % | same |
| S40-4 | A model with 1,000 static entries and one dynamic tail: second call does no `expandEntry` (counter) and does not re-flatten the static prefix | new test |
| S40-5 | `hasDynamic` is O(1): a 1,000-entry history with one dynamic entry calls the scan once (instrumented) | new test |
| S40-6 | Scrolled rendering with the header marker still replaces only the first header | existing tests + S40-1 |
| S40-7 | `go test -race ./internal/tui` and the model gate pass | CI |

## Acceptance

- benchstat over 10 runs: `BenchmarkScrolledUpdate` ≥30 % faster and ≥50 %
  fewer bytes; no TUI benchmark worse by >5 %.
- Allocations per scrolled update ≤ 60 (from 109) and bytes ≤ 135 KB (from
  271 KB).
- S40-1 passes for every corpus model.
- `go test -race ./...`, e2e and the model gate pass.

## Rollout

Land the per-entry dynamic cache and the splice behind the existing
`renderCache` in one PR, with the golden corpus first (it is the oracle). The
fallback `legacyHistoryBody` path stays: layouts the cache cannot represent
keep using it, as today.

## Implementation note (P152 wave 3, 2026-12-21)

Mostly shipped, with one deliberate deviation. `renderCache` now keeps an O(1)
dynamic count, splices the flat list from the first changed entry, caches the
joined body, and `bodyView` stops copying the whole line slice to replace one
line. The per-entry **expansion cache was not taken**: the proposed key hashes
only the raw entry and width, so it goes stale when `toolGroups`, `agentRows`
or `expandedErrs` change while the raw entry does not - `TestRenderCacheMatchesLegacy`
caught exactly that. Dynamic entries are still expanded from live state every
call; the splice and body cache are what pay.

Measured: `BenchmarkScrolledUpdate` 1,915,589 ns → 529,421-708,700 ns and
271,174 B → 59,238 B, with `BenchmarkView1000` unchanged or slightly faster.
The ≤ 60 allocation target is not met (109 remain, all in the bottom UI -
footer, input frame, header - not the transcript). Evidence:
`evidence/167-hot-paths-wave3.txt`.
