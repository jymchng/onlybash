# PRD-047: Parallel read-only tool calls

Status: proposed · Wave: 2 · Depends on: — · Enables: —

## Problem

Models routinely emit several independent tool calls in one turn: read five
files, fetch three pages, run `git status` and `git log` together. The loop
runs them strictly in order unless the tool is `task` or `delegate`
(`internal/runtime/loop.go:483-500`; `parallelTool` at `:1403-1406`;
`startParallel` at `:1408-1432`). A turn's tool time is therefore the *sum*
of its calls' latencies. For network tools the sum dominates:
`web_fetch` has a 30 s client timeout (`internal/runtime/tools_web.go:55-57`)
and pages typically take 0.5–3 s; `web_search` is similar. For `read`, the
cost is small per call but the serial loop also serialises approval checks
and event emission.

The loop already has the machinery — pending calls, results recorded in call
order, "stopped early" handling (`loop.go:487-560`) — but only subagent calls
use it.

## Goal

Within one model turn, calls that cannot change state and need no approval
run concurrently, bounded; everything else keeps today's strict order. The
transcript and events are indistinguishable from a serial run except for
timing.

## Non-goals

- Running mutating tools (`write`, `edit`, non-read-only `bash`,
  `todo_write`, MCP tools without a read-only annotation) concurrently.
- Reordering results: results are still appended in call order.
- Speculative execution across turns.

## Design

1. **Classify per call, not per tool.** `concurrentSafe(cfg, call) bool`:
   - `read`, `web_fetch`, `web_search`, `transcript` with a read action,
     `session_status` with `status`/`output`/`list`/`hosts`, `shell_output` without
     `block`;
   - `bash` when `readOnlyCommand(command)` is true
     (`internal/runtime/permissions.go:495-510`, the same classifier the
     permission modes trust) and `run_in_background` is false;
   - MCP tools whose server marks them `readOnlyHint: true` (MCP tool
     annotations), when the server is configured as trusted. `internal/mcp`
     does not parse annotations today; this PRD adds the field to the tool
     record, and until then no MCP call is concurrent;
   - **and** the permission decision for the call is "allow" without asking
     (`permissions.go:200-235`). A call that would prompt is never
     concurrent: approvals stay one at a time, in order.
2. **Group contiguous safe calls.** Walk the turn's calls in order; a run of
   ≥ 2 consecutive safe calls starts together (bounded by
   `ONLYBASH_TOOL_CONCURRENCY`, default 8, a semaphore). An unsafe call is a
   barrier: it waits for every earlier call to finish, runs alone, and later
   calls start after it. This preserves read-after-write order (`edit` then
   `read` of the same file).
3. **Reuse the pending-call path.** Generalise `startParallel` to take the
   group; `task`/`delegate` keep their current behaviour (they are always
   concurrent with each other). Interruption (`e.interruption`) is checked
   before each group; esc cancels the run context, which every running call
   already honours.
4. **Events.** `tool.start` is emitted when each call actually starts and
   `tool.end` when it ends (already the case inside `runToolCall`,
   `loop.go:1363-1393`), so concurrent calls interleave. The TUI groups
   consecutive tool rows already (`internal/tui/tool_groups.go`); rows are
   keyed by `tool_call_id` and placed in call order, so the rendered
   transcript after the turn is identical to a serial run.
5. **Turn-ending and structured tools** (`finish`, `structured_output`, turn
   tools) are always unsafe barriers, so their "later calls were not run"
   handling (`loop.go:536-548`) is unchanged.
6. **Escape hatch.** `ONLYBASH_TOOL_CONCURRENCY=1` restores fully serial
   execution.

## Alternatives

- **Let the model mark calls parallel.** Not portable across providers and
  trusts the model with a safety property.
- **Run everything concurrently and serialise only writes to the same
  path.** `bash` side effects are not path-analysable; rejected.

## Compatibility

Results, transcript entries and their order are unchanged. Event timing
differs (two `tool.start` before a `tool.end`); clients key rows by
`tool_call_id`. The control socket and `stream-json` consumers see the same
event types.

## Tests

| ID | Test | Where |
| --- | --- | --- |
| S47-1 | Scripted turn with 6 `read` calls on a slow fake FS (100 ms each): wall time ≤ 200 ms; transcript order equals call order | `internal/runtime/parallel_tools_test.go` |
| S47-2 | `read a`, `edit a`, `read a`: the edit is a barrier; the second read sees the edit | same |
| S47-3 | `bash "git status"` + `bash "go test ./..."`: second is not read-only, runs after the first, alone | same |
| S47-4 | Manual mode where one read needs approval: no concurrency for that call; approvals arrive one at a time in call order | same |
| S47-5 | esc during a group cancels all running calls; each call has exactly one result | same |
| S47-6 | `ONLYBASH_TOOL_CONCURRENCY=1` reproduces serial event order exactly (golden) | same |
| S47-7 | TUI receives interleaved `tool.start`/`tool.end` and renders the same final rows as serial (golden) | `internal/tui/tool_groups_test.go` |
| S47-8 | Race detector clean with 8 concurrent `read` + `web_fetch` against `httptest` | same as S47-1 |

## Acceptance

- New `BenchmarkTurnSixFetches` (6 `web_fetch` against an `httptest` server
  with 300 ms latency): ≤ 1.3× one fetch (today ≈ 6×).
- `go test -race ./internal/runtime ./internal/tui` passes; model gate
  passes.

## Rollout

One PR in `internal/runtime` (plus the MCP `annotations` field in
`internal/mcp`). Document concurrency and
`ONLYBASH_TOOL_CONCURRENCY` in `docs/api.md` (tool execution) and
`docs/env-vars.md`.

## Implementation notes (wave 2)

- `concurrentSafe` and `wouldAsk` (`internal/runtime/parallel_tools.go`)
  classify each call; `startGroup` starts a run of two or more contiguous
  safe calls, bounded by `ONLYBASH_TOOL_CONCURRENCY`, from the existing loop
  before the call is reached, so any unsafe call stays a barrier.
  Subagent calls keep their own concurrency.
- Tests: `TestReadOnlyCallsRunTogether` (six 150 ms reads finish in < 600 ms,
  results in call order), `TestWritesAreBarriers`, `TestToolConcurrencyOne`,
  `TestGroupCancelGivesEachCallAResult`, all under `-race`.
- MCP tools with `readOnlyHint` since card #468 (`hintedRead`), from any server
  that may start, since the hint decides on the order alone.
- Differences: `wouldAsk` errs towards "asks", so a call allowed by an earlier
  "don't ask again" still runs alone.
