# PRD-057: Compaction that reuses the cached prefix

Status: implemented · Wave: 3 · Depends on: 055, 056 · Enables: —

Research: [DeepSeek harness study](../../research/deepseek-harness/README.md)
(sections 3.2 and 5.2). Finding F3 of [PRD-054](054-other-harnesses-study.md).

## Problem

Automatic compaction runs when the conversation is largest, and sends it in
the most expensive way.

1. `Compact` builds a new request: another system prompt, no tools, and the
   conversation rendered as text in one user message
   (`internal/runtime/compact.go:91`). It shares no prefix with the previous
   request, so the provider's cache is useless.
2. The default threshold is 400,000 tokens (`internal/config/compact.go:13`).
   Input cost of summarising that much, at DeepSeek's off-peak list prices of
   2026-12-22 and assuming every token hits or misses:

   | Model | no cache hit | full hit |
   | --- | --- | --- |
   | `deepseek-v4-pro` | $0.264 | $0.0088 |
   | `deepseek-flash` | $0.060 | $0.0012 |

   These are arithmetic, not measurements. Entries over 24,000 bytes are
   clipped today (`compact.go:71`), so the real cost can be lower.
3. Everything is replaced by one summary (`compact.go:115`). The exact text of
   the last few steps is lost, although it is what the next step needs most.
4. A failed automatic compaction is tried again on every turn
   (`loop.go:337-341`), and each attempt is paid for.

## Goal

Automatic compaction costs a cache read plus the summary. A person who wants
it can keep the most recent messages word for word.

## Non-goals

- A new trigger or threshold. `autoCompact`, `autoCompactTokens` and the
  environment variables keep their meaning.
- Changing how a too-long request is rescued: replaying it would overflow
  again.
- Changing the summary's content. The prompt text stays `compactPrompt`.

## Design

0. **Opt-in.** `"compactMethod": "warm"` (default `"text"`, today's request;
   environment `ONLYBASH_COMPACT_METHOD`) turns on points 1 and 2. It becomes a
   candidate for the default once summary quality has been compared.
1. **Send the conversation itself.** For the `auto` trigger, build the request
   the turn would have sent: same model, system prompt, `requestMessages`,
   tool schemas, effort, temperature, output cap and cache key
   (`loop.go:351-362`). Append one user message holding `compactPrompt` and a
   sentence that no tool will run. One function, `turnRequest`, builds both
   requests, so they cannot drift apart. The appended message is never stored.
   - Only the new tail and that message are uncached. Tools stay in the
     request, because removing them changes the prefix.
   - No `tool_choice` is sent: some providers reject it with thinking, and it
     can change what is cached.
   - Reasoning is replayed as PRD-055 defines; DeepSeek requires it in a
     request with tools.
   - The reply is not streamed to clients. Tool calls in it are ignored.
2. **When the old request is used.** The clipped text request stays for:
   - the `overflow` and `manual` triggers;
   - a last assistant message older than the prompt-cache lifetime (5 minutes,
     or 1 hour when `promptCacheTTL` is `1h` or `24h`), or caching turned
     off. A cold cache would bill the whole unclipped conversation;
   - a warm attempt that failed: an error other than cancellation, a reply
     with no text, or one cut off by the output limit (`max_tokens`, PRD-056).
     It falls back once. Both attempts are metered.
3. **Accept only progress.** If the new transcript is not smaller than the old
   one, compaction fails and the transcript is left alone. After a failed
   automatic compaction, the next attempt waits until the context has grown by
   10% of the threshold. Overflow is not subject to the wait.
