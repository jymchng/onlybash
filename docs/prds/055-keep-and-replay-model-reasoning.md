# PRD-055: Keep the model's reasoning and send it back

Status: proposed · Wave: 1 · Depends on: — · Enables: 057

Research: [DeepSeek harness study](../../research/deepseek-harness/README.md)
(sections 3.1 and 5.1). Finding F1 of [PRD-054](054-other-harnesses-study.md).

## Problem

OnlyBash throws away what a model thought before it answered.

1. **OpenAI format.** The response struct has no reasoning field
   (`internal/model/openai.go:94-103`), the stream delta reads only content
   and tool calls (`openai_stream.go`), and `buildRequest` therefore has
   nothing to send back (`openai.go:309-329`).
2. **Anthropic format.** `fromAnthropicResponse` keeps `text` and `tool_use`
   parts only (`internal/model/anthropic.go:307-325`); the stream reader
   ignores thinking deltas (`anthropic_stream.go:107-113`).
3. **Nowhere to put it.** `model.Message` (`model.go:19-34`) and
   `TranscriptEntry` (`internal/runtime/transcript.go:20`) have no field.

DeepSeek documents that thinking is on by default and that a request with
`tools` must return the `reasoning_content` of all earlier assistant turns,
or the API answers 400. Every OnlyBash request carries tools, so by that
documentation a session with default settings fails on the request after the
first reply. **This has not been observed**: no live call was made. A local
probe did confirm that the text is missing from the second request.

Anthropic documents that thinking blocks go back unchanged with tool results.
Dropping all of them loses the reasoning without an error; dropping or editing
some of them is a 400.

A related defect: `OpenAIEffort` turns `max` into `high` (`model.go:83`), so
`/effort max` cannot reach a provider that has a `max` level.

## Goal

A provider that needs its reasoning back gets it, byte for byte, across tool
calls, turns, daemon restarts and resumed sessions. Other providers see
exactly the requests they see today.

## Non-goals

- Showing reasoning in the TUI or in events (see Later).
- Turning thinking on, choosing a budget for it, or judging it.
- Reasoning items of the ChatGPT backend (`codex.go`).
- Giving subagents the parent's reasoning: they never inherit its transcript.

## Design

1. **One optional field.** `model.Message` and `TranscriptEntry` gain:

   ```go
   type Reasoning struct {
       Text     string          `json:"text,omitempty"`   // reasoning_content
       Native   json.RawMessage `json:"native,omitempty"` // Anthropic content array
       Provider string          `json:"provider"`
       Model    string          `json:"model"`
   }
   ```

   The field is a pointer. Nil means "none was kept"; non-nil with empty text
   means "the model returned none". `ModelMessages` and `cloneEntry` copy the
   pointer; the value is immutable.
2. **A provider setting, not a model table.**

   ```json
   "reasoning": { "replay": "reasoning_content",
                  "efforts": ["low", "high", "max"],
                  "off": { "thinking": { "type": "disabled" } } }
   ```

   - `replay`: `none` (default), `reasoning_content` (OpenAI format) or
     `thinking` (Anthropic format). With `none`, nothing is decoded or stored.
   - `efforts`: levels sent unchanged. A level not listed goes through
     `OpenAIEffort` as today.
   - `off`: fields merged into the body to turn thinking off for one request.

   The built-in `deepseek` provider (`internal/config/defaults/providers.json:39`)
   gets the block above. It names no model and no price. `Settings.merge`
   merges it field by field; `check.go` rejects unknown values and a replay
   style that does not fit the provider's `api`.
3. **`reasoning_content`.** Decode it from whole replies and from stream
   deltas, clearing it when a stream restarts. Send it on every
   assistant message, tool call or not. It is plain text, so it is replayed to
   any model of the same provider: `/model` between two DeepSeek models keeps
   working.
4. **`thinking`.** When a reply holds a `thinking` or `redacted_thinking`
   block, store the reply's content array as `Native`. The stream reader
   rebuilds it from `thinking_delta` and `signature_delta`, in block order.
   On replay the array is sent as it is, only when provider *and* model match
   and the text and calls it decodes to still equal the entry's (the model may
   have edited `transcript.json`). Otherwise the entry is sent as today,
   without any thinking block: whole or nothing, never a part.
   `markMessageBreakpoints` (`anthropic.go`) must not put `cache_control` on a
   thinking block; it takes the message's last other block.
5. **History without reasoning.** Old transcripts, replies from another
   provider and entries rewritten through the `transcript` tool have none.
   How DeepSeek treats them is unverified, so the client does not guess: when
   replay is `reasoning_content`, the request has tools and any assistant
   message lacks reasoning, it merges `off`, omits `reasoning_effort` and
   sends no reasoning. `Response.ReasoningOff` tells the loop, which emits
   `model.reasoning_off {turn, missing}` once per run; the TUI prints one dim
   line. Replies made this way carry no reasoning either, so it lasts until
   those entries leave the conversation (compaction or `/clear`). An
   empty `off` sends the request without the reasoning instead.
   `ONLYBASH_EXTRA_BODY` (`provider.go:405`) is still applied last.
6. **Accounting.** `encodeMessageBytes` (`transcript.go:375`) adds reasoning
   bytes, so `/context` and `Prune` stay right. For `Native` it counts the
   thinking blocks only, since the rest repeats the entry. Reasoning is not
   part of `renderForSummary`, which compaction and goal checks read.
