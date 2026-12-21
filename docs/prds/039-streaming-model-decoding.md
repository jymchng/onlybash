# PRD-039: Streaming model decoding without per-line copies

Status: proposed · Wave: 3 · Depends on: 007 (benchmarks) · Enables: 038 (profile input)

Measured with `go test -run '^$' -bench BenchmarkAnthropicStreamParse -benchmem ./internal/model`
on the v0.8.133 dev tree (Go 1.27.4, linux/amd64).

## Problem

Every provider stream is decoded by copying each SSE line several times and
re-allocating the event struct for every chunk.

1. **Per-line copies.** `readAnthropicStream` uses `bufio.Scanner`
   (`internal/model/anthropic_stream.go:70-71`): `sc.Text()` copies the line
   into a string, `strings.TrimPrefix` + `strings.TrimSpace` slice it, and
   `[]byte(...)` copies it again before `json.Unmarshal` (`:80`). The same
   pattern is in `readOpenAIStream` (`openai_stream.go:71-77`) and
   `readCodexStream` (`codex.go:212-232`).
2. **A fresh event struct per line.** `var ev anthropicStreamEvent` inside
   the loop (`:79`) allocates its strings, slices and nested structs for
   every event, then throws them away.
3. **Quadratic text accumulation.** Text deltas are appended with
   `blocks[ev.Index].Text += ev.Delta.Text` (`:102`): each delta re-copies the
   whole answer so far. A 4 KB answer in 96-byte deltas copies ~85 KB; a
   tool-call argument stream uses a `strings.Builder` already (`:105`), so
   the text path is the inconsistent one.
4. **The benchmark is expensive.** `BenchmarkAnthropicStreamParse`
   (500 text deltas): **10.1–21.2 ms/op, 3.2–4.8 MB/s, 1,253,960–1,254,897 B/op,
   2,472–2,478 allocs/op** across runs. That is ~5 allocations per event and
   ~2.5 KB per event.

## Goal

Decode all provider streams from the reader's bytes with a reused event
value and builder-based accumulation, cutting the allocation count by at
least half and doubling throughput, with byte-identical parsed output and
identical error/retry behaviour.

## Non-goals

- Changing the provider wire formats, request code, retry policy or the
  `StreamHandler` interface.
- Replacing `encoding/json` with a hand-written parser.
- Changing the 16 MB maximum line size (`sc.Buffer(make([]byte, 0, 64<<10), 16<<20)`,
  `anthropic_stream.go:71`).
- Touching the HTTP transport or `internal/server`.

## Design

### 1. A shared SSE line reader

New `internal/model/sse.go`:

```go
// sseReader reads SSE lines from r without copying each line into a string.
// It yields the bytes after "data:" for data lines, reusing its buffer.
type sseReader struct { br *bufio.Reader; buf []byte }
func newSSEReader(r io.Reader) *sseReader
// next returns the payload of the next data line (trimmed), or nil for a
// line to skip, or io.EOF. A line longer than maxLine fails with
// bufio.ErrTooLong wrapped exactly as today.
func (s *sseReader) next(maxLine int) ([]byte, error)
```

It uses `bufio.Reader.ReadSlice('\n')`, accumulates fragments for long lines
(keeping the 16 MB cap), strips `\r\n`, and reproduces today's semantics:
non-`data:` lines are skipped, the payload is trimmed, an empty payload is
skipped.

### 2. Decode from the returned slice

`json.Unmarshal(data, &ev)` where `data` is a subslice of the reader's
buffer: no `[]byte(string)` copy. The event value is declared once outside
the loop and reset per event (`ev = anthropicStreamEvent{}`) so no field
carries over from the previous chunk; `Unmarshal` can still reuse the
backing arrays of slices it decodes into. The certain wins are the removed
line copy, the removed `[]byte` copy and §3's builder; the benchmark
(S39-2), not this paragraph, is what decides how far they go.

### 3. Builder-based accumulation

Per content block, keep a `strings.Builder` for text next to the existing
`inputs []strings.Builder` (`anthropic_stream.go:69`); at the end, a block
whose text builder is non-empty gets `blocks[i].Text = text[i].String()`
(blocks that never streamed text keep what `content_block_start` set). The OpenAI reader already
uses a builder for text (`openai_stream.go:52`, `:93`); it only needs the line
reader and reused chunk. Codex gets the same treatment.

