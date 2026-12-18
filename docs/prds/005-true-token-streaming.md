# PRD-005: True token streaming through providers

Status: implemented · Depends on: 002 (optional), 004 (beneficial)

Implementation note: the hook is `CompleteStream(ctx, req, model.StreamHandler{Text, Restart})`
instead of a bare `onText`, so a provider that sends a broken stream again
(P99) can withdraw text it already streamed (`model.restart` event) rather
than refusing to retry.

## Problem

The TUI cannot show model text as it is generated. Providers expose only
`Complete(ctx, req) (*Response, error)` (`internal/model/model.go:97-102`).
Anthropic and Codex parse SSE internally and fold the whole answer before
returning (`anthropic.go:155-160`, `anthropic_stream.go:63-155`,
`codex.go:145,173`); OpenAI reads the full body (`openai.go:169-187`). The
runtime then emits `model.delta` events in 96-byte chunks *after* completion
(`loop.go:698-711`), and only then does the TUI start showing the answer. The
working line even notes tokens arrive per model call (`app.go:2479-2483`).
Long answers feel stalled, and every chunk becomes a stored event.

## Goal

Text appears in the TUI as the provider produces it (first token < 1 s of
generation), with no change to the SSE event types or their payload shape
(`model.delta` with `{"text","turn"}` still works for clients).

## Design

1. **Optional streaming hook on the provider.**
   Keep `Complete` for compatibility and add a capability interface:

   ```go
   // StreamingProvider is implemented by providers that can emit text
   // deltas as they arrive. Complete remains the fallback.
   type StreamingProvider interface {
       CompleteStream(ctx context.Context, req Request, onText func(delta string)) (*Response, error)
   }
   ```

   `onText` is called synchronously from the response parser with UTF-8
   text chunks for assistant text (not tool-call JSON). It must not block;
   errors from the callback are ignored. Providers:
   - `Anthropic`: pass `onText` into `readAnthropicStream`; call it on each
     `text_delta`. Accumulate internally as today so `Response` is identical.
   - `Codex`: same in `parseCodexStream` for `response.output_text.delta`.
     (`codex.go:209-218`.)
   - `OpenAI` chat completions: set `"stream": true` with
     `stream_options.include_usage` when supported; parse `data: {...}`
     chunks, emit `choices[].delta.content`, accumulate `tool_calls` and
     usage. If the gateway returns non-SSE JSON (many OpenAI-compatible
     gateways do), fall back transparently to the current whole-body path.
     Cap retries as today; do not retry after deltas were emitted unless
     no text was emitted yet.
   - `Fake`: emits the scripted text in configurable chunks for tests.

2. **Runtime wiring.**
   - `completeCapped` / `Config` accepts an `OnText func(string)` callback.
     The runtime sets it to emit `model.delta` events immediately (and
     updates `st.meter`/answer accumulation at end as today). Do not emit
     trailing chunk duplication on completion: if deltas were already
     emitted, skip `emitDeltas` after the call returns (keep `emitDeltas`
     for non-streaming providers as the after-the-fact fallback).
   - Event volume: coalesce deltas by time/size at the event sink as well
     (e.g. flush at most every 30 ms or when ≥ 96 bytes accumulate) so
     stored event count drops sharply while the TUI still streams smoothly.
     Chunk boundaries remain UTF-8 safe.
   - Context/retry: if the stream errors before any text, normal retry and
     fallback-model logic applies; if text was emitted then the call fails,
     the run fails as today (TUI already shows partial text via `m.answer`;
     `flushAnswer` on failure should keep or discard per existing tests).
   - Summaries/compaction (`compact.go`) can stream too but don't need to
     surface to the user; keep using `CompleteStream` with nil callback.

3. **TUI.**
   - `handleEvent` for `model.delta` already appends to `m.answer`; with
     PRD-001's tail block, only the tail re-renders. Throttle TUI redraws for
     deltas to ~30–60 fps (Bubble Tea's renderer already caps at 60 fps;
     batching deltas in the stream command so multiple events per frame are
     handled once is enough).
   - `print_json.go` already turns `model.delta` into stream_event deltas;
     with real streaming the user sees line-by-line output earlier.

4. **Compatibility with existing tests.**
   - `internal/model/*_test.go` stubs that return non-streaming JSON must
     continue to work (OpenAI fallback; Anthropic test servers may need the
     SSE stub extended — update tests with a streaming fixture).
   - Runtime tests asserting `model.delta` event count/sequence:
     `loop_test.go:276` only checks presence after completion; keep at least
     one delta event and final concatenation equal to `text`.

## Acceptance

- Model tests (httptest, no network): Anthropic SSE fixture with three
  `text_delta`s calls `onText` three times with the exact texts and returns
  the same `Response` as before; OpenAI SSE fixture emits content deltas and
  assembles `tool_calls` correctly; non-SSE OpenAI response still works;
  Codex stream emits deltas.
- Runtime test with a streaming fake: events `model.delta` are emitted
  *before* the provider's `CompleteStream` returns (observable via channel
  in test); concatenated delta text equals the final answer.
- Live latency in TUI: first `●` text visible while the model is still
  generating (manual tmux evidence in `evidence/`).
- `go test -race ./internal/model/... ./internal/runtime/... ./internal/tui/...`
  targeted pass; no wire-format change so `docs/api.md` unchanged except a
  note that `model.delta` is emitted as tokens arrive.
