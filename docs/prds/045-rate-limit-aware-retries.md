# PRD-045: Rate-limit-aware model retries

Status: proposed · Wave: 1 · Depends on: — · Enables: —

## Problem

A model request that fails with 429 (rate limited), 529 (overloaded) or
another 5xx is retried by the provider's send loop
(`internal/model/anthropic.go:137-163`, `internal/model/openai.go:236-258`)
under `defaultRetry` (`internal/model/provider.go:176-195`):

1. **Three attempts, 100 ms and 200 ms apart.** `attempts: 3`,
   `backoff: 100 * 2^(n-1)` ms. A rate limit or an overload almost never
   clears in 300 ms, so the request fails and the turn fails with it.
2. **Server guidance is ignored.** Neither `Retry-After` nor Anthropic's
   `anthropic-ratelimit-*-reset` / OpenAI's `x-ratelimit-reset-*` headers
   are read; the body of the 429 is discarded (`io.Copy(io.Discard, …)`).
3. **No jitter.** Several agents or subagents on one daemon that hit the
   limit together retry in lockstep (PRD-009 spawned sessions, parallel
   `task` calls at `loop.go:486-500`).
4. **Invisible.** The person sees a spinner and then an error. Nothing says
   "rate limited, retrying in 8 s (attempt 3 of 10)". The TUI only offers a
   hint *after* failure (`internal/tui/goal.go:299`).
5. **Two policies.** Streams that break mid-response retry 5 times with
   0.5–8 s backoff (`streamRetryAttempts`, `streamBackoff`,
   `provider.go:217-229`), while requests that never started get 3 tries
   with sub-second backoff. The asymmetry is accidental.

Claude Code's `CLAUDE_CODE_MAX_RETRIES` defaults to 10 (OnlyBash's
`ONLYBASH_MAX_RETRIES` mirrors the variable but not the default); long unattended
`/goal-max` runs and background sessions depend on surviving an overload.

## Goal

A transient provider refusal is waited out, within a bounded time, with
server guidance honoured and the wait visible; a permanent one still fails
fast.

## Non-goals

- Switching models automatically (that is `--fallback-model`,
  `loop.go:373-379`, unchanged and still tried after retries are exhausted).
- Client-side rate limiting or token-bucket admission.
- Retrying 4xx other than 408, 409 (Anthropic "conflict"), 429.

## Design

1. **One retry policy** in `internal/model/retry.go`, used by the send loops
   and by `retryTransient`:
   - attempts: `ONLYBASH_MAX_RETRIES + 1`, default **10**;
   - delay n: `min(cap, base · 2^(n-1))` with full jitter (`rand(0.5..1.0)
     × delay`), base 1 s, cap 32 s;
   - total wait bounded by `ONLYBASH_MAX_RETRY_WAIT` (default 5 min) and by
     the request context (cancel/esc still stops at once, `sleepBackoff`
     already selects on `ctx.Done()`).
2. **Honour server guidance.** On 429/503/529, read `Retry-After` (seconds or
   HTTP date), then `anthropic-ratelimit-requests-reset` /
   `-tokens-reset` (RFC 3339), then `x-ratelimit-reset-requests` /
   `-tokens` (Go-style durations). Use the larger of the guidance and the
   computed delay, capped by the remaining total wait. A `Retry-After`
   longer than the remaining wait fails at once with that information
   instead of sleeping uselessly.
3. **Keep the reason.** Read up to 4 KiB of the refused body and keep the
   provider's error type/message (`rate_limit_error`, `overloaded_error`) for
   the event and the final error.
4. **Report each wait.** The send loop calls a `RetryNotifier` carried in the
   request context (set by the runtime, nil-safe). The runtime emits
   `model.retry` `{turn, attempt, max_attempts, delay_ms, status, reason,
   retry_after_ms}`. The TUI shows it in the working line:
   `Rate limited · retrying in 8s (3/10)`, counting down with the existing
   animation tick; `onlybash run`/print mode `--verbose` prints one line per
   retry; `stream-json` emits the event.
5. **Budget honesty.** Waiting does not spend tokens; wall-time budgets
   (`max_runtime`) include the wait, and a wait that would cross the wall
   limit ends early with `budget_exceeded`, as today.
6. **Fallback after exhaustion.** Unchanged order: retries first, then
   fallback models (`loop.go:373`).

## Alternatives

- **Raise the attempt count only.** Still sub-second backoff: ten retries in
  ~100 s worst case with no guidance, and lockstep retries remain.
- **Retry in the runtime loop instead of the provider.** The provider is the
  only layer that sees headers; the runtime gets the notification instead.

## Compatibility

`ONLYBASH_MAX_RETRIES` keeps its meaning (retries after the first). A run
that used to fail fast on 429 now waits up to the total-wait bound; setting
`ONLYBASH_MAX_RETRIES=2` restores the old attempt count. `model.retry` is a
new event; old clients ignore it.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S45-1 | `httptest` server returns 429 `Retry-After: 2` twice then 200: the call succeeds, waits ≥ 2 s each time (fake clock), emits two `model.retry` events | `internal/model/retry_test.go` |
| S45-2 | 529 `overloaded_error` ×3 then 200 on Anthropic; 503 on OpenAI-compatible; reason text is carried | same |
| S45-3 | `Retry-After` beyond the total wait: fails immediately with the server's wait in the error | same |
| S45-4 | 400 and 401 are not retried | same |
| S45-5 | Context cancelled during a wait returns within 10 ms | same |
| S45-6 | Jitter: 100 simulated clients' first-retry delays are spread over ≥ 40 % of the window | same |
| S45-7 | TUI working line shows the countdown and clears on success | `internal/tui/retry_test.go` |
| S45-8 | Wall-time budget shorter than the wait ends the run with `budget_exceeded` | `internal/runtime/limits_test.go` |

## Acceptance

- S45-1…8 pass under `-race`.
- A live run against a provider throttled to 1 request/10 s (local proxy)
  completes a 10-turn script that fails today; evidence capture of the TUI
  countdown in `evidence/`.

## Rollout

One PR in `internal/model`, `internal/runtime` (event) and `internal/tui`.
Document `model.retry` in `docs/protocol.md`/`docs/api.md`,
`ONLYBASH_MAX_RETRY_WAIT` in `docs/env-vars.md`.

## Implementation notes (wave 1)

- One helper, `doWithRetry` (`internal/model/provider.go`), sends requests
  for the Anthropic, OpenAI-compatible and ChatGPT/Codex providers (Codex did
  not retry statuses at all before). Defaults: 10 attempts, backoff 1 s
  doubling to 32 s with jitter in [0.5, 1.0), `Retry-After` (seconds or
  date), `anthropic-ratelimit-*-reset` and `x-ratelimit-reset-*` honoured,
  at most `ONLYBASH_MAX_RETRY_WAIT_MS` (default 300000) of waiting; a longer
  provider wait fails at once with that reason in the error.
- Differences: the variable is `ONLYBASH_MAX_RETRY_WAIT_MS` (milliseconds,
  like `API_TIMEOUT_MS`); 409 is not retried (not transient on every
  provider); broken response streams keep their own 5-attempt policy but now
  also emit `model.retry`.
- Surfaces: `model.retry` events from the runtime
  (`TestModelRetryEvent`), the TUI countdown (`TestRetryCountdownLine`),
  `onlybash run` stderr lines. Model tests S45-1…6 in
  `internal/model/model_test.go`.