### 4. Apply to all three readers

Anthropic first (the benchmark), then OpenAI and Codex, each in its own
commit with the differential test below.

## Alternatives

- **`json.Decoder` over the body with `Token`-level parsing.** More code, and
  it still allocates strings for every token; the line-based protocol is
  already the right boundary.
- **`bufio.Scanner` with `sc.Bytes()`.** Avoids one copy but `Scan` still
  advances over the token and `Bytes` aliases the scanner buffer; it is
  valid until the next `Scan`, which is exactly the lifetime needed. This is
  the smallest change (drop `.Text()`), but it leaves the `[]byte(...)`
  conversion and the per-event struct. The reader in §1 subsumes it and
  handles long lines explicitly.
- **`json.Unmarshal` into a `map[string]any` once and reuse.** Reflection over
  maps is slower than typed structs. Rejected.
- **A faster JSON library.** New dependency, marginal gain over removing
  copies. Rejected.

## Compatibility

- Parsed responses, text deltas, tool-call assembly, usage accounting,
  stop reasons, transient/rate-limit error wrapping and the idle timeout are
  unchanged; the differential test in S39-1 is the proof.
- A line over 16 MB still fails as `ErrTransient` with the underlying error
  wrapped, as `sc.Err()` does today (`anthropic_stream.go:148`,
  `openai_stream.go:118`, `codex.go:266`).
- No API, CLI or settings change.

## Preservation

Every feature, provider, tool, command, platform and API behaviour is kept.
This PRD proves it by:

- a differential test that feeds the same stream corpus to the current and
  new decoders and requires identical `(response, emitted deltas, error)`;
- the existing provider tests (`streaming_test.go`, `stream_retry_test.go`,
  `openai_stream_cache_test.go`, `codex_test.go`) unchanged;
- `go test -race ./internal/model ./internal/runtime ./internal/server`;
- the e2e suite with the fake provider;
- `testdata/inventory.golden` (036) unchanged - all providers remain.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S39-1 | Differential parity: for each fixture (Anthropic text, tool use, error, retry-after-text; OpenAI content, tool calls, usage, `[DONE]`, malformed line; Codex text and error) the legacy and new decoders return identical responses, delta sequences and errors | `internal/model/stream_parity_test.go` |
| S39-2 | `BenchmarkAnthropicStreamParse`: ≤ 1,200 allocs/op and ≥ 6.4 MB/s (2× the 3.2 MB/s median), benchstat 95 % | `internal/model/stream_bench_test.go` |
| S39-3 | A 16 MB+1 line returns `ErrTransient`; a 16 MB line is accepted | `internal/model/stream_test.go` |
| S39-4 | A stalled body still closes after the idle timeout | existing retry tests |
| S39-5 | 5,000 text deltas accumulate linearly (time < 2× the 2,500-delta case), not quadratically | new benchmark |
| S39-6 | `go test -race ./internal/model ./internal/runtime ./internal/server` passes | CI |

## Acceptance

- `BenchmarkAnthropicStreamParse` allocs/op ≤ 1,200 (from 2,472–2,478) and
  throughput ≥ 2× the recorded median, with benchstat at 95 % confidence over
  10 runs.
- Bytes/op at least halved (from ~1.25 MB).
- S39-1 passes for every fixture; no fixture changes its expected output.
- `go test -race ./...` and the e2e suite pass.

## Rollout

One commit per reader: shared `sseReader` + Anthropic, then OpenAI, then
Codex. Each commit carries its parity fixtures. `docs/` needs no change:
this is an internal decoding detail with no user-visible behaviour.

## Implementation note (P152 wave 3, 2026-12-21)

Shipped for all three readers: `internal/model/sse.go` (a shared `bufio.Reader`
line reader that returns the trimmed `data:` payload in its own buffer),
reused event values and builder-based text in Anthropic (OpenAI already used a
builder for text; Codex got a named event type). Measured on this machine:
`BenchmarkAnthropicStreamParse` 5,326,688 ns → 1,852,728 ns (9.05 → 26.03
MB/s), 1,252,605 B → 82,585 B and 2,448 → 432 allocs. The 16 MB line limit is
covered by `TestSSEReaderLineLimit`. Evidence:
`evidence/167-hot-paths-wave3.txt`.
