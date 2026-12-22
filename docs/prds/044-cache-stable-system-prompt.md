# PRD-044: Cache-stable system prompt

Status: proposed · Wave: 1 · Depends on: — · Enables: —

## Problem

The Anthropic request puts a prompt-cache breakpoint on the system prompt and
on the last tool, and moves a message breakpoint forward each turn
(`internal/model/anthropic.go:208-233`, `:293-315`). The comment says why:
"the system prompt and the tool block are stable for a conversation". On
Anthropic the cache prefix order is tools → system → messages, so any byte
that changes in the system prompt invalidates the cached system prompt *and
every cached message after it*: the next request is written to the cache in
full (cache-write tokens cost 1.25× input, and the first token waits for the
whole prefill).

The system prompt is rebuilt every turn (`internal/runtime/loop.go:340`,
`systemPrompt` at `:728`) from `promptParams` (`loop.go:645-670`), and
several of its sections change *during* a conversation:

1. **Task list.** `## Task list` renders every todo with its status
   (`internal/runtime/prompt.go:150-166`). Each `todo_write` — typically
   several per task — changes the prompt.
2. **Remaining budget.** `Remaining: %s tokens, %s spend, %s wall time`
   (`prompt.go:293-309`). With any limit set (`--max-budget-usd`,
   `--max-turns` does not, `max_runtime`, config limits) it changes every
   turn: tokens and spend fall, wall time ticks.
3. **Permission mode.** `permissionLine` (`prompt.go:179-197`) changes on
   every shift+tab, `/permissions` or plan-mode exit.
4. **Auto-memory and instructions.** `autoMemoryPrompt` is appended
   (`loop.go:732`) and changes when the `auto_memory` tool writes.
5. **Date.** `Today's date` (`prompt.go:93-95`) changes at midnight
   (rare; listed for completeness).

The default budgets are unlimited (`internal/core/types.go:209-225`), so (2)
only bites budgeted runs, but (1) and (3) hit ordinary interactive use, and
(1) hits nearly every multi-step task. OpenAI-style providers route by
`prompt_cache_key` (`internal/model/cache.go`) and also match on the prefix,
so the same churn defeats their caches.

There is no test asserting the system prompt is byte-stable across turns,
and no metric showing the cache-read share, so the regression is invisible.

## Goal

Within one conversation, the system prompt and tool block are byte-identical
from turn to turn unless the agent's configuration changes (model, tools,
workspace, instructions files). Volatile state reaches the model through the
newest message instead, after the last cache breakpoint.

## Non-goals

- Changing what the model is told. The same facts (todos, remaining budget,
  mode, memory) are still given every turn, in the same words.
- New prompt text, reminders or workflow (minimal harness).
- Changing breakpoint placement or TTL settings (`promptCache`).

## Design

1. **Split `promptParams` into stable and volatile parts.** Stable: identity,
   workspace, platform, model, session, tool docs, working-memory paragraph,
   finishing paragraph, approval policy, hard limits (which do not change).
   Volatile: todos, `Remaining:` line, permission line, auto-memory body,
   date.
2. **Render volatile state as a turn context block.** `turnContext(cfg, st,
   now)` renders the volatile sections, with the same headings and text as
   today, inside one `<system-reminder>` block — the wrapper the runtime
   already uses for plan mode (`internal/runtime/tools_plan.go:93`,
   `loop.go:256`).
3. **Attach it to the request, not the transcript.** In the loop, after
   `tr.ModelMessages()` (`loop.go:352`), append the block as a trailing text
   part of the newest user or tool-result message *of the request only*. The
   transcript (working memory, `AGENTS.md` ground rule) is not modified, so
   saved transcripts, compaction input and `GET …/transcript` are unchanged.
   The Anthropic message breakpoint stays on the newest message, so the block
   is part of the uncached tail and everything before it is read from cache.
4. **Skip unchanged blocks? No.** The block is re-sent every turn (it is
   small, ~50–300 tokens) so the model always has the current state, exactly
   as today.
5. **Instructions files** (`st.instructions`, `AGENTS.md`/`CLAUDE.md`
   content) stay in the system prompt: they change only when the files
   change, which is a configuration change.
