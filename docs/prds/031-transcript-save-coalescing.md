# PRD-031: Coalesced transcript saves

Status: proposed · Wave: 1 · Depends on: 004 · Enables: —

## Problem

`SaveAsync` was added by PRD-004 to keep persistence off the model loop, but it
does its expensive work *before* coalescing.

1. **Every `SaveAsync` call re-encodes the whole transcript.** It takes the
   lock and calls `payloadLocked`, which allocates a buffer the size of the
   transcript and copies every cached entry into it
   (`internal/runtime/transcript.go:210-230`, `:387-413`). Only then does it
   publish the payload to the writer and let bursts coalesce
   (`:220-229`).
2. **The loop calls it often.** Once per tool round (`loop.go:570`), after an
   emergency prune (`:345`) and at the end of a run (`:582`), plus the
   synchronous `Save` after the user prompt (`:270`) and on completion
   (`:472`). A 100-round run with a 1 MB transcript copies 100 MB to write
   perhaps 10 files.
3. **It is unmeasured.** `BenchmarkTranscriptSave`
   (`internal/runtime/perf_bench_internal_test.go:37-46`) covers the
   synchronous path only; at 1,000 entries it is ~3.35 ms/op and 353 KB/op
   (`evidence/163`). Nothing guards the async path, and
   `TestTranscriptSaveAsyncCoalescesAndDrains`
   (`transcript_size_test.go:75-96`) only checks that the final file is
   correct.

## Goal

Make coalescing real: however many `SaveAsync` calls arrive while a write is
in flight, the transcript is encoded at most once more, and the file always
ends up with the newest state.

## Non-goals

- Changing the file format or the atomic write (`writeTranscriptFile`,
  `transcript.go:335-373`).
- Changing `Save`'s synchronous durability contract.
- Incremental byte ranges (an append-only on-disk log): the payload build is
  cheap once per write; this PRD removes the N×, not the 1×.

## Design

1. **Enqueue a version, not a payload.** `Transcript` gains an
   `atomic.Uint64` version bumped by `Append`, `Replace` and `Prune` after
   their mutation. `SaveAsync` records `want := version.Load()` under `saveQ`
   and marks pending; it does no encoding and takes no `mu`.
2. **Encode in the writer.** `drainSaves` takes the pending version, then
   (under `mu`) builds the payload once and writes it. If the version has
   moved on by the time the write finishes, the loop writes again; if not, it
   stops. A burst of 100 calls during one write collapses to one rebuild.
3. **Skip no-op saves.** Keep `writtenVersion`; if `want == writtenVersion`
   the drain returns without touching the disk.
4. **Keep `Save` as the barrier.** `Save` still calls `waitSaves`, then builds
   and writes synchronously, so a caller that needs durability (task
   completion, `Prune` after an emergency trim) is unchanged. Errors from the
   background writer are still returned by the next `Save` and cleared
   (`waitSaves`, `:257-269`).
5. **Shutdown.** No new API: the existing `Save` barrier at the end of a run
   drains the writer.

## Alternatives

- **Keep the payload and rely on the writer already coalescing**: it does
  coalesce the *writes* (`pendingSave` is replaced), but the caller still pays
  the encode; at 353 KB per call this is the cost worth removing.
- **Debounce with a timer**: adds latency and a timer per transcript; the
  version check is simpler and writes as soon as the writer is free.

## Compatibility

No file-format, API or behaviour change. The only observable difference is
fewer intermediate writes, which are already unspecified (the file is atomic
at every point).

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S31-1 | A burst of 100 `SaveAsync` calls over a 1,000-entry transcript, then one `Save` to drain: at most 2 payload builds' worth of allocation (`testing.AllocsPerRun`, budget from the existing 353 KB/op baseline) | `internal/runtime/transcript_size_test.go` |
| S31-2 | The file after a burst equals the file written by one synchronous `Save` (byte for byte) | same |
| S31-3 | A `SaveAsync` with no change since the last write performs no write (a package-private `writeTranscriptFile` counter for tests) | same |
| S31-4 | A write error is reported by the next `Save` and cleared afterwards | same |
| S31-5 | Appending while the writer runs never loses an entry: final `Load()` has every entry and the right `Size()` (extends the existing S-test) | `transcript_size_test.go:75` |

## Acceptance

- New `BenchmarkTranscriptSaveAsyncBurst` (1,000 entries, 100 calls):
  ≤ 1 MB/op allocated, from ~35 MB (100 × 353 KB), and no more than 2 file
  writes.
- `BenchmarkTranscriptSave` (synchronous) does not regress.
- `TestTranscriptSaveAsyncCoalescesAndDrains` and the transcript size tests
  pass under `-race`.

## Rollout

One PR in `internal/runtime` with the benchmark and budget test, per PRD-007's
pattern. No docs change beyond a line in `docs/OPERATIONS.md`'s performance
budgets table.