7. **Auxiliary calls** (compaction, web answers, goal checks) send no tools
   and no structured history today, so nothing changes for them. PRD-057 gives
   compaction the replayed reasoning.

## Alternatives

- **Turn thinking off for DeepSeek.** One line of JSON, but it gives up the
  model's main strength. Kept as the fallback in point 5.
- **Replay always, to everyone.** Strict servers may reject the unknown field.
- **Send an empty `reasoning_content` for old entries.** Might work;
  undocumented. Try it in the live check and simplify point 5 if it does.
- **Store reasoning beside the transcript, as turn notes are.** Two files to
  keep in step for data that belongs to one entry.
- **Flat text plus signature for Anthropic.** Loses block order when thinking
  sits between other blocks.

## Compatibility

- Transcript version stays 1: the field is optional, and an older binary
  ignores it (and drops it when it rewrites the file).
- Every provider except `deepseek` has byte-identical requests until someone
  sets `reasoning`. The built-in `anthropic` provider stays at `none` in this
  PRD, because replay could not be checked against the live API; turning it on
  by default is a one-line follow-up after that check.
- On DeepSeek, `/effort max` now means max and costs accordingly. Replayed
  reasoning adds input tokens, nearly all of them cache hits.

## Security

Reasoning can quote file contents and secrets the model read. It is stored in
`transcript.json` with the same mode and lifetime as the tool results it came
from. It is not logged, not put in events and not sent to another provider.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S55-1 | A test server that answers 400 when a request with tools lacks earlier reasoning: a run with two tool calls and a final answer passes, streamed and whole | `internal/model/reasoning_test.go`, `internal/runtime/reasoning_test.go` |
| S55-2 | Unicode, escapes and 200 KB of reasoning come back byte-identical | `internal/model/reasoning_test.go` |
| S55-3 | A stream that restarts keeps only the second attempt's reasoning | same |
| S55-4 | Anthropic: thinking, redacted thinking, text and two calls replay in order with signatures intact; `cache_control` never lands on a thinking block | same |
| S55-5 | Anthropic: an edited entry, or another model, sends no thinking block at all | same |
| S55-6 | DeepSeek style: one entry without reasoning merges `off`, drops the effort and emits one event per run | both |
| S55-7 | Provider without the setting: request bytes equal a golden file made before this change; nothing is stored | `internal/model/reasoning_test.go` |
| S55-8 | Save, reload and continue; `encodeMessageBytes` matches a recount after append, replace and prune | `internal/runtime/transcript_size_test.go` |
| S55-9 | `max` passes only where `efforts` lists it; settings merge and `check` errors | `internal/model/reasoning_test.go`, `internal/config/config_test.go` |

## Acceptance

- S55-1 fails on today's code and passes afterwards.
- Golden requests for the other built-in providers are unchanged.
- Before release, one person with a DeepSeek key runs a prompt that needs
  three tool calls, then resumes a session made by an older version, and
  records both results in the PR. If no key is available, the PR says so.

## Rollout

One PR in `internal/model`, `internal/runtime` and `internal/config`. Document
the setting in `docs/configuration.md` (provider fields) and the event in
`docs/api.md`.

**Later:** a `model.reasoning` stream for clients that want to show it; replay
on by default for `anthropic`; encrypted reasoning items for the ChatGPT
backend; gateways that use other field names.

## Implementation notes

Shipped as designed, in `internal/model/reasoning.go` and its callers.

**The live check is still owed.** No DeepSeek (or Anthropic) key was
available, so nothing here was run against a real provider: not the 400 the
Problem section quotes, not that `thinking: {"type":"disabled"}` is accepted
with old history, not the effort levels, and not the replay of thinking
blocks. All tests use local servers that behave as the documentation says.
Before release someone with a key must do the two runs under Acceptance.

Details the design left open, and deviations:

- `Response.ReasoningOff` is the number of assistant messages without
  reasoning rather than a boolean, because the event reports it.
- With an empty `off`, thinking is not turned off, so the effort is still
  sent, a returned reasoning is still kept and no event is emitted.
- `Reasoning.Model` is the model that was requested, not the (often dated)
  name in the reply, so that it can be compared with the next request.
- A thinking reply is not kept at all when its array could not be sent back
  whole: a thinking block without its signature (a reply cut off by the
  output cap), an empty text block (the API refuses those in requests), or a
  stream delta of an unknown type.
- `Native` is stored as `encoding/json` writes it (compact, `<`, `>` and `&`
  escaped). Every value is unchanged and the request is byte-identical after
  a reload; the bytes are not those of the provider's own encoding.
- The `transcript` tool's `replace` drops any reasoning it is given. A
  signature cannot be checked locally, so thinking text edited directly in
  `transcript.json` is not detected and the API would refuse it.
- `Prune` drops the reasoning of the last remaining entry before it cuts that
  entry's content.
- `GET /v1/sessions/{id}/transcript` returns the stored file and therefore
  the reasoning. The `transcript` tool's `view` and subagent output do not
  show it.
- `reasoning_content` that is not a string is ignored, so a server using the
  name for something else keeps working.

The golden file `internal/model/testdata/requests.golden` was written by the
code before this change (first commit of the branch) and covers all built-in
OpenAI- and Anthropic-format providers except `deepseek`. The ChatGPT backend
(`codex.go`) is untouched.
