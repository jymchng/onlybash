# PRD-007: Benchmarks, performance budgets and regression gates

Status: implemented · Depends on: 001–006

## Problem

The repository has no committed benchmarks (`grep '^func Benchmark'` finds
none) and no performance checks in CI (`docs/BRANCHING.md`, `.github/workflows/ci.yml`).
The performance regressions behind PRD-000–006 accumulated unnoticed. TUI
render cost, store scans and transcript marshalling are invisible to unit
tests because they assert correctness, not cost.

## Design

1. **Benchmark suite (no network, deterministic sizes).**
   - `internal/tui/render_bench_test.go`: `BenchmarkView` and
     `BenchmarkScrolledUpdate` over 50/200/1,000 synthetic blocks (the
     workloads in `evidence/158-performance-probe-baseline.txt`), plain and
     styled, plus `BenchmarkKeyRune` and `BenchmarkAgentViewBody`.
   - `internal/store/memory_bench_test.go`: `BenchmarkListEvents` (100k
     events, window 10), `BenchmarkAppendEvent` (100k live events),
     `BenchmarkListTasks` (10k tasks, session filter + limit),
     `BenchmarkMemorySave` (10k events).
   - `internal/runtime/transcript_bench_test.go`: `BenchmarkTranscriptSize`,
     `BenchmarkTranscriptSave`, `BenchmarkTranscriptPrune`,
     `BenchmarkContextBreakdown` (1,000 entries), `BenchmarkTranscriptMessages`.
   - `internal/model/stream_bench_test.go`: parse an SSE fixture into deltas
     (no network, bytes.Reader).
   - `internal/api/stream_bench_test.go`: throughput of `streamTaskEvents`
     delivering 1,000 events to one subscriber via `httptest`.

2. **Budgets asserted in normal tests (not `-bench` only).**
   Use `testing.B` for reporting, and separate `TestPerformanceBudget*`
   tests with generous bounds that catch order-of-magnitude regressions on
   CI runners:
   - TUI `View` at 1,000 blocks: allocations ≤ 2,000/op and time ≤ 8 ms/op
     (target after PRD-001 is < 100 KB, < 2 ms; CI bound leaves 4× headroom).
   - `store.ListEvents` with 100k events, window 10: ≤ 50 µs/op (target
     < 5 µs).
   - `Transcript.Size` with 1,000 entries: ≤ 50 µs/op (target O(1)).
   - `Memory.Save` with 10k events: ≤ 50 ms/op (target < 15 ms).
   - SSE delivery latency: event written within 200 ms of append (target
     50 ms; CI machine slack).
   These run with `-short` still enabled by default in `go test ./...`? Keep
   them normal tests but skip under `-short` to keep local `go test -short`
   quick; CI runs full `go test -race ./...` so they execute.

3. **CI.**
   - Add a `Benchmark smoke` step to `.github/workflows/ci.yml` (after unit
     tests, ubuntu-latest): `go test -run '^$' -bench 'Benchmark(View|ListEvents|TranscriptSize|MemorySave)' -benchtime=1x ./internal/tui ./internal/store ./internal/runtime`
     — smoke only, never fail on timing noise. Budget tests above are the
     actual gate and already run in `go test -race ./...`.
   - Document the budgets and how to run them in `docs/OPERATIONS.md`
     (performance section) and `CONTRIBUTING.md`.

4. **Baseline capture.**
   `evidence/158-performance-probe-baseline.txt` is the pre-change baseline.
   After each PRD lands, append its before/after benchmark output to
   `evidence/159-performance-improvements.txt` (or per-PRD evidence file).

## Acceptance

- Benchmarks compile and run with `-race`.
- Each budget test fails if its corresponding PRD's optimisation is
  reverted (verify by temporarily reverting the key line for at least
  PRD-001 and PRD-004, as done for the `/model` gate).
- CI stays green on `main` and the release flow (patch tag) is unchanged.
- Docs: `docs/OPERATIONS.md` performance section, `CONTRIBUTING.md`
  benchmark command, `CHANGELOG.md` entry.