4. **Keep recent messages (opt-in).** `"compactKeepTokens": 20000`, default 0
   (today's behaviour), environment `ONLYBASH_COMPACT_KEEP_TOKENS`.
   - Walk back from the end while the estimated size fits, then move the cut
     forward to the next `user` or `assistant` entry. A tool result is never
     kept without its call. If nothing fits, nothing is kept.
   - The transcript becomes the summary followed by the kept entries,
     unchanged, with their timestamps and reasoning.
   - The value is limited to half the threshold, so that a compaction cannot
     trigger the next one.
   - The final message says how many recent messages stay, so the summary need
     not repeat them.
   - It applies to `auto` and `manual`. `overflow` ignores it: it needs room.
5. **Turn context needs no rebasing.** `turnNotes.apply` drops a note when its
   index, time and role no longer match (`turn_context.go:80-92`), then gives
   the current state again. Kept entries move to new indexes, so old notes
   disappear. The prefix is new after a compaction anyway.
6. **Report it.** `context.compacted` gains `method` (`warm` or `text`),
   `cached_tokens`, `input_tokens`, `cost_usd` (absent without a price) and
   `kept_entries`. The TUI line stays as it is.

## Alternatives

- **A cheaper model for the summary** (Qoder study, S1). It starts with a cold
  cache, may have a smaller window, and cannot read signed reasoning. For
  DeepSeek's cached prices the same model is cheaper.
- **Trim large old tool results first** (dsh). It can avoid a summary, but
  rewrites history and has its own rules. See Later.
- **Warm compaction for `/compact`.** It runs outside a run
  (`internal/server/executor.go:742`), where the system prompt, tools and
  memory files would have to be rebuilt exactly. One wrong byte loses the
  benefit.
- **A setting to choose the method.** The fallback already covers failures.

## Compatibility

- With `compactMethod` unset nothing changes except point 3.
- Automatic compaction uses the same trigger and leaves the same kind of
  summary entry. What the summariser sees changes: the full conversation with
  the normal system prompt, rather than clipped text. Summary quality should
  be compared by hand before release.
- Providers without a prefix cache pay for unclipped entries. The request is
  no larger than the one the turn was about to send.
- Local servers with strict role alternation may refuse two user messages in a
  row; that falls back to today's request.
- Old binaries read the transcript: its format does not change.
- PRD-058's `PreCompact`, if added later, belongs in `compactRun`, before
  either method.

## Tests

All use a fake provider that records requests.

| ID | Test | Where |
| --- | --- | --- |
| S57-1 | The warm request equals the request the turn would have sent plus one user message; its encoded body starts with the previous request's messages, for OpenAI and Anthropic formats | `internal/runtime/compact_warm_test.go` |
| S57-2 | A tool call with text is ignored and the text used; a tool call alone, empty text, `max_tokens` and an error each fall back once, and both calls are metered | same |
| S57-3 | Overflow and manual compaction send today's request, byte for byte | same |
| S57-4 | An old last reply, or caching off, uses the text request (fixed clock) | same |
| S57-5 | A summary that is not smaller leaves the transcript file unchanged; the next attempt waits for growth | same |
| S57-6 | `compactKeepTokens`: no orphan results for parallel calls; oversized last group keeps nothing; limit at half the threshold; order and timestamps kept | `internal/runtime/compact_keep_test.go` |
| S57-7 | After compaction with kept entries, the next request has one current turn-context block and no stale one | same |
| S57-8 | With reasoning replay on, the warm request and the kept entries carry reasoning | same |
| S57-9 | Cancelling during the warm call does not start the fallback | `internal/runtime/compact_warm_test.go` |
| S57-10 | Event fields, with and without a price | same |

## Acceptance

- With default settings a run's requests are unchanged. With `compactMethod:
  "warm"`, the only change is the automatic compaction request itself.
- On a provider that reports cached tokens, a live automatic compaction with a
  lowered threshold shows most of its input as cached. The PR records the
  numbers, or says that no live check was made.

## Rollout

One PR in `internal/runtime` and `internal/config`, after 055 and 056. Document
`compactKeepTokens` in `docs/configuration.md` (Compaction), the variable in
`docs/env-vars.md`, and the fields in `docs/api.md`.

**Later:** `compactPruneToolResults`, which trims large old results and skips
the summary when that is enough; warm manual compaction; a non-zero default
for `compactKeepTokens` once its effect has been measured.

## Implementation notes

Shipped as designed, in `internal/runtime/compact.go` and `compact_warm.go`
(`turnRequest`, `warmRequest`, `keepFrom`, `compactRun`). Both features are off
by default. No live check against a provider was made, and summary quality was
not compared.

Differences from the design:

- **The warm reply must contain a whole `<summary>…</summary>`.** Text without
  it falls back, also when it comes with a tool call. With its tools and system
  prompt in place a model may simply go on with the task ("Let me look at…"),
  and that sentence must not replace the conversation.
- The text request is also used when the last reply of the run came from
  another model (a fallback, or a switch during the run), and when a tiny token
  budget makes the turn prune its transcript first. A model switched between
  two runs is not noticed.
- After a warm attempt that used up the budget there is no second attempt.
- A run cancelled during a compaction ends there, without the turn's request.
- When every message fits in `compactKeepTokens` there is nothing to summarise:
  "nothing to compact yet", without a model call.
- Turn-context notes are dropped explicitly after a compaction. Matching by
  index, time and role is not enough when entries share a timestamp.
- `/compact` answers 409 when the summary would not be smaller, and its result
  has `kept_entries`.
- `input_tokens`, `cached_tokens` and `cost_usd` cover both attempts when the
  warm one failed.
- The wait after a failed attempt lasts for the run; the next run may try once.

Four existing tests compacted a conversation of a few words, which point 3 now
refuses. They got a longer prompt; what they check is unchanged.
