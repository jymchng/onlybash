# PRD-056: Honest cost and tool-call hygiene

Status: implemented · Wave: 2 · Depends on: — · Enables: 057

Research: [DeepSeek harness study](../../research/deepseek-harness/README.md)
(sections 3.3, 3.4, 3.6, 5.3 and 5.5). Finding F2 of
[PRD-054](054-other-harnesses-study.md).

## Problem

**The meter misses money.** AGENTS.md says every model call must update the
resource meter. The loop has one `meter.Add` (`internal/runtime/loop.go:421`).

1. Compaction (`compact.go:91`) and the `web_fetch` answer
   (`tools_web.go:142`) call the provider and drop the usage. A goal check
   (`goal.go:44`) and a manual `/compact` (`internal/server/executor.go:768`)
   run outside a run; they return tokens or nothing, never a cost.
2. After `--fallback-model` switches models (`loop.go:388-402`), line 421
   still uses the first model's price.
3. A model without a price counts as $0
   (`internal/server/models.go:168`). `--max-budget-usd` then never trips, and
   the model is told its full budget remains (`prompt.go:292`). This is
   documented (`docs/configuration.md`, Prices), but the run says nothing.
4. `PriceSettings` has four flat rates (`internal/config/settings.go:258`).
   DeepSeek charges double at peak hours, so flat rates are wrong by 2x.

**Bad tool arguments travel on.**

5. The OpenAI and ChatGPT clients resend malformed arguments from history as
   they are (`openai.go:326`, `codex.go`, `codexInput`). A server that parses
   them can reject every later request. Anthropic sends `{}`
   (`anthropic.go:248`), but its check accepts valid JSON that is not an object.
6. A reply cut off by the output limit is reported as `tool_use`
   (`openai.go:355-358`; `codexFinal` does the same). The model only sees
   "arguments for bash are not valid JSON" (`tools.go:209`), and tends to
   write the same long call again.
7. The Anthropic stream reader replaces a cut-off call's arguments with `{}`
   (`anthropic_stream.go:162-168`), so the call **runs** with no arguments
   instead of failing.

**Loops are invisible.** An identical call repeated many times spends the
budget with no signal to the model or the person.

## Goal

A run's cost covers every model call made for it, at the right price for the
model and time, or says that it does not know. Broken arguments never run and
never poison a conversation.

## Non-goals

- Prices in the binary. No model price or model name is hardcoded.
- A budget shared by an agent tree: subagents keep unlimited runs. The Codex
  study's proposal is rejected in PRD-054.
- Repairing truncated JSON and running it: half a command is not a command.
- Stopping a loop, or advising the model how to leave it.

## Design

1. **Meter auxiliary calls.** One helper, `meteredComplete(ctx, cfg, st, req)`,
   calls the provider and adds the usage. The web answer and in-run compaction
   use it. Usage counts even when the reply is useless (an empty summary).
   `Compact` takes the call as a function, so a caller without a meter works.
   - A breach during compaction ends the run as `budget_exceeded` before the
     main request; the finished compaction is kept.
   - A breach in `web_fetch` returns the result; `budgetBreach`
     (`loop.go:319`) then ends the run at the next turn.
2. **Report calls outside a run.** `CompactResult` and `GoalCheck` gain
   `cost_usd` (absent when the price is unknown); `CompactResult` also gains
   `tokens`. The TUI adds them to the session's cost.
3. **Price by model.** `runtime.Config` gains
   `PricingFor func(model string) model.Pricing`. The loop prices each reply by
   the model that produced it. Nil means today's `Pricing`.
4. **Peak rates.** An optional block per entry:

   ```json
   "modelPricing": { "MODEL-ID": {
     "input": 0.66, "output": 1.98, "cacheRead": 0.022,
     "peak": {
       "input": 1.32, "output": 3.96, "cacheRead": 0.044,
       "tz": "UTC",
       "windows": [
         { "days": "mon-fri", "from": "01:00", "to": "04:00" },
         { "days": "mon-fri", "from": "06:00", "to": "10:00" } ],
       "holidays": ["2027-01-01"] } } }
   ```

   - `days` is a day, a range or a comma list; absent means every day. `from`
     is inclusive, `to` exclusive, `24:00` allowed. A window may not cross
     midnight; write two.
   - `tz` is `UTC` (default) or a fixed offset such as `+08:00`. Named zones
     would need the time-zone database in the binary for Windows.
   - `holidays` are dates in `tz` with no peak. A rate left out of `peak`
     keeps the normal one.
   - `Pricing.At(t)` returns flat rates; `t` is when the request was sent.
     How DeepSeek bills a request that crosses a boundary is not documented.
   - `onlybash config check` reports a bad window. At run time a bad `peak`
     makes the price unknown, never silently cheap.

   `docs/configuration.md` carries this example with placeholder ids and a
   note to copy current numbers from the provider's page.
5. **Say when the price is unknown.** `Pricing` gains `Known`. A published or
   configured price of 0 is known. When `MaxBudgetUSD` is set and a reply has
   no known price, emit `budget.unpriced {model, max_cost}` once per run and
   model. The TUI and `onlybash run` show one warning. The turn context says
   "spend not measured (no price for this model)" instead of the full amount.
   Nothing is blocked.
6. **Clean history on the wire.** `objectArguments(string)` returns the string
   unchanged when it is a JSON object, else `{}`. All three clients use it.
   The transcript keeps the original.
7. **Name the cut-off.** Every client reports `max_tokens` when the provider
   says the output limit was reached, with or without calls. The Anthropic
   reader keeps the partial arguments. `dispatch` rejects arguments that are
   not an object; if the reply was cut off, the error is "the arguments for
   bash were cut off by the output limit; the call did not run". A complete
   call in a cut-off reply runs as today.