6. **Observe it.** `model.Usage` already has `CacheRead` and `CacheWrite`
   (`internal/model/model.go:45-52`) and the meter sums `CacheRead`
   (`internal/runtime/meter.go:43`). Sum `CacheWrite` too, add both to the
   `context.usage` event (`loop.go:417-421`), and show the session's
   cache-read share (`cache_read / (input + cache_read + cache_write)`) in
   `/usage`/`/cost` (`internal/tui/commands.go:40`).
7. **Guard it.** A runtime test builds the system prompt for turns 1..N of a
   scripted run that calls `todo_write`, switches mode and spends budget, and
   asserts every system prompt is byte-identical.

## Alternatives

- **Second system block after a breakpoint.** Anthropic allows several system
  blocks; a volatile block after the breakpoint would still invalidate every
  *message* cached after it, since messages follow system in the prefix.
  Rejected: it fixes the system cache but not the conversation cache.
- **Drop the volatile sections.** Changes what the model knows; the todo list
  in the prompt is how todos survive compaction (`prompt.go:151`). Rejected.
- **Put todos only in the `todo_write` result.** Older results scroll out and
  are compacted away; the per-turn block keeps today's guarantee.

## Compatibility

Providers that ignore caching see the same total text, in a different
position. The transcript format, API and events are unchanged except for the
additive `context.usage` fields. Plan-mode's existing reminder keeps working (it is
prepended to the user prompt; the turn context is appended to the newest
message).

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S44-1 | Scripted 20-turn run with 5 `todo_write` calls, a mode switch and a $5 budget: the system prompt is byte-identical on every turn | `internal/runtime/prompt_cache_test.go` |
| S44-2 | The request's newest message ends with the turn-context block containing the current todos, mode and remaining budget; the saved transcript contains no such block | same |
| S44-3 | Anthropic request body: `cache_control` on the system block, the last tool and the newest message; the turn context is inside the newest message | `internal/model/anthropic_test.go` |
| S44-4 | `context.usage` carries cumulative `cache_read_tokens`/`cache_write_tokens` from a recorded Anthropic stream | `internal/runtime/loop_test.go` |
| S44-5 | Compaction input and `GET /v1/sessions/{id}/transcript` are unchanged by the feature (golden) | `internal/runtime/compact_test.go` |
| S44-6 | `/usage` shows the cache-read share | `internal/tui/commands_test.go` |

## Acceptance

- On a live 20-turn session against Anthropic with todos and one mode switch,
  cache-read tokens are ≥ 90 % of input tokens after turn 2 (today: measure
  and record the baseline in `evidence/`).
- Time to first token on turns after a `todo_write` drops by the prefill time
  of the conversation (record p50 before/after over the same script).
- `make gate` (model gate) passes; the prompt golden tests are updated only
  by the moved sections.

## Rollout

One PR in `internal/runtime` + `internal/model` + `/usage`. Document in
`docs/prompts.md` (where the volatile sections now appear) and
`docs/OPERATIONS.md` (cache share metric).

## Implementation notes (wave 1)

- Implemented as designed with three deliberate differences, found while
  building it:
  1. **Blocks are repeated, not re-sent.** Attaching the block to the newest
     message only would change that message on the next request (it would
     lose its block), breaking the prefix at the previous breakpoint. A block
     is therefore sent only when its text changed, and every earlier block is
     repeated on the message that carried it, recorded in
     `turn-context.json` beside the transcript (keyed by entry index, role and
     timestamp; a rewritten or compacted transcript drops stale keys). Each
     request's prefix is byte-identical to the previous request's
     (`TestSystemPromptStableAcrossTurns`, across runs
     `TestTurnContextSurvivesRuns`).
  2. **A wire-only field.** The block travels in `model.Message.Reminder`,
     not in `Content`, so tool results stay exact JSON
     (`TestToolResultStaysValidJSON`); Anthropic sends it as a text block
     after the `tool_result`, string APIs after the content
     (`TestAnthropicReminderBlock`, `TestOpenAIAndCodexReminder`).
  3. **Date and auto-memory stay in the system prompt.** The date changes at
     most daily and the learned notes are large and change rarely; moving
     them to the uncached tail would cost more than the rare cache miss.
- Cache accounting: `context.usage` carries `input_tokens`,
  `cache_read_tokens`, `cache_write_tokens`; `/usage` shows the share read
  from cache (`TestPromptCacheText`).
- Open: the live 20-turn measurement against Anthropic (no key on the build
  machine); the byte-identity test is the gate that guards it.
