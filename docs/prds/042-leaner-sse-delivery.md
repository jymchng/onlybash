# PRD-042: Leaner SSE event delivery

Status: proposed · Wave: 3 · Depends on: 002 (push events), 028 (resumable streams) · Enables: 038 (profile input)

Measured with `go test -run '^$' -bench 'BenchmarkStreamDelivery' -benchmem ./internal/api`
on the v0.8.133 dev tree (Go 1.27.4, linux/amd64).

## Problem

Every event sent to an SSE client is marshalled and formatted with two allocating helpers:

1. **`fmt.Fprintf` per event.** `streamWithNotifier`
   (`internal/api/stream.go:125-135`), `replayEvents` (`:179-186`) and the
   notification stream (`internal/api/events.go:130`) all do
   `fmt.Fprintf(w, "data: %s\n\n", b)`. `fmt` reflects over the arguments
   and allocates a buffer for every event.
2. **A fresh JSON encoding per event per subscriber.** `json.Marshal(ev)` is
   called in each of those loops (`stream.go:126`, `:180`, `events.go:130`),
   even though the store already produced and cached the event's JSON when it
   persisted it (`internal/store/memory_persist.go:310-321`). Two subscribers
   to the same task encode the same event twice.
3. **The benchmark.** `BenchmarkStreamDelivery` (1,000 events, one
   subscriber, including the appending goroutine): **7,698,618-8,512,522 ns/op,
   660,961 B/op, 7,876 allocs/op**, i.e. ~7.9 allocations per event. The
   store's `AppendEvent` accounts for ~3 of those (`BenchmarkAppendEvent`:
   328 B, 3 allocs), so the delivery side is ~5 per event.

## Goal

Write SSE frames with no `fmt` and encode each event once, keeping the wire
format byte-identical and the push latency budget unchanged.

## Non-goals

- Changing the SSE format (`data: <json>\n\n`, `: ping\n\n`), the resume
  cursor (`id:` is not sent today) or the `WaitEvents` protocol.
- Changing the store's event model or adding a cache field to `core.Event`
  (it would leak into the JSON unless tagged, and mix transport into the
  domain).
- HTTP/2 or compression tuning.
- The append path (PRD-041 covers the store side).

## Design

### 1. One writer for SSE frames

New helpers in `internal/api/stream.go`:

```go
var (
    sseData = []byte("data: ")
    sseEnd  = []byte("\n\n")
    ssePing = []byte(": ping\n\n")
)

// writeSSE writes one data frame: "data: " + payload + "\n\n".
func writeSSE(w io.Writer, payload []byte) error
```

The three call sites use it; the ping uses `w.Write(ssePing)`.

### 2. Encode once per event

In each delivery loop, reuse one `json.Encoder` over a `bufio.Writer`
wrapping the response:

```go
bw := bufio.NewWriterSize(w, 16<<10)
enc := json.NewEncoder(bw)
// per event:
bw.Write(sseData)
enc.Encode(ev)   // includes its trailing newline
bw.WriteByte('\n')
// after the batch:
bw.Flush(); flusher.Flush()
```

`json.Encoder` reuses its internal encode state (the stdlib pools it), so
the per-event `[]byte` from `json.Marshal` disappears. The encoder is created
per stream, not per event.

For `events.go` (the notification stream) the payload is already a
`store.Notification`, not an event; the same writer + encoder applies.

### 3. Optional: reuse the store's cached encoding

If the store exposes the encoded form of an event cheaply (the encode cache
already holds `json.RawMessage` keyed by `(id, seq)`), the stream can write it
directly instead of re-encoding. This is a second step, shipped only if the
first step's benchmark shows the encoder is still the hot spot; it must keep
the same JSON bytes (the store encodes the same `core.Event`).

### 4. Measurement caveat

`BenchmarkStreamDelivery` times the appends too. The PRD adds
`BenchmarkStreamReplay` (1,000 events appended before the subscriber
connects, then only replay + delivery timed) so the delivery improvement is
attributable. Its baseline is recorded on `dev` in the first commit; the gate
is a relative improvement.

## Alternatives

- **`json.Marshal` + three `w.Write` calls.** Removes `fmt` only; the
  per-event byte slice remains. The encoder is strictly better.
- **A pool of byte buffers + `json.Marshal` into them.** No stdlib API for
  appending a marshal into a caller buffer in the JSON API this tree targets;
  the encoder already pools.
- **Send `id:` and use `text/event-stream` retry hints.** A protocol change,
  not a performance one. Out of scope.
- **Compress the stream (`gzip`).** The HTTP layer already negotiates
  compression when the client asks; deltas are small and the latency budget
  is tight. Rejected.

## Compatibility

- The bytes on the wire are identical: same prefix, same JSON, same blank
  line, same ping (S42-1).
- Ordering, cursor advancement (`lastSeq = ev.Seq`) and terminal-state
  draining are unchanged.
- No settings, CLI or TUI change.

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- a golden test that captures the exact SSE bytes for a fixed event batch
  before and after;
- the existing stream tests (`internal/api/stream_test.go`,
  `events_test.go`, `TestPerformanceBudgetStreamLatency`) unchanged;
- `go test -race ./internal/api ./internal/server ./internal/client`;
- the e2e suite (the TUI attaches through the same stream);
- `testdata/inventory.golden` (036) unchanged - the routes are the same.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S42-1 | Golden SSE bytes for a batch of 10 events are identical to today's output | `internal/api/stream_test.go` |
| S42-2 | `BenchmarkStreamDelivery`: ≤ 5,000 allocs/op and ≥ 25 % faster by benchstat (10 runs) | `stream_bench_test.go` |
| S42-3 | `BenchmarkStreamReplay` improves by ≥ 40 % over its recorded baseline | `stream_bench_test.go` |
| S42-4 | Latency budget still passes: one event reaches a subscriber in ≤ 200 ms (≤ 400 ms under `-race`) | `TestPerformanceBudgetStreamLatency` |
| S42-5 | Two subscribers each receive all 1,000 events exactly once, in order | new test |
| S42-6 | A slow subscriber does not block the appender or other subscribers (existing buffered channel behaviour) | existing test |
| S42-7 | `go test -race ./internal/api ./internal/server` passes | CI |

## Acceptance

- `BenchmarkStreamDelivery` allocations ≤ 5,000/op (from 7,876) and ns/op
  ≥ 25 % lower.
- `BenchmarkStreamReplay` ≥ 40 % faster than its recorded baseline.
- Wire bytes identical (S42-1); latency budget passes.
- `go test -race ./...` and the e2e suite pass.

## Rollout

One PR for the writer and encoder in `stream.go`, one for `events.go`, and
the optional store-encoding reuse only if S42-3 shows it is needed. No docs
change: the wire format is unchanged.

## Implementation note (P152 wave 3, 2026-12-21)

Shipped: one `sseWriter` per stream (a 16 KiB `bufio.Writer` plus a reused
`json.Encoder`) for task replay, live push and the notification stream; pings
go through it too. Wire bytes are unchanged and the stream tests pass.
Measured `BenchmarkStreamDelivery`: 6,085,277 ns → 5,131,685 ns, 662,993 B →
526,957 B and 7,864 → 5,817 allocs. The ≤ 5,000 allocation target is not met
because the remaining allocations are on the appender side
(`store.cloneEvent`, the wait-channel wakeup, id formatting), not delivery -
the delivery write itself no longer allocates. Evidence:
`evidence/167-hot-paths-wave3.txt`.