8. **Opt-in repeat notice.** Setting `"repeatCallNotice": [3, 5, 8]`, off by
   default. The key is the tool name plus its arguments with sorted keys. At
   each listed count the result gains `"repeat_notice": "identical call 3 in a
   row"`, and `tool.repeated {tool, count, turn}` is emitted.
   - It states the fact only. dsh also suggests what to do next; that would be
     prescribed workflow.
   - Counts are assigned in call order before the calls start, so parallel
     groups (PRD-047) are deterministic.
   - A different call or a user message resets the count. `shell_output` and
     `session_status` neither count nor reset: polling is legitimate.
   - The field is part of the new result, so the cached prefix is untouched.

## Alternatives

- **A provider wrapper that meters everything.** It would hide streaming and
  model listing behind one more interface. Two call sites do not need it.
- **Refuse to start with a dollar budget and no price.** Breaks scripts that
  work today. A warning is enough.
- **Reject the whole reply on bad arguments and retry (dsh).** Spends another
  request; an error result lets the model correct itself.
- **Multiplier instead of peak rates.** Shorter, but cannot express a rate
  that does not change.

## Compatibility

- Budgets may trip earlier, because they now count what was spent.
- Fields are additive in events, `CompactResult` and `GoalCheck`.
- `finish_reason: length` with calls is now `max_tokens` in `Response`; no
  code outside `internal/model` reads it today.
- A malformed entry in history changes the request bytes once, after an
  upgrade.
- PRD-062 also adds text to tool results. It must not use `repeat_notice`.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S56-1 | Auto and overflow compaction and a web answer each move the meter; an empty summary is counted | `internal/runtime/meter_aux_test.go` |
| S56-2 | A compaction that exceeds the budget ends the run before the next request | same |
| S56-3 | A fallback reply is priced with the fallback model's price | same |
| S56-4 | Manual compaction and goal check return cost; without a price the field is absent | `internal/server/executor_test.go` |
| S56-5 | Peak table: both sides of each edge, weekend, holiday, `+08:00`, `24:00`, partial `peak` | `internal/model/pricing_test.go` |
| S56-6 | Bad days, times and midnight windows fail `check` and make the price unknown | `internal/config/config_test.go` |
| S56-7 | Dollar budget without a price: one event, changed reminder, run completes; a price of 0 emits none | `internal/runtime/meter_aux_test.go` |
| S56-8 | Wire bodies for valid, truncated, array, string and empty arguments in all three clients; valid ones are byte-identical | `internal/model/tool_args_test.go` |
| S56-9 | A cut-off call does not run and names the limit: OpenAI, ChatGPT and Anthropic, streamed and whole | `internal/model/tool_args_test.go`, `internal/runtime/tools_test.go` |
| S56-10 | Repeat counts across turns and in a parallel group; reset; polling; key order; off by default | `internal/runtime/repeat_test.go` |

## Acceptance

- In a run with one compaction and one web answer, the reported cost equals
  the sum over all provider calls in the fake provider's log.
- With default settings and well-formed calls, request bytes are unchanged.
- S56-9 for the Anthropic stream fails on today's code.

## Rollout

One PR, two commits: cost (1-5), then hygiene (6-8). Document prices, `peak`
and `repeatCallNotice` in `docs/configuration.md`, and the events and fields
in `docs/api.md`.

**Later:** a `cost by kind` breakdown in the session sheet; named time zones;
the time of the next price change in `/usage`.

## Implementation notes

Everything in the design shipped. The code is in `internal/model/pricing.go`
and `tool_args.go`, `internal/config/pricing.go`, and
`internal/runtime/metering.go` and `repeat.go`.

Details the design left open, and deviations:

- `CheckGoal` takes the model call as a function too, as `Compact` does.
- The price is that of the requested model id, not of the (often dated) name
  in the reply: settings are keyed by the former. It is looked up once per run
  and model.
- A rate above zero counts as known even without `Known`, so a caller that
  builds a `Pricing` itself is not warned about.
- An invalid entry in `modelPricing` makes the price unknown rather than
  falling back to the provider's published one. Negative rates are invalid.
- A request is priced by when it was first sent; waits before a retry
  (`model.retry`) do not move it.
- A cut-off reply whose last call has no arguments at all is treated as cut
  off. The Anthropic API shows such a call as `{}`, which is its placeholder.
  A tool called deliberately with no arguments exactly at the limit is
  refused too; the model can call it again.
- `null` as arguments is refused: it is not an object. An empty string in a
  complete reply still means `{}`.
- A whole (not streamed) Anthropic reply whose cut-off input is a non-empty
  object cannot be told from a complete one. The client always streams, so
  this only concerns a gateway that ignores `stream`.
- ChatGPT: a call that is only in the final response object is now read when
  text was streamed; it was dropped before.
- `repeat_notice` is added after the output cap, so a long result keeps it.
- `onlybash -p` prints the unpriced warning on stderr, like `onlybash run`.
- `internal/model/testdata/requests.golden` changed only where its history
  has the malformed arguments `not json`: the OpenAI-format providers now
  send `{}`.
- `cmd/onlybash/testdata/inventory.golden` gained the new settings keys.

Added later (card #113): a manual `/compact` that fails after the model
replied reports `usage` (`tokens`, `cost_usd`) in the error object, and the
TUI counts it.

Not done: a goal driven on a viewed session is not added to the main
session's cost; usage of a stream that breaks midway is not known and not
counted.
